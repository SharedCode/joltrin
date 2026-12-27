package encoding

import (
	"testing"

	"github.com/sharedcode/joltrin/v5"
)

func benchHandle() sop.Handle {
	h := sop.NewHandle(sop.NewUUID())
	h.PhysicalIDB = sop.NewUUID()
	h.IsActiveIDB = true
	h.Version = 29
	h.WorkInProgressTimestamp = 1_766_000_000_000
	return h
}

func BenchmarkHandleMarshal(b *testing.B) {
	m, h := NewHandleMarshaler(), benchHandle()
	buf := make([]byte, 0, sop.HandleSizeInBytes)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := m.Marshal(h, buf); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkHandleUnmarshal(b *testing.B) {
	m := NewHandleMarshaler()
	data, _ := m.Marshal(benchHandle(), nil)
	var h sop.Handle
	b.ReportAllocs()
	for b.Loop() {
		if err := m.Unmarshal(data, &h); err != nil {
			b.Fatal(err)
		}
	}
}
