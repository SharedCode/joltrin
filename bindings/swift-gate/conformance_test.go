package swiftgate

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// The Swift side is Tests/JoltrinSwiftTests/ConformanceTests.swift. Each language verifies the
// receipt the other wrote. Both use the key seed 1..32 and sign the raw payload bytes, so no
// agreement on JSON layout is needed.

const fixtures = "Tests/JoltrinSwiftTests/Fixtures"

type receipt struct {
	Payload   string `json:"payload"`
	Signature string `json:"signature"`
	PublicKey string `json:"publicKey"`
}

func seedKey() ed25519.PrivateKey {
	seed := make([]byte, 32)
	for i := range seed {
		seed[i] = byte(i + 1)
	}
	return ed25519.NewKeyFromSeed(seed)
}

func readReceipt(t *testing.T, name string) receipt {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(fixtures, name))
	if err != nil {
		t.Fatal(err)
	}
	var r receipt
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return r
}

func b64(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func goPayload() []byte {
	// json.Marshal writes map keys in sorted order with no spaces, like the Swift encoder.
	b, _ := json.Marshal(map[string]any{
		"version": 1, "issuer": "conformance", "action": "approve staging deploy", "session": "demo",
		"step": "approve-deploy", "nonce": "fixed-nonce", "decision": "allowed",
		"trace": []string{"plan-deploy", "approve-deploy"}, "confirmed": true, "outcome": "succeeded",
		"issuedAt": "2026-01-01T00:00:00Z",
	})
	return b
}

func TestGoVerifiesTheReceiptSwiftWrote(t *testing.T) {
	r := readReceipt(t, "swift-receipt.json")
	pub := seedKey().Public().(ed25519.PublicKey)
	if got := b64(t, r.PublicKey); string(got) != string(pub) {
		t.Fatal("the Swift receipt was signed by a different key")
	}
	payload := b64(t, r.Payload)
	if !ed25519.Verify(pub, payload, b64(t, r.Signature)) {
		t.Fatal("Swift receipt signature does not verify in Go")
	}
	var got, want map[string]any
	if err := json.Unmarshal(payload, &got); err != nil {
		t.Fatal(err)
	}
	_ = json.Unmarshal(goPayload(), &want)
	wb, _ := json.Marshal(want)
	gb, _ := json.Marshal(got)
	if string(wb) != string(gb) {
		t.Fatalf("payload differs\nswift: %s\n   go: %s", gb, wb)
	}
}

func TestGoReceiptFixtureMatchesWhatSwiftChecks(t *testing.T) {
	key := seedKey()
	payload := goPayload()
	want := receipt{
		Payload:   base64.StdEncoding.EncodeToString(payload),
		Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(key, payload)),
		PublicKey: base64.StdEncoding.EncodeToString(key.Public().(ed25519.PublicKey)),
	}
	if os.Getenv("JOLTRIN_WRITE_FIXTURES") == "1" {
		b, _ := json.MarshalIndent(want, "", "  ")
		if err := os.WriteFile(filepath.Join(fixtures, "go-receipt.json"), append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got := readReceipt(t, "go-receipt.json"); got != want {
		t.Fatal("go-receipt.json is stale: run this test with JOLTRIN_WRITE_FIXTURES=1, then the Swift tests")
	}
}
