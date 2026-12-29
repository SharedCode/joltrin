package governance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// billingEvents sends Stripe events to a service and reads records back.
type billingEvents struct {
	t   *testing.T
	svc *DefaultBillingService
	n   int
}

func (b *billingEvents) send(eventType string, obj map[string]any) {
	b.t.Helper()
	b.n++
	payload, err := json.Marshal(map[string]any{"id": fmt.Sprintf("evt_%d", b.n), "type": eventType, "data": map[string]any{"object": obj}})
	if err != nil {
		b.t.Fatal(err)
	}
	if _, err := b.svc.HandleWebhook(context.Background(), payload, ""); err != nil {
		b.t.Fatalf("%s: %v", eventType, err)
	}
}

func (b *billingEvents) want(tenant string, status SubscriptionStatus) *Subscription {
	b.t.Helper()
	sub, err := b.svc.GetSubscription(context.Background(), tenant)
	if err != nil {
		b.t.Fatal(err)
	}
	if sub.PlanTier != TierPro || sub.Status != status {
		b.t.Fatalf("%s: plan=%s status=%s, want pro %s", tenant, sub.PlanTier, sub.Status, status)
	}
	return sub
}

func buyerMeta(who string) map[string]any {
	return map[string]any{"tenant_id": "buyer_" + who, "tier": "pro", "team": "team " + who}
}

func buyerCheckout(who, paymentStatus string) map[string]any {
	return map[string]any{
		"id": "cs_" + who, "client_reference_id": "buyer_" + who, "metadata": buyerMeta(who),
		"customer": "cus_" + who, "subscription": "sub_" + who, "payment_status": paymentStatus,
		"customer_details": map[string]any{"email": who + "@example.com"},
	}
}

func buyerSubscription(who, status string) map[string]any {
	return map[string]any{"id": "sub_" + who, "customer": "cus_" + who, "status": status, "metadata": buyerMeta(who)}
}

func TestBuyers_KeepTheirOwnRecords(t *testing.T) {
	path := t.TempDir()
	gate := NewFeatureGate(TierCore)
	b := &billingEvents{t: t, svc: NewDefaultBillingService(StripeConfig{Simulate: true}, gate, NewJoltrinBillingStore(path))}

	b.send("checkout.session.completed", buyerCheckout("a", "paid"))
	b.send("checkout.session.completed", buyerCheckout("b", "paid"))
	b.want("buyer_a", SubStatusActive)
	b.want("buyer_b", SubStatusActive)
	b.send("customer.subscription.deleted", buyerSubscription("a", "canceled"))

	b.svc = NewDefaultBillingService(StripeConfig{Simulate: true}, gate, NewJoltrinBillingStore(path))
	b.want("buyer_a", SubStatusCanceled)
	sub := b.want("buyer_b", SubStatusActive)
	if sub.Email != "b@example.com" || sub.Team != "team b" || sub.CustomerID != "cus_b" || sub.ID != "sub_b" {
		t.Fatalf("buyer details not saved: %+v", sub)
	}
	if gate.Tier() != TierCore {
		t.Fatalf("a buyer changed the tier of the server to %s", gate.Tier())
	}
}

func TestBuyers_OnlyAPaidCheckoutIsActive(t *testing.T) {
	b := &billingEvents{t: t, svc: NewDefaultBillingService(StripeConfig{Simulate: true}, NewFeatureGate(TierCore))}

	// Stripe can send the subscription before the checkout.
	b.send("customer.subscription.created", buyerSubscription("a", "incomplete"))
	b.want("buyer_a", SubStatusIncomplete)
	b.send("invoice.payment_failed", map[string]any{"customer": "cus_a"})
	b.want("buyer_a", SubStatusIncomplete)
	b.send("checkout.session.completed", buyerCheckout("a", "paid"))
	b.want("buyer_a", SubStatusActive)

	// A delayed payment method finishes the checkout first and pays later.
	b.send("checkout.session.completed", buyerCheckout("b", "unpaid"))
	b.want("buyer_b", SubStatusIncomplete)
	b.send("invoice.payment_succeeded", map[string]any{"customer": "cus_b"})
	b.want("buyer_b", SubStatusActive)

	// A checkout nobody finished.
	b.send("customer.subscription.updated", buyerSubscription("c", "incomplete_expired"))
	b.want("buyer_c", SubStatusCanceled)

	// A free trial pays nothing up front.
	b.send("checkout.session.completed", buyerCheckout("d", "no_payment_required"))
	b.send("customer.subscription.updated", buyerSubscription("d", "trialing"))
	b.want("buyer_d", SubStatusTrialing)

	// A status this code does not know.
	b.send("customer.subscription.created", buyerSubscription("e", "something_new"))
	b.want("buyer_e", SubStatusIncomplete)
}

