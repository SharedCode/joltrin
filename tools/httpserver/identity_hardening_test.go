package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/sharedcode/joltrin/v5"
	"github.com/sharedcode/joltrin/v5/governance"
)

// An external identity provider can name a user "root".
func TestIsAdminOverride_RootNameIsNotAdmin(t *testing.T) {
	withIsolatedSessionStore(t)
	cfg := Config{SystemDB: config.SystemDB}
	token, err := currentTokenFacade().CreateToken(context.Background(), "root", sop.RoleUser)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.IsAdminOverride(context.Background(), "", "", token) {
		t.Fatal("a User token named root got admin")
	}
}

func TestOIDC_CallbackRequiresState(t *testing.T) {
	withIsolatedSessionStore(t)
	key := setupTestOIDC(governance.TierCore)
	token := makeSignedTestJWT(map[string]any{
		"sub": "s", "aud": "gh-test-id",
		"iss": "https://token.actions.githubusercontent.com",
		"exp": float64(time.Now().Add(time.Hour).Unix()),
	}, key)
	for _, query := range []string{"provider=github", "provider=github&state=made-up", ""} {
		w := httptest.NewRecorder()
		handleOIDCCallback(w, httptest.NewRequest(http.MethodGet, "/api/auth/oidc/callback?"+query+"&token="+token, nil))
		if w.Code != http.StatusBadRequest || len(w.Result().Cookies()) != 0 {
			t.Errorf("query %q: got %d, want 400 and no session", query, w.Code)
		}
	}
}
