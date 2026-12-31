package main

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The bodies are cut short on purpose, so both handlers stop at decoding.
func TestSetupHandlersDoNotLogRequestBodies(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(old)

	for path, handler := range map[string]http.HandlerFunc{
		"/api/db/init":          handleInitDatabase,
		"/api/system/uninstall": handleUninstallSystem,
	} {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"admin_password":"hunter2-do-not-log"`))
		w := httptest.NewRecorder()
		handler(w, req)
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s: got %d, want 400", path, w.Code)
		}
	}
	if strings.Contains(logs.String(), "hunter2-do-not-log") {
		t.Fatalf("request body was logged: %s", logs.String())
	}
}
