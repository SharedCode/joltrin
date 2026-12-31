package main

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseSaveConfigRequestDoesNotLogPassword(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(old)

	body := `{"registry_path":"/tmp/x","root_password":"hunter2-do-not-log"}`
	if _, err := parseSaveConfigRequest(httptest.NewRequest(http.MethodPost, "/api/config/save", strings.NewReader(body))); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(logs.String(), "hunter2-do-not-log") {
		t.Fatalf("password was logged: %s", logs.String())
	}
}
