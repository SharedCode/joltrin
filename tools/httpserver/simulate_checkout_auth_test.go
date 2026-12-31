package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sharedcode/joltrin/v5/governance"
)

// A server with no Stripe key is in simulation mode by default.
func TestHandleSimulateCheckout_RefusesAnonymousByDefault(t *testing.T) {
	t.Setenv("STRIPE_SIMULATE", "")
	gate := getServerFeatureGate()
	gate.SetTier(governance.TierCore)
	withBillingService(t, governance.StripeConfig{Simulate: true})

	w := httptest.NewRecorder()
	handleSimulateCheckout(w, httptest.NewRequest(http.MethodGet, "/api/billing/checkout/simulate?session_id=cs_anon&tier=pro", nil))
	if w.Code != http.StatusForbidden || gate.Tier() != governance.TierCore {
		t.Fatalf("got %d and tier %s, want 403 and core", w.Code, gate.Tier())
	}
}
