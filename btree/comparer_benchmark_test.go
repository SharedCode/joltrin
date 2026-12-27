package btree

import (
	"testing"

	"github.com/sharedcode/joltrin/v5"
)

func BenchmarkCompare(b *testing.B) {
	id := sop.NewUUID()
	for name, pair := range map[string][2]any{
		"int":     {1, 2},
		"string":  {"abc", "abd"},
		"uuid":    {id, id},
		"strings": {[]string{"a", "b"}, []string{"a", "c"}},
		"any":     {[]any{"a", 1}, []any{"a", 2}},
	} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				Compare(pair[0], pair[1])
			}
		})
	}
}
