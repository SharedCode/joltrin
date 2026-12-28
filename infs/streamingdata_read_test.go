package infs_test

import (
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/sharedcode/joltrin/infs"
	"github.com/sharedcode/joltrin/v5"
)

// Every Encode call is stored as one chunk. The decoder reads with a buffer that starts at 512 bytes,
// so a longer value takes more than one Read.
func TestStreamingData_ReadsEveryValueBack(t *testing.T) {
	for name, size := range map[string]int{"short": 10, "around the buffer": 509, "long": 5_000, "very long": 300_000} {
		t.Run(name, func(t *testing.T) {
			ctx, dir := t.Context(), t.TempDir()
			tx, err := infs.NewTransaction(ctx, sop.TransactionOptions{
				Mode: sop.ForWriting, StoresFolders: []string{dir}, CacheType: sop.InMemory, RegistryHashModValue: 250,
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := tx.Begin(ctx); err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			store, err := infs.NewStreamingDataStore[string](ctx, sop.StoreOptions{
				Name: "videos", IsUnique: true, SlotLength: 100, BlobStoreBaseFolderPath: dir,
			}, tx, nil)
			if err != nil {
				t.Fatal(err)
			}
			want := []string{strings.Repeat("a", size), strings.Repeat("b", size), strings.Repeat("c", size)}
			for _, key := range []string{"one", "two"} {
				enc, err := store.Add(ctx, key)
				if err != nil {
					t.Fatal(err)
				}
				for _, v := range want {
					if err := enc.Encode(key + v); err != nil {
						t.Fatal(err)
					}
				}
			}
			if ok, err := store.FindOne(ctx, "one"); !ok || err != nil {
				t.Fatal(ok, err)
			}
			dec, err := store.GetCurrentValue(ctx)
			if err != nil {
				t.Fatal(err)
			}
			for i, v := range want {
				var got string
				if err := dec.Decode(&got); err != nil {
					t.Fatalf("value %d: %v", i, err)
				}
				if got != "one"+v {
					t.Fatalf("value %d starts with %.4q, want %.4q", i, got, "one"+v)
				}
			}
			var more json.RawMessage
			if err := dec.Decode(&more); err != io.EOF {
				t.Fatalf("after the last value: got %.20s, %v, want EOF", more, err)
			}
		})
	}
}
