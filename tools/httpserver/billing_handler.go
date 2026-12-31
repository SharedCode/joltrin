package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	log "log/slog"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/sharedcode/joltrin/v5"
	"github.com/sharedcode/joltrin/v5/governance"
)

var (
	billingService     governance.BillingService
	billingServiceOnce sync.Once

	billingRateLimiter     *governance.TierRateLimiter
	billingRateLimiterOnce sync.Once
)

// getBillingRateLimiter returns the shared tier-aware token-bucket limiter
// (governance/gateway.go) guarding billing endpoints that either call out to
// Stripe or aren't behind requireAuth/withAuth, so an automated flood can't
// run up the Stripe API bill or spam webhook processing.
func getBillingRateLimiter() *governance.TierRateLimiter {
	billingRateLimiterOnce.Do(func() {
		billingRateLimiter = governance.NewTierRateLimiter()
	})
	return billingRateLimiter
}

// clientIPKey identifies the caller for rate limiting. Behind Azure Container
// Apps the ingress appends the real client address as the rightmost
// X-Forwarded-For entry, and its documentation says every earlier entry is
// untrusted because a client can send its own. So only the rightmost entry
// of the last header line is used. IPv6 addresses are grouped by /64, so a
// client that owns a whole prefix cannot get a fresh bucket per address.
// With no usable header it falls back to the connection's address, without
// the port, which changes on every connection.
//
// This is only right behind that ingress. If the server were exposed directly,
// a client could set the rightmost entry too.
func clientIPKey(r *http.Request) string {
	if lines := r.Header.Values("X-Forwarded-For"); len(lines) > 0 {
		entries := strings.Split(lines[len(lines)-1], ",")
		if ip := net.ParseIP(strings.TrimSpace(entries[len(entries)-1])); ip != nil {
			return ipBucket(ip)
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if ip := net.ParseIP(host); ip != nil {
		return ipBucket(ip)
	}
	return host
}

func ipBucket(ip net.IP) string {
	if v4 := ip.To4(); v4 != nil {
		return v4.String()
	}
	return ip.Mask(net.CIDRMask(64, 128)).String() + "/64"
}

// checkBillingRateLimit applies the tier-aware rate limit to a billing
// request, keyed by client IP since these endpoints run pre-auth. Returns
// false and writes a 429 response if the caller should be throttled; the
// caller must return immediately when this returns false. Fails open on an
// internal limiter error so a limiter bug cannot take down billing.
func checkBillingRateLimit(w http.ResponseWriter, r *http.Request) bool {
	identity := &governance.GatewayIdentity{
		TenantID: clientIPKey(r),
		Tier:     getServerFeatureGate().Tier(),
	}
	allowed, retryAfter, err := getBillingRateLimiter().Allow(r.Context(), identity)
	if err != nil {
		return true
	}
	if !allowed {
		w.Header().Set("Retry-After", fmt.Sprintf("%.0f", retryAfter.Seconds()))
		writeJSONError(w, http.StatusTooManyRequests, "rate limit exceeded, retry later")
		return false
	}
	return true
}

// loadStripeConfig reads Stripe settings through getenv so tests can supply
// their own environment. Each setting also accepts a JOLTRIN_STRIPE_* form.
//
// The Azure deployment stores the literal "unset" in Key Vault for a Stripe
// secret that has not been provided yet (Key Vault rejects empty values).
// That placeholder is treated as empty, so an unconfigured deployment stays in
// simulation mode instead of trying to use "unset" as a key.
func loadStripeConfig(getenv func(string) string) governance.StripeConfig {
	getenv = ignoreUnset(getenv)
	secretKey := firstNonEmpty(getenv("STRIPE_SECRET_KEY"), getenv("JOLTRIN_STRIPE_SECRET_KEY"))
	webhookSecret := firstNonEmpty(getenv("STRIPE_WEBHOOK_SECRET"), getenv("JOLTRIN_STRIPE_WEBHOOK_SECRET"))
	publishableKey := firstNonEmpty(getenv("STRIPE_PUBLISHABLE_KEY"), getenv("JOLTRIN_STRIPE_PUBLISHABLE_KEY"))
	proPriceID := firstNonEmpty(getenv("STRIPE_PRO_PRICE_ID"), getenv("JOLTRIN_STRIPE_PRO_PRICE_ID"))
	entPriceID := firstNonEmpty(getenv("STRIPE_ENTERPRISE_PRICE_ID"), getenv("JOLTRIN_STRIPE_ENTERPRISE_PRICE_ID"))
	simulateStr := strings.ToLower(getenv("STRIPE_SIMULATE"))
	simulate := simulateStr == "true" || simulateStr == "1" || secretKey == ""
	managedStr := strings.ToLower(getenv("STRIPE_MANAGED_PAYMENTS"))
	// STRIPE_TRIAL_DAYS: free trial length for Pro, 1 to 90. Anything else means no trial.
	trialDays, _ := strconv.Atoi(strings.TrimSpace(getenv("STRIPE_TRIAL_DAYS")))
	if trialDays < 1 || trialDays > 90 {
		trialDays = 0
	}

	// Stripe requires absolute return URLs. JOLTRIN_PUBLIC_URL (the
	// site's public origin, no trailing slash) builds them; without it
	// the relative defaults only work in simulation mode and billing
	// readiness reports the URL variables as missing.
	successDefault, cancelDefault := "/app?checkout=success", "/app?checkout=canceled"
	if base := strings.TrimRight(getenv("JOLTRIN_PUBLIC_URL"), "/"); base != "" {
		successDefault = base + "/app?checkout=success&session_id={CHECKOUT_SESSION_ID}"
		cancelDefault = base + "/app?checkout=canceled"
	}

	return governance.StripeConfig{
		SecretKey:         secretKey,
		WebhookSecret:     webhookSecret,
		PublishableKey:    publishableKey,
		ProPriceID:        proPriceID,
		EnterprisePriceID: entPriceID,
		SuccessURL:        firstNonEmpty(getenv("STRIPE_SUCCESS_URL"), successDefault),
		CancelURL:         firstNonEmpty(getenv("STRIPE_CANCEL_URL"), cancelDefault),
		Simulate:          simulate,
		ManagedPayments:   managedStr == "true" || managedStr == "1",
		TrialDays:         trialDays,
	}
}

func ignoreUnset(getenv func(string) string) func(string) string {
	return func(k string) string {
		if v := getenv(k); v != "unset" {
			return v
		}
		return ""
	}
}

func getBillingService() governance.BillingService {
	billingServiceOnce.Do(func() {
		gate := getServerFeatureGate()

		cfg := loadStripeConfig(os.Getenv)
		if ready := governance.AssessBilling(cfg); ready.Mode == "live" && !ready.Pro.Available {
			fmt.Fprintf(os.Stderr, "billing: live Stripe key set but Pro checkout is off, missing: %s\n", strings.Join(ready.Pro.Missing, ", "))
		}

		// Subscriptions, webhook idempotency keys, and enterprise inquiries are
		// persisted under a dedicated subfolder of the server's own data path
		// (joltrin's own embedded store) so they survive a restart/redeploy
		// instead of living only in process memory. Falls back to the same
		// default as the -database flag if unset, rather than silently
		// collapsing to a relative path in the current working directory.
		dbPath := config.DatabasePath
		if dbPath == "" {
			dbPath = "/tmp/sop_data"
		}
		billingDataPath := filepath.Join(dbPath, "_billing")
		store := governance.NewJoltrinBillingStore(billingDataPath)
		billingService = governance.NewDefaultBillingService(cfg, gate, store)
	})
	return billingService
}

func handleGetPlan(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	gate := getServerFeatureGate()
	activeTier := gate.Tier()
	caps, _ := governance.TierCapabilities(activeTier)

	tenantID := "default"
	sub, err := getBillingService().GetSubscription(r.Context(), tenantID)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "failed to get subscription: "+err.Error())
		return
	}

	cfg := getBillingService().Config()

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"current_tier":      activeTier,
		"capabilities":      caps,
		"subscription":      sub,
		"stripe_configured": cfg.SecretKey != "" && !cfg.Simulate,
		"publishable_key":   cfg.PublishableKey,
		"simulate_mode":     cfg.Simulate,
		"checkout":          governance.AssessBilling(cfg),
	})
}

