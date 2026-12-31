package compliance

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"
)

// Kind separates things that are rotated in different ways. Rotating a KMS
// backing key, for instance, does not replace a service account secret.
type Kind string

// The kinds a credential inventory may list.
const (
	KindServiceAccount Kind = "service_account"
	KindSecret         Kind = "secret"
	KindCertificate    Kind = "certificate"
	KindKMSKey         Kind = "kms_key"
)

// Credential is inventory metadata. There is no field for key material, and
// ReadInventory rejects unknown fields so none can be added by mistake.
type Credential struct {
	ID      string    `json:"id"`
	Kind    Kind      `json:"kind"`
	Owner   string    `json:"owner"`
	Created time.Time `json:"created"`
	// Expires is the hard expiry, if the provider sets one. Without it the due
	// date is Created plus the rotation period.
	Expires        time.Time `json:"expires,omitempty"`
	RotationDays   int       `json:"rotation_days,omitempty"`
	RotationFailed bool      `json:"rotation_failed,omitempty"`
}

// Inventory is the input file of the credential check. The defaults are an
// example policy: neither CMMC nor SOC 2 fixes a rotation period or a
// reminder window.
type Inventory struct {
	RotationDays int          `json:"rotation_days,omitempty"`
	RemindDays   int          `json:"remind_days,omitempty"`
	Credentials  []Credential `json:"credentials"`
}

// The example policy used when the inventory sets nothing.
const (
	DefaultRotationDays = 90
	DefaultRemindDays   = 3
)

// Status is the result for one credential, worst last.
type Status string

// The statuses.
const (
	StatusOK             Status = "ok"
	StatusDueSoon        Status = "due_soon"
	StatusExpired        Status = "expired"
	StatusRotationFailed Status = "rotation_failed"
)

// Finding is the check result for one credential.
type Finding struct {
	ID     string    `json:"id"`
	Kind   Kind      `json:"kind"`
	Owner  string    `json:"owner"`
	Due    time.Time `json:"due"`
	Status Status    `json:"status"`
}

// ReadInventory parses and validates an inventory.
func ReadInventory(r io.Reader) (Inventory, error) {
	var inv Inventory
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&inv); err != nil {
		return Inventory{}, fmt.Errorf("compliance: inventory: %w", err)
	}
	if inv.RotationDays == 0 {
		inv.RotationDays = DefaultRotationDays
	}
	if inv.RemindDays == 0 {
		inv.RemindDays = DefaultRemindDays
	}
	if inv.RotationDays < 0 || inv.RemindDays < 0 || len(inv.Credentials) == 0 {
		return Inventory{}, errors.New("compliance: inventory: periods must be positive and credentials must not be empty")
	}
	seen := map[string]bool{}
	for _, c := range inv.Credentials {
		known := c.Kind == KindServiceAccount || c.Kind == KindSecret || c.Kind == KindCertificate || c.Kind == KindKMSKey
		if c.ID == "" || c.Owner == "" || c.Created.IsZero() || c.RotationDays < 0 || !known || seen[c.ID] {
			return Inventory{}, fmt.Errorf("compliance: inventory: credential %q needs a unique id, a known kind, an owner and a created date", c.ID)
		}
		seen[c.ID] = true
	}
	return inv, nil
}

// Check returns one finding per credential, most urgent first.
func (inv Inventory) Check(now time.Time) []Finding {
	out := make([]Finding, 0, len(inv.Credentials))
	for _, c := range inv.Credentials {
		days := c.RotationDays
		if days == 0 {
			days = inv.RotationDays
		}
		due := c.Created.AddDate(0, 0, days)
		if !c.Expires.IsZero() && c.Expires.Before(due) {
			due = c.Expires
		}
		f := Finding{ID: c.ID, Kind: c.Kind, Owner: c.Owner, Due: due.UTC(), Status: StatusOK}
		switch {
		case c.RotationFailed:
			f.Status = StatusRotationFailed
		case !now.Before(due):
			f.Status = StatusExpired
		case !now.Before(due.AddDate(0, 0, -inv.RemindDays)):
			f.Status = StatusDueSoon
		}
		out = append(out, f)
	}
	rank := map[Status]int{StatusRotationFailed: 0, StatusExpired: 1, StatusDueSoon: 2, StatusOK: 3}
	slices.SortStableFunc(out, func(a, b Finding) int {
		if d := rank[a.Status] - rank[b.Status]; d != 0 {
			return d
		}
		return a.Due.Compare(b.Due)
	})
	return out
}