func TestBuyers_LateEventsDoNotUndoNewerOnes(t *testing.T) {
	b := &billingEvents{t: t, svc: NewDefaultBillingService(StripeConfig{Simulate: true}, NewFeatureGate(TierCore))}
	b.send("checkout.session.completed", buyerCheckout("a", "paid"))
	b.send("customer.subscription.created", buyerSubscription("a", "incomplete"))
	b.want("buyer_a", SubStatusActive)

	b.send("invoice.payment_failed", map[string]any{"customer": "cus_a"})
	b.want("buyer_a", SubStatusPastDue)
	b.send("invoice.payment_succeeded", map[string]any{"customer": "cus_a"})
	b.want("buyer_a", SubStatusActive)

	b.send("customer.subscription.deleted", buyerSubscription("a", "canceled"))
	b.send("customer.subscription.updated", buyerSubscription("a", "active"))
	b.send("invoice.payment_succeeded", map[string]any{"customer": "cus_a"})
	b.want("buyer_a", SubStatusCanceled)
}

func TestServerPlan_NewSubscriptionOutlivesTheOldOne(t *testing.T) {
	gate := NewFeatureGate(TierCore)
	b := &billingEvents{t: t, svc: NewDefaultBillingService(StripeConfig{Simulate: true}, gate)}
	sub := func(id, status string) map[string]any {
		return map[string]any{"id": id, "customer": "cus_1", "status": status, "metadata": map[string]any{"tenant_id": "default", "tier": "pro"}}
	}
	b.send("customer.subscription.created", sub("sub_old", "incomplete"))
	if gate.Tier() != TierCore {
		t.Fatal("an unpaid subscription upgraded the server")
	}
	b.send("customer.subscription.updated", sub("sub_old", "active"))
	b.send("customer.subscription.created", sub("sub_new", "active"))
	b.send("customer.subscription.deleted", sub("sub_old", "canceled"))
	b.want("default", SubStatusActive)
	if gate.Tier() != TierPro {
		t.Fatal("the end of an old subscription took the plan away")
	}
	b.send("customer.subscription.deleted", sub("sub_new", "canceled"))
	if gate.Tier() != TierCore {
		t.Fatal("a canceled plan left the server on Pro")
	}
}

func TestCreateBuyerCheckout_SendsEachBuyersOwnIDAndDetails(t *testing.T) {
	tenants := map[string]bool{}
	for range 2 {
		svc := NewDefaultBillingService(liveConfig(), NewFeatureGate(TierCore))
		cap := &captureTransport{}
		svc.httpClient = &http.Client{Transport: cap}
		if _, err := svc.CreateBuyerCheckout(context.Background(), "a@example.com", "Acme"); err != nil {
			t.Fatal(err)
		}
		form, err := url.ParseQuery(cap.body)
		if err != nil {
			t.Fatal(err)
		}
		tenant := form.Get("client_reference_id")
		if !strings.HasPrefix(tenant, "buyer_") {
			t.Fatalf("client_reference_id = %q", tenant)
		}
		tenants[tenant] = true
		for key, want := range map[string]string{
			"metadata[tenant_id]": tenant, "metadata[team]": "Acme", "metadata[tier]": "pro",
			"subscription_data[metadata][tenant_id]": tenant, "subscription_data[metadata][team]": "Acme",
			"customer_email": "a@example.com",
			"success_url":    "https://joltrinhq.com/thanks/", "cancel_url": "https://joltrinhq.com/pricing/",
		} {
			if got := form.Get(key); got != want {
				t.Errorf("%s = %q, want %q", key, got, want)
			}
		}
	}
	if len(tenants) != 2 {
		t.Fatal("two buyers got the same tenant ID")
	}
}

// Stripe can deliver many events at once, and repeat them while the first try is still running.
func TestBuyers_ConcurrentDeliveries(t *testing.T) {
	path := t.TempDir()
	svc := NewDefaultBillingService(StripeConfig{Simulate: true}, NewFeatureGate(TierCore), NewJoltrinBillingStore(path))
	const buyers, repeats = 8, 4
	var accepted atomic.Int32
	var wg sync.WaitGroup
	for i := range buyers {
		who := fmt.Sprintf("n%d", i)
		for eventType, obj := range map[string]map[string]any{
			"checkout.session.completed":    buyerCheckout(who, "paid"),
			"customer.subscription.created": buyerSubscription(who, "incomplete"),
			"customer.subscription.updated": buyerSubscription(who, "active"),
		} {
			payload, err := json.Marshal(map[string]any{"id": eventType + who, "type": eventType, "data": map[string]any{"object": obj}})
			if err != nil {
				t.Fatal(err)
			}
			for range repeats {
				wg.Add(1)
				go func() {
					defer wg.Done()
					_, err := svc.HandleWebhook(context.Background(), payload, "")
					if err == nil {
						accepted.Add(1)
					} else if !errors.Is(err, ErrDuplicateWebhookEvent) {
						t.Errorf("%s %s: %v", eventType, who, err)
					}
					if _, err := svc.GetSubscription(context.Background(), "buyer_"+who); err != nil {
						t.Error(err)
					}
				}()
			}
		}
	}
	wg.Wait()
	if got := accepted.Load(); got != buyers*3 {
		t.Errorf("%d events applied, want each of the %d once", got, buyers*3)
	}
	b := &billingEvents{t: t, svc: NewDefaultBillingService(StripeConfig{Simulate: true}, NewFeatureGate(TierCore), NewJoltrinBillingStore(path))}
	for i := range buyers {
		who := fmt.Sprintf("n%d", i)
		if sub := b.want("buyer_"+who, SubStatusActive); sub.Email != who+"@example.com" {
			t.Errorf("%s: email %q", who, sub.Email)
		}
	}
}
