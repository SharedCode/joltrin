package compliance

import (
	"strings"
	"testing"
	"time"
)

func TestCredentialStatuses(t *testing.T) {
	day := 24 * time.Hour
	at := func(id string, age int) Credential {
		return Credential{ID: id, Kind: KindSecret, Owner: "o", Created: now.Add(-time.Duration(age) * day)}
	}
	early := at("provider-expiry", 1)
	early.Expires = now.Add(-time.Hour)
	failed := at("failed", 1)
	failed.RotationFailed = true
	inv := Inventory{RotationDays: 90, RemindDays: 3, Credentials: []Credential{
		at("fresh", 86), at("remind", 87), at("due-today", 90), early, failed,
	}}
	want := map[string]Status{"fresh": StatusOK, "remind": StatusDueSoon, "due-today": StatusExpired,
		"provider-expiry": StatusExpired, "failed": StatusRotationFailed}
	got := inv.Check(now)
	for _, f := range got {
		if f.Status != want[f.ID] {
			t.Errorf("%s: %s, want %s", f.ID, f.Status, want[f.ID])
		}
	}
	if got[0].ID != "failed" || got[len(got)-1].ID != "fresh" {
		t.Errorf("not ordered by urgency: %v", got)
	}
}

func TestReadInventoryRejects(t *testing.T) {
	ok := `{"id":"a","kind":"secret","owner":"o","created":"2026-01-01T00:00:00Z"}`
	bad := map[string]string{
		"key material field": `{"credentials":[{"id":"a","kind":"secret","owner":"o","created":"2026-01-01T00:00:00Z","value":"x"}]}`,
		"duplicate id":       `{"credentials":[` + ok + `,` + ok + `]}`,
		"unknown kind":       `{"credentials":[{"id":"a","kind":"token","owner":"o","created":"2026-01-01T00:00:00Z"}]}`,
		"no created date":    `{"credentials":[{"id":"a","kind":"secret","owner":"o"}]}`,
		"empty":              `{"credentials":[]}`,
		"negative period":    `{"rotation_days":-1,"credentials":[` + ok + `]}`,
	}
	for name, in := range bad {
		if _, err := ReadInventory(strings.NewReader(in)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	inv, err := ReadInventory(strings.NewReader(`{"credentials":[` + ok + `]}`))
	if err != nil || inv.RotationDays != 90 || inv.RemindDays != 3 {
		t.Fatalf("defaults: %+v %v", inv, err)
	}
}