func handleCreateCheckoutSession(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !checkBillingRateLimit(w, r) {
		return
	}

	var req struct {
		Tier     string `json:"tier"`
		TenantID string `json:"tenant_id"`
		Email    string `json:"email"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	targetTier := governance.Tier(strings.ToLower(strings.TrimSpace(req.Tier)))
	if targetTier == "" {
		targetTier = governance.TierPro
	}
	if targetTier != governance.TierPro && targetTier != governance.TierEnterprise {
		writeJSONError(w, http.StatusBadRequest, "unsupported target tier: "+string(targetTier))
		return
	}

	tenantID := req.TenantID
	if tenantID == "" {
		tenantID = "default"
	}

	sess, err := getBillingService().CreateCheckoutSession(r.Context(), tenantID, req.Email, targetTier)
	if errors.Is(err, governance.ErrEnterpriseContactSales) {
		writeJSONError(w, http.StatusConflict, "Enterprise is contact-sales only. Use the enterprise contact form.")
		return
	}
	if errors.Is(err, governance.ErrBillingNotConfigured) {
		writeJSONError(w, http.StatusServiceUnavailable, "checkout is not available yet: billing is not fully configured")
		return
	}
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "failed to create checkout session: "+err.Error())
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status":       "ok",
		"checkout_url": sess.URL,
		"session_id":   sess.ID,
		"tier":         sess.Tier,
		"simulate":     getBillingService().Config().Simulate,
	})
}

// publicCheckoutOrigins may call the checkout endpoint from a browser. The
// marketing site is static, so its Pro form reaches this server cross-origin.
var publicCheckoutOrigins = map[string]bool{
	"https://joltrinhq.com":     true,
	"https://www.joltrinhq.com": true,
}

// handlePublicCheckout lets the static site start a Pro Checkout Session
// without a login. The tier and tenant are set server side, the caller only
// supplies an email and a team name, and the plan is granted by the signed webhook, never by
// this request. It is rate limited like the other pre-auth billing routes.
func handlePublicCheckout(w http.ResponseWriter, r *http.Request) {
	if origin := r.Header.Get("Origin"); publicCheckoutOrigins[origin] {
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Vary", "Origin")
		w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
	}
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !checkBillingRateLimit(w, r) {
		return
	}

	var req struct {
		Email string `json:"email"`
		Team  string `json:"workspace_name"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	addr, err := mail.ParseAddress(strings.TrimSpace(req.Email))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "a valid email is required")
		return
	}
	team := strings.TrimSpace(req.Team)
	if utf8.RuneCountInString(team) > 200 {
		writeJSONError(w, http.StatusBadRequest, "the team name is longer than 200 characters")
		return
	}

	sess, err := getBillingService().CreateBuyerCheckout(r.Context(), addr.Address, team)
	if errors.Is(err, governance.ErrBillingNotConfigured) {
		writeJSONError(w, http.StatusServiceUnavailable, "checkout is not available yet: billing is not fully configured")
		return
	}
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "failed to create checkout session")
		return
	}
	if getBillingService().Config().Simulate {
		// A simulated session URL is relative to this API host and would
		// grant a plan without payment, so never hand it to the public site.
		writeJSONError(w, http.StatusServiceUnavailable, "checkout is not available yet: billing is in simulation mode")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status":       "ok",
		"checkout_url": sess.URL,
		"session_id":   sess.ID,
	})
}

