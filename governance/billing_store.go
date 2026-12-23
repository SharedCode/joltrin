package governance

import (
	"context"
	"time"
)

// BillingStore persists commercial billing state - subscriptions, the
// customer-to-tenant mapping, webhook idempotency keys, and enterprise
// inquiries - so it survives a process restart or redeploy. DefaultBillingService
// keeps its existing in-memory maps as a read cache and writes through to a
// BillingStore when one is configured; a nil store preserves the old
// in-memory-only behavior (used by unit tests and Simulate-only demos).
type BillingStore interface {
	GetSubscription(ctx context.Context, tenantID string) (*Subscription, bool, error)
	PutSubscription(ctx context.Context, sub *Subscription) error
	ListSubscriptions(ctx context.Context) ([]*Subscription, error)

	ResolveTenantByCustomer(ctx context.Context, customerID string) (string, bool, error)
	PutCustomerTenant(ctx context.Context, customerID, tenantID string) error
	ListCustomerTenants(ctx context.Context) (map[string]string, error)

	HasProcessedEvent(ctx context.Context, eventID string) (bool, error)
	MarkProcessedEvent(ctx context.Context, eventID string, at time.Time) error
	ListProcessedEvents(ctx context.Context) (map[string]time.Time, error)

	PutInquiry(ctx context.Context, inq *EnterpriseInquiry) error
	ListInquiries(ctx context.Context) ([]*EnterpriseInquiry, error)
}
