package cache

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/sharedcode/joltrin/v5"
	"github.com/sharedcode/joltrin/v5/encryption"
)

func TestEncryptedCacheHidesNodesAndValues(t *testing.T) {
	ctx, inner := t.Context(), NewL2InMemoryCache()
	ring := func(b byte) *encryption.KeyRing {
		return &encryption.KeyRing{Active: "a", Keys: map[string][]byte{"a": bytes.Repeat([]byte{b}, encryption.KeySize)}}
	}
	c, wrong := NewL2EncryptedCache(inner, ring(1)), NewL2EncryptedCache(inner, ring(2))
	node, value, other := "N"+sop.NewUUID().String(), "V"+sop.NewUUID().String(), "V"+sop.NewUUID().String()
	secret := `{"name":"PLAINTEXT-MARKER"}`

	if err := c.SetStruct(ctx, node, secret, time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := c.SetStructs(ctx, []string{value, "plain"}, []any{secret, "a lock"}, time.Minute); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{node, value} {
		found, raw, err := inner.Get(ctx, key)
		if !found || err != nil {
			t.Fatal(found, err)
		}
		sealed, err := base64.StdEncoding.DecodeString(strings.Trim(raw, `"`))
		if err != nil || bytes.Contains(sealed, []byte("PLAINTEXT")) || !bytes.HasPrefix(sealed, []byte("JLTE")) {
			t.Errorf("the cache holds %q, %v", raw, err)
		}
		var got string
		if found, err := c.GetStruct(ctx, key, &got); !found || err != nil || got != secret {
			t.Errorf("GetStruct: %v %v %q", found, err, got)
		}
		got = ""
		if found, err := c.GetStructEx(ctx, key, &got, time.Minute); !found || err != nil || got != secret {
			t.Errorf("GetStructEx: %v %v %q", found, err, got)
		}
		got = ""
		if found, err := wrong.GetStruct(ctx, key, &got); found || err == nil || got != "" {
			t.Errorf("wrong key: %v %v %q", found, err, got)
		}
	}
	var got, lock, none string
	found, err := c.GetStructs(ctx, []string{value, "plain", other}, []any{&got, &lock, &none}, 0)
	if err != nil || !found[0] || !found[1] || found[2] || got != secret || lock != "a lock" {
		t.Errorf("GetStructs: %v %v %q %q", found, err, got, lock)
	}
	// An entry of one key put under another, and one that is not encrypted.
	var sealed []byte
	if _, err := inner.GetStruct(ctx, value, &sealed); err != nil {
		t.Fatal(err)
	}
	for _, planted := range []any{sealed, map[string]string{"name": "planted"}} {
		if err := inner.SetStruct(ctx, other, planted, time.Minute); err != nil {
			t.Fatal(err)
		}
		if found, err := c.GetStruct(ctx, other, &none); found || err == nil {
			t.Errorf("read %v", planted)
		}
	}
}

func TestEncryptedCacheHasItsOwnL1Cache(t *testing.T) {
	inner := NewL2InMemoryCache()
	c := NewL2EncryptedCache(inner, &encryption.KeyRing{})
	if l1 := GetGlobalL1Cache(c); l1 == GetGlobalL1Cache(inner) || l1.l2CacheNodes != c {
		t.Error("nodes would go around the encryption")
	}
}