func handleCreatePortalSession(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !checkBillingRateLimit(w, r) {
		return
	}

	var req struct {
		CustomerID string `json:"customer_id"`
		ReturnURL  string `json:"return_url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	customerID := req.CustomerID
	if customerID == "" {
		sub, _ := getBillingService().GetSubscription(r.Context(), "default")
		if sub != nil && sub.CustomerID != "" {
			customerID = sub.CustomerID
		}
	}

	if customerID == "" {
		writeJSONError(w, http.StatusBadRequest, "no active customer ID found")
		return
	}

	portalURL, err := getBillingService().CreatePortalSession(r.Context(), customerID, req.ReturnURL)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "failed to create portal session: "+err.Error())
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status":     "ok",
		"portal_url": portalURL,
	})
}

func maySimulateCheckout(r *http.Request) bool {
	if v := strings.ToLower(os.Getenv("STRIPE_SIMULATE")); v == "true" || v == "1" {
		return true
	}
	if isAdminRoleInContext(r.Context()) {
		return true
	}
	token := authTokenFromRequest(r)
	if token == "" {
		return false
	}
	ok, user, err := config.AuthenticateBearerToken(r.Context(), token)
	return err == nil && ok && strings.EqualFold(user.Role, sop.RoleAdmin)
}

func handleSimulateCheckout(w http.ResponseWriter, r *http.Request) {
	sessionID := r.URL.Query().Get("session_id")
	tenantID := r.URL.Query().Get("tenant_id")
	tierStr := r.URL.Query().Get("tier")
	redirectURL := r.URL.Query().Get("redirect")

	if tenantID == "" {
		tenantID = "default"
	}
	tier := governance.Tier(tierStr)
	if tier == "" {
		tier = governance.TierPro
	}

	// Only meaningful in simulation mode. With live Stripe keys this route
	// would otherwise be an unauthenticated way to grant a paid tier.
	cfg := getBillingService().Config()
	if !cfg.Simulate {
		http.NotFound(w, r)
		return
	}
	// Simulation is the default with no Stripe key, so it is not consent.
	if !maySimulateCheckout(r) {
		writeJSONError(w, http.StatusForbidden, "simulated checkout needs an admin session or STRIPE_SIMULATE=true")
		return
	}

	// Deliver simulated webhook internally to trigger authoritative state update
	payload := governance.ConstructSimulatedWebhookPayload("checkout.session.completed", sessionID, tenantID, tier)
	sig := ""
	if cfg.WebhookSecret != "" {
		sig = governance.GenerateStripeSignatureHeader(payload, cfg.WebhookSecret, time.Now())
	}
	_, err := getBillingService().HandleWebhook(r.Context(), payload, sig)
	if err != nil && !strings.Contains(err.Error(), "duplicate") {
		writeJSONError(w, http.StatusInternalServerError, "failed to simulate checkout activation: "+err.Error())
		return
	}

	redirectURL = relativeRedirectOrDefault(redirectURL, "/app?checkout=success&tier="+url.QueryEscape(string(tier)))
	redirectLocal(w, redirectURL)
}

// maxInquiryBody bounds the enterprise inquiry request. The longest text
// fields together stay well under it.
const maxInquiryBody = 16 << 10

// setPublicCORS allows the marketing site, and nothing else, to call a public
// route from a browser. A same-origin call needs no header.
func setPublicCORS(w http.ResponseWriter, r *http.Request) {
	w.Header().Add("Vary", "Origin")
	if origin := r.Header.Get("Origin"); publicCheckoutOrigins[origin] {
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
	}
}

func handleSubmitEnterpriseInquiry(w http.ResponseWriter, r *http.Request) {
	setPublicCORS(w, r)
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !checkBillingRateLimit(w, r) {
		return
	}

	var inq governance.EnterpriseInquiry
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxInquiryBody)).Decode(&inq); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "request body is too large")
			return
		}
		writeJSONError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	saved, err := getBillingService().SubmitEnterpriseInquiry(r.Context(), &inq)
	switch {
	case errors.Is(err, governance.ErrInvalidInquiry):
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	case errors.Is(err, governance.ErrInquiryLimit):
		w.Header().Set("Retry-After", "3600")
		writeJSONError(w, http.StatusServiceUnavailable, "inquiries are not being accepted right now")
		return
	case err != nil:
		log.Error("failed to save an enterprise inquiry", "error", err)
		writeJSONError(w, http.StatusInternalServerError, "could not save the inquiry")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status":  "ok",
		"message": "Thanks. We read every enterprise inquiry personally and will follow up soon.",
		"id":      saved.ID,
	})
}

func handleBillingWebhook(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// This endpoint is public. With no signing secret there is no way to
	// tell a real Stripe event from a forged one, so refuse instead of
	// accepting unsigned events.
	if getBillingService().Config().WebhookSecret == "" {
		writeJSONError(w, http.StatusServiceUnavailable, "webhook signing secret is not configured")
		return
	}

	// Limit body size to 1MB
	payload, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "failed reading payload")
		return
	}

	sigHeader := r.Header.Get("Stripe-Signature")
	ev, err := getBillingService().HandleWebhook(r.Context(), payload, sigHeader)
	if err != nil {
		status := http.StatusBadRequest
		if strings.Contains(err.Error(), "duplicate") {
			// Acknowledge duplicate deliveries gracefully with 200 OK so Stripe does not endlessly retry
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":  "ignored_duplicate",
				"message": err.Error(),
			})
			return
		}
		writeJSONError(w, status, "webhook processing failed: "+err.Error())
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status":   "ok",
		"event_id": ev.ID,
		"type":     ev.Type,
	})
}

// relativeRedirectOrDefault returns target rebuilt from its parsed path and
// query when it is a safe same-site path, and fallback otherwise. Rebuilding
// from parsed parts means nothing the caller sent, such as a scheme or host,
// can reach the Location header.
func redirectLocal(w http.ResponseWriter, target string) {
	w.Header().Set("Location", relativeRedirectOrDefault(target, "/"))
	w.WriteHeader(http.StatusFound)
}

func relativeRedirectOrDefault(target, fallback string) string {
	if target == "" || !isSafeRelativeRedirect(target) {
		return fallback
	}
	u, err := url.Parse(target)
	if err != nil || u.Scheme != "" || u.Host != "" || !strings.HasPrefix(u.Path, "/") || strings.HasPrefix(u.Path, "//") {
		return fallback
	}
	return (&url.URL{Path: u.Path, RawQuery: u.RawQuery}).String()
}
