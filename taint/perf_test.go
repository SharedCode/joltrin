package taint

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// normalizeOnceReference is the rune-by-rune form that normalizeOnce replaced
// for ASCII. The fast path must give the same answer on every input.
func normalizeOnceReference(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			b.WriteByte(s[i])
			i++
			continue
		}
		i += size
		if unicode.IsSpace(r) || unicode.Is(unicode.Cf, r) {
			continue
		}
		lr := unicode.ToLower(r)
		if lr == utf8.RuneError {
			lr = r
		}
		b.WriteRune(lr)
	}
	return b.String()
}

func TestNormalizeOnceMatchesReference(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	pieces := []string{"a", "Z", "0", " ", "\t", "\n", "\v", "\f", "\r", "-", "_", "=", "\u00a0", "\u0085", "\u200b", "\u00ad", "\ufeff", "\u00c9", "\u00df", "\xff", "\xc3", "\x00", "\x7f"}
	for n := 0; n < 20000; n++ {
		var b strings.Builder
		for k := rng.Intn(24); k > 0; k-- {
			b.WriteString(pieces[rng.Intn(len(pieces))])
		}
		in := b.String()
		if got, want := normalizeOnce(in), normalizeOnceReference(in); got != want {
			t.Fatalf("normalizeOnce(%q) = %q, reference gives %q", in, got, want)
		}
	}
	for c := 0; c < 256; c++ {
		in := string([]byte{byte(c)})
		if got, want := normalizeOnce(in), normalizeOnceReference(in); got != want {
			t.Fatalf("byte %#x: got %q, want %q", c, got, want)
		}
	}
}

func TestNormalizeAlreadyCleanASCIIDoesNotAllocate(t *testing.T) {
	in := "alreadylowercaseandcompact0123456789"
	if allocs := testing.AllocsPerRun(100, func() { _ = Normalize(in) }); allocs != 0 {
		t.Fatalf("Normalize allocated %v times for text that needs no change", allocs)
	}
}

// The bit filter must never hide a stored value: every registered secret is
// found wherever it sits in the text, among hundreds of others.
func TestScanFindsEverySecretWithTheBitFilter(t *testing.T) {
	reg, err := NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	const total = 300
	ids := make([]string, total)
	for i := range ids {
		id, err := reg.Register("secret", "", fmt.Sprintf("tok-%04d-%s", i, strings.Repeat("x", 8+i%9)))
		if err != nil {
			t.Fatal(err)
		}
		ids[i] = id
	}
	filler := strings.Repeat("ordinary text with nothing in it ", 20)
	for i := 0; i < total; i++ {
		secret := fmt.Sprintf("tok-%04d-%s", i, strings.Repeat("x", 8+i%9))
		for _, pos := range []int{0, len(filler) / 2, len(filler)} {
			text := filler[:pos] + secret + filler[pos:]
			found := false
			for _, m := range reg.Scan(text) {
				if m.ValueID == ids[i] {
					found = true
				}
			}
			if !found {
				t.Fatalf("secret %d not found at offset %d", i, pos)
			}
		}
	}
	if got := reg.Scan(filler); len(got) != 0 {
		t.Fatalf("clean text matched %d values", len(got))
	}
}

func BenchmarkNormalizeASCII(b *testing.B) {
	s := strings.Repeat("Ordinary Text With Some Spaces And Case ", 100)
	b.SetBytes(int64(len(s)))
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = Normalize(s)
	}
}

func BenchmarkNormalizeUnicode(b *testing.B) {
	s := strings.Repeat("Ordinary Text with \u200bzero width \u00e9 chars ", 100)
	b.SetBytes(int64(len(s)))
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = Normalize(s)
	}
}
