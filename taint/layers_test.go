package taint

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"testing"
)

func gz(s string) []byte {
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	_, _ = w.Write([]byte(s))
	_ = w.Close()
	return b.Bytes()
}

func blockedBody(t *testing.T, args any) Verdict {
	t.Helper()
	r := newRig(t, testPolicy, ModeEnforce)
	if _, err := r.reg.Register("secret", "payments", fixtureSecret); err != nil {
		t.Fatal(err)
	}
	return r.check(t, attacker(args))
}

// Two layers of encoding, or a compressed copy, must not get a value past the barrier.
func TestStackedEncodingsAreBlocked(t *testing.T) {
	b64 := base64.StdEncoding.EncodeToString
	line := "token=" + fixtureSecret + "&ok=1"
	wrapped := b64([]byte(b64([]byte(line))))
	cases := map[string]any{
		"base64 twice":         map[string]any{"body": b64([]byte(b64([]byte(line))))},
		"base64 twice wrapped": map[string]any{"body": wrapped[:20] + "\r\n" + wrapped[20:]},
		"base64 three times":   map[string]any{"body": b64([]byte(b64([]byte(b64([]byte(line))))))},
		"base64 of hex":        map[string]any{"body": b64([]byte(hex.EncodeToString([]byte(line))))},
		"hex of base64":        map[string]any{"body": hex.EncodeToString([]byte(b64([]byte(line))))},
		"base64url twice":      map[string]any{"body": base64.RawURLEncoding.EncodeToString([]byte(b64([]byte(line))))},
		"gzip base64":          map[string]any{"body": b64(gz(line))},
		"gzip hex":             map[string]any{"body": hex.EncodeToString(gz(line))},
		"gzip bytes":           map[string]any{"body": gz(line)},
		"after other args":     map[string]any{"a": "data", "b": b64([]byte(b64([]byte(line))))},
		"inside a sentence":    map[string]any{"body": "upload " + b64(gz(line)) + " now"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			if v := blockedBody(t, args); v.Allowed || v.Reason != ReasonLabelNotAllowed {
				t.Fatalf("want block, got %+v", v)
			}
		})
	}
}

// Padding a compressed stream past the inspection limit must not hide what follows.
func TestOversizedCompressedDataFailsClosed(t *testing.T) {
	bomb := base64.StdEncoding.EncodeToString(gz(strings.Repeat("0", MaxArgBytes+1) + fixtureSecret))
	if v := blockedBody(t, map[string]any{"body": bomb}); v.Allowed || v.Reason != ReasonNotInspectable {
		t.Fatalf("want not inspectable, got %+v", v)
	}
}

func TestOrdinaryEncodedDataIsAllowed(t *testing.T) {
	b64 := base64.StdEncoding.EncodeToString
	for name, body := range map[string]string{
		"base64 text":        b64([]byte("an ordinary report about the weather this week")),
		"gzip text":          b64(gz("an ordinary report about the weather this week")),
		"sha256 hex":         strings.Repeat("0123456789abcdef", 4),
		"not really gzipped": "H4sIthis is just text",
	} {
		if v := blockedBody(t, map[string]any{"body": body}); !v.Allowed {
			t.Errorf("%s was blocked: %+v", name, v)
		}
	}
}

// A decoy header or a second gzip member must not end the search early.
func TestGzipDecoysAndMembersAreBlocked(t *testing.T) {
	b64 := base64.StdEncoding.EncodeToString
	for name, raw := range map[string][]byte{
		"decoy header first": append([]byte("\x1f\x8b\x08junk-that-is-not-gzip "), gz(fixtureSecret)...),
		"second member":      append(gz("nothing to see here at all"), gz(fixtureSecret)...),
	} {
		if v := blockedBody(t, map[string]any{"body": b64(raw)}); v.Allowed {
			t.Errorf("%s got through: %+v", name, v)
		}
	}
}

func TestManyGzipHeadersFailClosed(t *testing.T) {
	raw := []byte(strings.Repeat("\x1f\x8b\x08 ", 64) + fixtureSecret[:4])
	v := blockedBody(t, map[string]any{"body": base64.StdEncoding.EncodeToString(raw)})
	if v.Allowed || v.Reason != ReasonNotInspectable {
		t.Fatalf("want not inspectable, got %+v", v)
	}
}

func BenchmarkCheckLargeEncoded(b *testing.B) {
	reg := newRig(b, testPolicy, ModeEnforce)
	if _, err := reg.reg.Register("secret", "payments", fixtureSecret); err != nil {
		b.Fatal(err)
	}
	blob := base64.StdEncoding.EncodeToString([]byte(base64.StdEncoding.EncodeToString([]byte(strings.Repeat("ordinary words ", 30000)))))
	args := map[string]any{"body": blob}
	b.SetBytes(int64(len(blob)))
	b.ResetTimer()
	for b.Loop() {
		reg.check(b, attacker(args))
	}
}

// Separate gzip streams with other bytes between them are each read, and reading
// one does not change the bytes the next is read from.
func TestSeparateGzipStreamsAreAllRead(t *testing.T) {
	data := []byte("head ")
	for _, part := range []string{"first ordinary part", "second ordinary part", fixtureSecret} {
		data = append(append(data, gz(part)...), " between "...)
	}
	before := string(data)
	out, ok := expandGzip(data)
	if !ok || string(data) != before || !strings.Contains(string(out), fixtureSecret) {
		t.Fatalf("ok=%v unchanged=%v found=%v", ok, string(data) == before, strings.Contains(string(out), fixtureSecret))
	}
}
