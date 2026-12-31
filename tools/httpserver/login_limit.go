package main

import (
	"crypto/sha256"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	loginUserMaxFailures = 5
	loginIPMaxFailures   = 20
	loginLockout         = 15 * time.Minute
	loginMaxTracked      = 10000
)

// trustProxyHeaders is set by -trust-proxy-headers. Without it any caller could
// pick its own address with X-Forwarded-For.
var trustProxyHeaders bool

// trustProxyHeadersFromEnv is the flag's default. A deploy can set it before
// the running image knows about it, which an unknown flag would not survive.
func trustProxyHeadersFromEnv() bool {
	v, _ := strconv.ParseBool(os.Getenv("JOLTRIN_TRUST_PROXY_HEADERS"))
	return v
}

type loginCount struct {
	n       int
	expires time.Time
}

// loginLimit counts failed logins per client IP and per account, in memory.
type loginLimit struct {
	mu      sync.Mutex
	entries map[string]loginCount
	now     func() time.Time
}

var loginLimiter = newLoginLimit()

func newLoginLimit() *loginLimit {
	return &loginLimit{entries: map[string]loginCount{}, now: time.Now}
}

// The account name comes from the caller, so hash it to keep keys small.
func loginKeys(ip, account string) (string, string) {
	sum := sha256.Sum256([]byte(account))
	return "ip:" + ip, "user:" + string(sum[:16])
}

// reserve counts one attempt, or returns how long the caller is locked out.
func (l *loginLimit) reserve(ip, account string) time.Duration {
	ipKey, userKey := loginKeys(ip, account)
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	for key, limit := range map[string]int{ipKey: loginIPMaxFailures, userKey: loginUserMaxFailures} {
		if e := l.entries[key]; e.n >= limit && now.Before(e.expires) {
			return e.expires.Sub(now)
		}
	}
	for _, key := range []string{ipKey, userKey} {
		e, ok := l.entries[key]
		if !ok && len(l.entries) >= loginMaxTracked {
			l.evict(now)
		}
		if !now.Before(e.expires) {
			e.n = 0
		}
		l.entries[key] = loginCount{n: e.n + 1, expires: now.Add(loginLockout)}
	}
	return 0
}

// evict drops the expired entries, or else the one with the fewest failures, so
// a flood of new names does not push out a locked one first.
func (l *loginLimit) evict(now time.Time) {
	var victim string
	var least loginCount
	for key, e := range l.entries {
		if !now.Before(e.expires) {
			delete(l.entries, key)
		} else if victim == "" || e.n < least.n || (e.n == least.n && e.expires.Before(least.expires)) {
			victim, least = key, e
		}
	}
	if len(l.entries) >= loginMaxTracked {
		delete(l.entries, victim)
	}
}

// release takes back one reserved attempt that was not a wrong password.
func (l *loginLimit) release(ip, account string) {
	ipKey, userKey := loginKeys(ip, account)
	l.mu.Lock()
	defer l.mu.Unlock()
	l.decrement(ipKey)
	l.decrement(userKey)
}

// succeed clears the account. The IP keeps its earlier failures, so logging in
// to one account does not reset the count for guessing at others.
func (l *loginLimit) succeed(ip, account string) {
	ipKey, userKey := loginKeys(ip, account)
	l.mu.Lock()
	defer l.mu.Unlock()
	l.decrement(ipKey)
	delete(l.entries, userKey)
}

func (l *loginLimit) decrement(key string) {
	e, ok := l.entries[key]
	if e.n <= 1 {
		delete(l.entries, key)
	} else if ok {
		e.n--
		l.entries[key] = e
	}
}

func clientIP(r *http.Request) string {
	if trustProxyHeaders {
		// The proxy appends the address it saw, so only the last one is its word.
		parts := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
		if ip := net.ParseIP(strings.TrimSpace(parts[len(parts)-1])); ip != nil {
			return ip.String()
		}
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}
