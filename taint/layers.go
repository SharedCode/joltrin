package taint

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/hex"
	"io"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	maxLayers   = 3               // decode steps applied on top of each other
	minRun      = 16              // shortest encoded run worth decoding
	layerBudget = 4 * MaxArgBytes // total decoded bytes per scanned text
	gzipMagic   = "\x1f\x8b\x08"

	maxGzipHeaders = 16 // gzip headers tried in one decoded run
)

var (
	unwrap  = strings.NewReplacer("\r", "", "\n", "")
	urlSafe = strings.NewReplacer("-", "+", "_", "/")
)

// decodedLayers returns the text hidden under base64, hex and gzip, including
// encodings applied on top of each other, so the needle search can see it. It
// reports false when the data is too large to look through, and the caller then
// has to treat the call as not inspectable.
func decodedLayers(s string) ([]string, bool) {
	var out []string
	seen := map[string]bool{}
	budget := layerBudget
	work := []string{s}
	for depth := 0; depth < maxLayers && len(work) > 0; depth++ {
		var next []string
		for _, text := range work {
			for _, data := range decodeRuns(text) {
				data, ok := expandGzip(data)
				if !ok {
					return nil, false
				}
				layer := printableRuns(data)
				if layer == "" || seen[layer] {
					continue
				}
				seen[layer] = true
				if budget -= len(layer); budget < 0 {
					return nil, false
				}
				next = append(next, layer)
			}
		}
		out = append(out, next...)
		work = next
	}
	return out, true
}

// decodeRuns decodes every base64 and hex run in text, and any raw gzip stream.
// A run may have other characters of the same alphabet joined to its front
// (argument values are scanned concatenated), so every alignment is tried.
func decodeRuns(text string) [][]byte {
	var out [][]byte
	if i := strings.Index(text, gzipMagic); i >= 0 {
		out = append(out, []byte(text[i:]))
	}
	// Line wrapping is how base64 tools print, so it does not end a run.
	text = unwrap.Replace(text)
	decode := func(run string, group int, fn func(string) ([]byte, error)) {
		for k := 0; k < group && len(run)-k >= minRun; k++ {
			part := run[k:]
			if group == 4 && len(part)%4 == 1 {
				part = part[:len(part)-1]
			}
			if group == 2 {
				part = part[:len(part)&^1]
			}
			if data, err := fn(part); err == nil {
				out = append(out, data)
			}
		}
	}
	for _, run := range strings.FieldsFunc(text, func(r rune) bool { return !isBase64(r) }) {
		if len(run) < minRun {
			continue
		}
		std := urlSafe.Replace(run)
		decode(std, 4, base64.RawStdEncoding.DecodeString)
	}
	for _, run := range strings.FieldsFunc(text, func(r rune) bool { return !isHex(r) }) {
		if len(run) >= minRun {
			decode(run, 2, hex.DecodeString)
		}
	}
	return out
}

func isBase64(r rune) bool {
	return r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '+' || r == '/' || r == '-' || r == '_'
}

func isHex(r rune) bool {
	return r >= '0' && r <= '9' || r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F'
}

// expandGzip appends the contents of every gzip stream found in data. Each
// header is tried, so a fake one placed first cannot hide a real one after it.
// It reports false when there is too much to read or too many headers to try.
func expandGzip(data []byte) ([]byte, bool) {
	var found []byte // what the streams held, kept apart from data, which is only read
	var total, tries int
	for at := 0; ; {
		i := bytes.Index(data[at:], []byte(gzipMagic))
		if i < 0 {
			return slices.Concat(data, found), true
		}
		at += i
		if tries++; tries > maxGzipHeaders {
			return nil, false
		}
		// The reader goes on through following members. Trailing bytes and a
		// damaged tail are normal here, so what was read is kept.
		if zr, err := gzip.NewReader(bytes.NewReader(data[at:])); err == nil {
			plain, _ := io.ReadAll(io.LimitReader(zr, int64(MaxArgBytes-total)+1))
			if total += len(plain); total > MaxArgBytes {
				return nil, false
			}
			found = append(append(found, 0), plain...)
		}
		at += len(gzipMagic)
	}
}

// printableRuns keeps the stretches of text in decoded bytes. Decoding ordinary
// data yields noise, which is dropped so it is not scanned or decoded again.
func printableRuns(data []byte) string {
	var b strings.Builder
	start := 0
	for i := 0; i <= len(data); {
		size := 0
		if i < len(data) {
			switch c := data[i]; {
			case c >= 0x20 && c < 0x7f, c == '\t', c == '\n', c == '\r':
				size = 1
			case c >= utf8.RuneSelf:
				// Only well-formed UTF-8 counts, or half of all noise would.
				if r, n := utf8.DecodeRune(data[i:]); r != utf8.RuneError || n > 1 {
					size = n
				}
			}
		}
		if size > 0 {
			i += size
			continue
		}
		if i-start >= MinValueLen {
			b.Write(data[start:i])
			b.WriteByte(0) // keeps separate stretches from forming one match
		}
		i++
		start = i
	}
	return b.String()
}
