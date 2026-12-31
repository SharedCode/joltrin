package encryption

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func key(b byte) []byte { return bytes.Repeat([]byte{b}, KeySize) }

func TestSealAndOpen(t *testing.T) {
	old := &KeyRing{Active: "a", Keys: map[string][]byte{"a": key(1)}}
	rotated := &KeyRing{Active: "b", Keys: map[string][]byte{"a": key(1), "b": key(2)}}
	for _, data := range []string{"", "hello"} {
		sealed, err := old.Seal([]byte(data), "blob 1")
		if err != nil {
			t.Fatal(err)
		}
		if got, err := rotated.Open(sealed, "blob 1"); err != nil || string(got) != data {
			t.Errorf("after rotation got %q, %v", got, err)
		}
	}
	one, _ := rotated.Seal([]byte("hello"), "blob 1")
	two, _ := rotated.Seal([]byte("hello"), "blob 1")
	if bytes.Equal(one, two) {
		t.Error("the same data gives the same bytes twice")
	}
	changed := bytes.Clone(one)
	changed[len(changed)-1] ^= 1
	otherID := bytes.Replace(one, []byte("\x01b"), []byte("\x01a"), 1)

	for name, c := range map[string]struct {
		ring   *KeyRing
		sealed []byte
		name   string
		want   error
	}{
		"missing key":    {old, one, "blob 1", ErrUnknownKey},
		"wrong key":      {&KeyRing{Active: "b", Keys: map[string][]byte{"b": key(3)}}, one, "blob 1", ErrDecrypt},
		"other blob":     {rotated, one, "blob 2", ErrDecrypt},
		"changed":        {rotated, changed, "blob 1", ErrDecrypt},
		"changed key ID": {rotated, otherID, "blob 1", ErrDecrypt},
		"plaintext":      {rotated, []byte(`{"ID":"x"}`), "blob 1", ErrNotEncrypted},
		"empty":          {rotated, nil, "blob 1", ErrNotEncrypted},
	} {
		if got, err := c.ring.Open(c.sealed, c.name); !errors.Is(err, c.want) || got != nil {
			t.Errorf("%s: got %q, %v", name, got, err)
		}
	}
	for n := range one {
		if _, err := rotated.Open(one[:n], "blob 1"); err == nil {
			t.Errorf("opened after a cut at byte %d", n)
		}
	}
}

func TestValidate(t *testing.T) {
	for name, r := range map[string]*KeyRing{
		"nil":        nil,
		"empty":      {},
		"no active":  {Active: "b", Keys: map[string][]byte{"a": key(1)}},
		"short key":  {Active: "a", Keys: map[string][]byte{"a": key(1)[:16]}},
		"long ID":    {Active: strings.Repeat("a", 256), Keys: map[string][]byte{strings.Repeat("a", 256): key(1)}},
		"short old":  {Active: "a", Keys: map[string][]byte{"a": key(1), "b": nil}},
		"without ID": {Keys: map[string][]byte{"": key(1)}},
	} {
		if r.Validate() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestPrintingARingHidesTheKeys(t *testing.T) {
	r := &KeyRing{Active: "a", Keys: map[string][]byte{"a": []byte("0123456789abcdef0123456789abcdef")}}
	for _, format := range []string{"%v", "%+v", "%#v", "%s", "%x"} {
		for _, v := range []any{r, *r} {
			if got := fmt.Sprintf(format, v); got != `KeyRing(active "a", 1 keys)` {
				t.Errorf("%s: %s", format, got)
			}
		}
	}
}
