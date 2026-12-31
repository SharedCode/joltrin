package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/sharedcode/joltrin/v5"
)

// Every valid token used to be marked IsSystem, which made a Guest an admin.
func TestWithAuth_OnlyAdminIsAdmin(t *testing.T) {
	withIsolatedSessionStore(t)
	config.ConfigFile = filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(config.ConfigFile, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}

	call := func(role, method, path string) (int, bool) {
		token, _, err := currentTokenFacade().CreateSession(context.Background(), "someone-"+role, role)
		if err != nil {
			t.Fatal(err)
		}
		admin := false
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		withAuth(func(w http.ResponseWriter, r *http.Request) {
			admin = isAdminRoleInContext(r.Context())
		})(w, req)
		return w.Code, admin
	}

	restricted := []struct{ method, path string }{
		{http.MethodPost, "/api/config/save"},
		{http.MethodGet, "/api/config/validate-path"},
		{http.MethodGet, "/api/config/environments"},
		{http.MethodPost, "/api/config/environments/delete"},
		{http.MethodPost, "/api/db/init"},
		{http.MethodPost, "/api/databases"},
		{http.MethodDelete, "/api/databases"},
		{http.MethodPost, "/api/databases/update"},
		{http.MethodPost, "/api/system/uninstall"},
	}
	for _, role := range []string{sop.RoleGuest, sop.RoleUser} {
		for _, route := range restricted {
			if code, _ := call(role, route.method, route.path); code != http.StatusForbidden {
				t.Errorf("%s %s %s: got %d, want 403", role, route.method, route.path, code)
			}
		}
		for _, path := range []string{"/api/databases", "/api/store/items"} {
			code, admin := call(role, http.MethodGet, path)
			if code != http.StatusOK || admin {
				t.Errorf("%s GET %s: code %d admin %v, want 200 and not admin", role, path, code, admin)
			}
		}
	}
	for _, route := range restricted {
		if code, admin := call(sop.RoleAdmin, route.method, route.path); code != http.StatusOK || !admin {
			t.Errorf("Admin %s %s: code %d admin %v", route.method, route.path, code, admin)
		}
	}
}
