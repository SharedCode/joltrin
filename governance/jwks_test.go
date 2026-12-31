package governance

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func signRS256(t *testing.T, key *rsa.PrivateKey, header, claims map[string]any) string {
	t.Helper()
	h, _ := json.Marshal(header)
	c, _ := json.Marshal(claims)
	input := base64.RawURLEncoding.EncodeToString(h) + "." + base64.RawURLEncoding.EncodeToString(c)
	sum := sha256.Sum256([]byte(input))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func jwksServer(t *testing.T, key *rsa.PrivateKey, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kty": "RSA", "kid": "k1", "use": "sig", "alg": "RS256",
			"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
		}}})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestJWKSVerification(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	var hits atomic.Int32
	srv := jwksServer(t, key, &hits)

	p := NewGitHubOIDCProvider(OIDCConfig{ClientID: "client", JWKSURL: srv.URL, AllowedRepositoryOwners: []string{"SharedCode"}})
	p.jwks.client = srv.Client()

	header := map[string]any{"alg": "RS256", "kid": "k1"}
	claims := func(change map[string]any) map[string]any {
		c := map[string]any{
			"sub": "u", "aud": "client", "repository_owner": "sharedcode",
			"iss": "https://token.actions.githubusercontent.com",
			"exp": float64(time.Now().Add(time.Hour).Unix()),
		}
		for k, v := range change {
			c[k] = v
		}
		return c
	}
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if _, err := p.ValidateToken(ctx, signRS256(t, key, header, claims(nil))); err != nil {
			t.Fatalf("good token: %v", err)
		}
	}

	hmacKey := key.N.Bytes()
	for name, token := range map[string]string{
		"alg none":      signRS256(t, key, map[string]any{"alg": "none", "kid": "k1"}, claims(nil)),
		"HMAC":          createTestJWT(claims(nil), hmacKey),
		"wrong key":     signRS256(t, other, header, claims(nil)),
		"unknown kid":   signRS256(t, key, map[string]any{"alg": "RS256", "kid": "k2"}, claims(nil)),
		"no kid":        signRS256(t, key, map[string]any{"alg": "RS256"}, claims(nil)),
		"wrong iss":     signRS256(t, key, header, claims(map[string]any{"iss": "https://evil.example"})),
		"wrong aud":     signRS256(t, key, header, claims(map[string]any{"aud": "other"})),
		"expired":       signRS256(t, key, header, claims(map[string]any{"exp": float64(time.Now().Add(-time.Hour).Unix())})),
		"foreign owner": signRS256(t, key, header, claims(map[string]any{"repository_owner": "attacker"})),
	} {
		if _, err := p.ValidateToken(ctx, token); err == nil {
			t.Errorf("%s: token accepted", name)
		}
	}
	if hits.Load() != 1 {
		t.Errorf("JWKS fetched %d times, want 1", hits.Load())
	}

	p.cfg.AllowedRepositoryOwners = nil
	if _, err := p.ValidateToken(ctx, signRS256(t, key, header, claims(nil))); err == nil {
		t.Error("GitHub token accepted with no allowed owners")
	}
}

func TestJWKSFetchRefusesHTTPAndInternalAddresses(t *testing.T) {
	var hits atomic.Int32
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	srv := jwksServer(t, key, &hits)
	for _, u := range []string{srv.URL, "http://example.com/keys"} {
		if _, err := newJWKSCache(u).key(context.Background(), "k1"); err == nil {
			t.Errorf("%s: fetched", u)
		}
	}
	if hits.Load() != 0 {
		t.Error("the loopback server was reached")
	}
}

func TestProviderDefaultJWKSURLs(t *testing.T) {
	for got, want := range map[string]string{
		NewGitHubOIDCProvider(OIDCConfig{}).jwks.url:                          "https://token.actions.githubusercontent.com/.well-known/jwks",
		NewOktaProvider(OIDCConfig{Domain: "a.okta.com"}).jwks.url:            "https://a.okta.com/oauth2/default/v1/keys",
		NewOktaProvider(OIDCConfig{IssuerURL: "https://b.okta.com"}).jwks.url: "https://b.okta.com/oauth2/v1/keys",
		NewEntraIDProvider(OIDCConfig{TenantID: "t1"}).jwks.url:               "https://login.microsoftonline.com/t1/discovery/v2.0/keys",
	} {
		if got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
}
