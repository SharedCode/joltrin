package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func tryLogin(user, password, addr, forwarded string) int {
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"username":"`+user+`","password":"`+password+`"}`))
	req.RemoteAddr = addr + ":1234"
	if forwarded != "" {
		req.Header.Set("X-Forwarded-For", forwarded)
	}
	w := httptest.NewRecorder()
	handleLogin(w, req)
	return w.Code
}

func TestLoginLocksOutAccountAfterFailures(t *testing.T) {
	saved := config
	t.Cleanup(func() { config = saved })
	config = Config{}
	if err := config.SetUser("lockme", "right-password", "User"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		// A new address each time: the account limit holds on its own.
		if code := tryLogin("LockMe", "wrong", fmt.Sprintf("198.51.100.%d", i), ""); code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: got %d", i, code)
		}
	}
	if code := tryLogin("lockme", "right-password", "198.51.100.200", ""); code != http.StatusTooManyRequests {
		t.Fatalf("locked account: got %d, want 429", code)
	}
}

func TestLoginLocksOutIPAndIgnoresForwardedFor(t *testing.T) {
	saved := config
	t.Cleanup(func() { config = saved })
	config = Config{}
	for i := 0; i < 20; i++ {
		tryLogin(fmt.Sprintf("spray%d", i), "wrong", "203.0.113.7", fmt.Sprintf("10.0.0.%d", i))
	}
	if code := tryLogin("spray-next", "wrong", "203.0.113.7", "10.9.9.9"); code != http.StatusTooManyRequests {
		t.Fatalf("got %d, want 429", code)
	}
}

func TestClientIPTakesTheEntryTheProxyAppended(t *testing.T) {
	saved := trustProxyHeaders
	t.Cleanup(func() { trustProxyHeaders = saved })
	t.Setenv("JOLTRIN_TRUST_PROXY_HEADERS", "true")
	trustProxyHeaders = trustProxyHeadersFromEnv()

	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
	req.RemoteAddr = "100.100.0.1:1234"
	// The caller sent the first two, the proxy appended the last one.
	req.Header.Add("X-Forwarded-For", "10.0.0.1")
	req.Header.Add("X-Forwarded-For", "10.0.0.2, 198.51.100.9")
	if got := clientIP(req); got != "198.51.100.9" {
		t.Fatalf("clientIP = %q, want the appended 198.51.100.9", got)
	}
}
