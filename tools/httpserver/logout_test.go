package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/sharedcode/joltrin/v5"
)

func TestLogoutRevokesSession(t *testing.T) {
	withIsolatedSessionStore(t)
	ctx := context.Background()
	access, refresh, err := currentTokenFacade().CreateSession(ctx, "root", sop.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
	req.Header.Set("Authorization", "Bearer "+access)
	w := httptest.NewRecorder()
	handleLogout(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("logout: %d %s", w.Code, w.Body.String())
	}
	if _, err := currentTokenFacade().ValidateToken(ctx, access); err == nil {
		t.Error("access token still works after logout")
	}
	if _, _, err := currentTokenFacade().Refresh(ctx, refresh); err == nil {
		t.Error("refresh token still works after logout")
	}
}

func TestValidateTokenRejectsRefreshToken(t *testing.T) {
	withIsolatedSessionStore(t)
	store := NewSessionStore(30 * time.Minute)
	_, refresh, err := store.CreateSession(context.Background(), "root", sop.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ValidateToken(context.Background(), refresh); err == nil {
		t.Error("refresh token accepted as access token")
	}
}

// Every request reads the session store, so parallel ones must not fail.
func TestValidateTokenInParallel(t *testing.T) {
	withIsolatedSessionStore(t)
	store := NewSessionStore(30 * time.Minute)
	access, _, err := store.CreateSession(context.Background(), "root", sop.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := store.ValidateToken(context.Background(), access); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
}
