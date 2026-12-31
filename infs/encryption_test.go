package infs_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	iofs "io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sharedcode/joltrin/infs"
	"github.com/sharedcode/joltrin/v5"
	"github.com/sharedcode/joltrin/v5/btree"
	"github.com/sharedcode/joltrin/v5/encryption"
	"github.com/sharedcode/joltrin/v5/fs"
)

const secret = "PLAINTEXT-MARKER"

// testKeys makes a ring whose active key is the first ID.
func testKeys(ids ...string) *encryption.KeyRing {
	r := &encryption.KeyRing{Active: ids[0], Keys: map[string][]byte{}}
	for _, id := range ids {
		r.Keys[id] = bytes.Repeat([]byte(id), encryption.KeySize)[:encryption.KeySize]
	}
	return r
}

func plainOptions(dir string, keys *encryption.KeyRing) sop.TransactionOptions {
	return sop.TransactionOptions{
		Mode: sop.ForWriting, MaxTime: time.Minute, RegistryHashModValue: 250,
		StoresFolders: []string{dir}, CacheType: sop.InMemory, Encryption: keys,
	}
}

func replicatedOptions(dir string, keys *encryption.KeyRing) sop.TransactionOptions {
	o := plainOptions(dir, keys)
	o.StoresFolders = []string{filepath.Join(dir, "active"), filepath.Join(dir, "passive")}
	o.ErasureConfig = map[string]sop.ErasureCodingConfig{"": {
		DataShardsCount: 2, ParityShardsCount: 1, RepairCorruptedShards: true,
		BaseFolderPathsAcrossDrives: []string{filepath.Join(dir, "d1"), filepath.Join(dir, "d2"), filepath.Join(dir, "d3")},
	}}
	return o
}

type items = btree.BtreeInterface[string, string]

// inStore runs do in a transaction. Whatever it reads comes from the disk.
func inStore(ctx context.Context, o sop.TransactionOptions, size sop.ValueDataSize, do func(items) error) error {
	if err := sop.GetL2Cache(o).Clear(ctx); err != nil {
		return err
	}
	return inCachedStore(ctx, o, size, do)
}

func inCachedStore(ctx context.Context, o sop.TransactionOptions, size sop.ValueDataSize, do func(items) error) error {
	begin, open := infs.NewTransaction, infs.NewBtree[string, string]
	if o.IsReplicated() {
		begin, open = infs.NewTransactionWithReplication, infs.NewBtreeWithReplication[string, string]
	}
	tx, err := begin(ctx, o)
	if err != nil {
		return err
	}
	if err := tx.Begin(ctx); err != nil {
		return err
	}
	so := sop.ConfigureStore("items", true, 4, "", size, "")
	if size != sop.SmallData {
		so.IsValueDataGloballyCached = true
	}
	b3, err := open(ctx, so, tx, nil)
	if err != nil {
		return err
	}
	if err := do(b3); err != nil {
		return errors.Join(err, tx.Rollback(ctx))
	}
	return tx.Commit(ctx)
}

func add(ctx context.Context, from, to int) func(items) error {
	return func(b3 items) error {
		for k := from; k < to; k++ {
			if ok, err := b3.Add(ctx, fmt.Sprintf("%s-key-%03d", secret, k), fmt.Sprintf("%s-value-%d", secret, k)); err != nil || !ok {
				return fmt.Errorf("add %d: %v %w", k, ok, err)
			}
		}
		return nil
	}
}

func readAll(ctx context.Context, o sop.TransactionOptions, size sop.ValueDataSize) (map[string]string, error) {
	got := map[string]string{}
	return got, inStore(ctx, o, size, func(b3 items) error {
		ok, err := b3.First(ctx)
		for ; ok && err == nil; ok, err = b3.Next(ctx) {
			if got[b3.GetCurrentKey().Key], err = b3.GetCurrentValue(ctx); err != nil {
				return err
			}
		}
		return err
	})
}

func mustHave(t *testing.T, o sop.TransactionOptions, size sop.ValueDataSize, count int) {
	t.Helper()
	got, err := readAll(t.Context(), o, size)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != count {
		t.Errorf("%d items, want %d", len(got), count)
	}
	for k, v := range got {
		if !strings.HasPrefix(v, secret+"-value-") {
			t.Errorf("%s holds %q", k, v)
		}
	}
}

func filesWith(t *testing.T, dir, text string) []string {
	t.Helper()
	var found []string
	if err := filepath.WalkDir(dir, func(path string, d iofs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if bytes.Contains(data, []byte(text)) {
			found = append(found, path)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return found
}

func TestEncryptedDatabaseOnDisk(t *testing.T) {
	for kind, options := range map[string]func(string, *encryption.KeyRing) sop.TransactionOptions{"plain": plainOptions, "replicated": replicatedOptions} {
		for name, size := range crashSizes {
			for _, on := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s %s encrypted=%v", kind, name, on), func(t *testing.T) {
					ctx, dir := t.Context(), t.TempDir()
					var keys *encryption.KeyRing
					if on {
						keys = testKeys("a")
					}
					o := options(dir, keys)
					check := func(when string) {
						t.Helper()
						// Without encryption the marker has to be there, or this looks in the wrong place.
						if found := filesWith(t, dir, secret); on == (len(found) > 0) {
							t.Errorf("%s: plaintext in %v", when, found)
						}
					}
					if err := inStore(ctx, o, size, add(ctx, 0, 40)); err != nil {
						t.Fatal(err)
					}
					check("after a commit")
					mustHave(t, o, size, 40)

					if err := inStore(ctx, o, size, func(b3 items) error {
						for k := range 10 {
							if ok, err := b3.Update(ctx, fmt.Sprintf("%s-key-%03d", secret, k), secret+"-value-new"); err != nil || !ok {
								return fmt.Errorf("update %d: %v %w", k, ok, err)
							}
						}
						ok, err := b3.Remove(ctx, secret+"-key-039")
						if err != nil || !ok {
							return fmt.Errorf("remove: %v %w", ok, err)
						}
						check("before a commit")
						return nil
					}); err != nil {
						t.Fatal(err)
					}
					check("after an update")

					stop := errors.New("stop")
					if err := inStore(ctx, o, size, func(b3 items) error {
						if err := add(ctx, 100, 140)(b3); err != nil {
							return err
						}
						check("before a rollback")
						return stop
					}); !errors.Is(err, stop) {
						t.Fatal(err)
					}
					check("after a rollback")
					mustHave(t, o, size, 39)

					if markers := filesWith(t, dir, "JLTE"); on != (len(markers) > 0) {
						t.Errorf("%d encrypted files", len(markers))
					}
				})
			}
		}
	}
}

func TestKeyRotation(t *testing.T) {
	for name, size := range crashSizes {
		t.Run(name, func(t *testing.T) {
			ctx, dir := t.Context(), t.TempDir()
			if err := inStore(ctx, plainOptions(dir, testKeys("a")), size, add(ctx, 0, 40)); err != nil {
				t.Fatal(err)
			}
			both := plainOptions(dir, testKeys("b", "a"))
			mustHave(t, both, size, 40)
			if err := inStore(ctx, both, size, add(ctx, 40, 80)); err != nil {
				t.Fatal(err)
			}
			mustHave(t, both, size, 80)
			if len(filesWith(t, dir, "JLTE\x01\x01b")) == 0 {
				t.Error("nothing was written with the new key")
			}
			// A process that did not get the new key yet, and one that dropped the old key too early.
			if got, err := readAll(ctx, plainOptions(dir, testKeys("a")), size); !errors.Is(err, encryption.ErrUnknownKey) {
				t.Errorf("without the new key: %d items, %v", len(got), err)
			}
			if _, err := readAll(ctx, plainOptions(dir, testKeys("b")), size); !errors.Is(err, encryption.ErrUnknownKey) {
				t.Errorf("without the old key: %v", err)
			}
		})
	}
}

func TestWrongOrMissingKey(t *testing.T) {
	for kind, options := range map[string]func(string, *encryption.KeyRing) sop.TransactionOptions{"plain": plainOptions, "replicated": replicatedOptions} {
		t.Run(kind, func(t *testing.T) {
			ctx, dir := t.Context(), t.TempDir()
			o := options(dir, testKeys("a"))
			if err := inStore(ctx, o, sop.SmallData, add(ctx, 0, 40)); err != nil {
				t.Fatal(err)
			}
			wrong := &encryption.KeyRing{Active: "a", Keys: map[string][]byte{"a": testKeys("z").Keys["z"]}}
			for name, keys := range map[string]*encryption.KeyRing{"none": nil, "wrong": wrong, "other ID": testKeys("b"), "empty": {}} {
				// The caches still hold the nodes, which must not help.
				if err := inCachedStore(ctx, options(dir, keys), sop.SmallData, func(items) error { return nil }); err == nil {
					t.Errorf("%s: opened", name)
				}
			}
			// Even if the marker is gone, no one may take the data for an empty store and write over it.
			for _, folder := range o.StoresFolders {
				if err := os.Remove(filepath.Join(folder, fs.EncryptionMarkerFilename)); err != nil {
					t.Fatal(err)
				}
			}
			if got, err := readAll(ctx, options(dir, nil), sop.SmallData); err == nil {
				t.Errorf("no key and no marker: read %d items", len(got))
			}
			if err := inStore(ctx, options(dir, nil), sop.SmallData, add(ctx, 40, 41)); err == nil {
				t.Error("no key and no marker: wrote")
			}
			if err := inStore(ctx, options(dir, wrong), sop.SmallData, add(ctx, 40, 41)); err == nil {
				t.Error("wrong key and no marker: wrote")
			}
		})
	}
}

func TestEncryptionNeedsANewDatabase(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	if err := inStore(ctx, plainOptions(dir, nil), sop.SmallData, add(ctx, 0, 3)); err != nil {
		t.Fatal(err)
	}
	if err := inStore(ctx, plainOptions(dir, testKeys("a")), sop.SmallData, add(ctx, 3, 4)); err == nil {
		t.Error("turned on for a database that has plaintext")
	}
	mustHave(t, plainOptions(dir, nil), sop.SmallData, 3)
}

func TestChangedBlobFiles(t *testing.T) {
	// An added value is in its own file and in the node too, and it is read from the node.
	// After an update it is only in its own file.
	setup := func(t *testing.T, update bool) (o sop.TransactionOptions, values, nodes []string) {
		ctx, dir := t.Context(), t.TempDir()
		o = plainOptions(dir, testKeys("a"))
		if err := inStore(ctx, o, sop.BigData, add(ctx, 0, 3)); err != nil {
			t.Fatal(err)
		}
		if update {
			if err := inStore(ctx, o, sop.BigData, func(b3 items) error {
				for k := range 3 {
					if ok, err := b3.Update(ctx, fmt.Sprintf("%s-key-%03d", secret, k), fmt.Sprintf("%s-value-%d", secret, k)); err != nil || !ok {
						return fmt.Errorf("update %d: %v %w", k, ok, err)
					}
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		}
		for _, f := range filesWith(t, dir, "JLTE") {
			info, err := os.Stat(f)
			if err != nil {
				t.Fatal(err)
			}
			if info.Size() > 100 {
				nodes = append(nodes, f)
			} else if filepath.Base(f) != fs.EncryptionMarkerFilename {
				values = append(values, f)
			}
		}
		if len(values) != 3 || len(nodes) != 1 {
			t.Fatalf("%d value files, %d node files", len(values), len(nodes))
		}
		mustHave(t, o, sop.BigData, 3)
		return o, values, nodes
	}
	change := func(t *testing.T, file string, data []byte) {
		t.Helper()
		if err := os.WriteFile(file, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	readAfter := func(t *testing.T, o sop.TransactionOptions, file string, data []byte, want error) {
		t.Helper()
		change(t, file, data)
		if got, err := readAll(t.Context(), o, sop.BigData); !errors.Is(err, want) {
			t.Errorf("got %d items, %v", len(got), err)
		}
	}
	t.Run("swapped", func(t *testing.T) {
		o, values, _ := setup(t, true)
		other, err := os.ReadFile(values[1])
		if err != nil {
			t.Fatal(err)
		}
		readAfter(t, o, values[0], other, encryption.ErrDecrypt)
	})
	t.Run("plaintext value", func(t *testing.T) {
		o, values, _ := setup(t, true)
		readAfter(t, o, values[0], []byte(`"planted"`), encryption.ErrNotEncrypted)
	})
	t.Run("value that is in the node too", func(t *testing.T) {
		o, values, _ := setup(t, false)
		want, err := readAll(t.Context(), o, sop.BigData)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range values {
			change(t, f, []byte(`"planted"`))
		}
		// An error is fine, a planted value is not.
		if got, err := readAll(t.Context(), o, sop.BigData); err == nil && !maps.Equal(got, want) {
			t.Errorf("got %v", got)
		}
	})
	t.Run("plaintext node", func(t *testing.T) {
		o, _, nodes := setup(t, false)
		readAfter(t, o, nodes[0], []byte(`{"Slots":[],"Count":0}`), encryption.ErrNotEncrypted)
	})
}

func TestEncryptedStoreWithManyWriters(t *testing.T) {
	ctx, o := t.Context(), plainOptions(t.TempDir(), testKeys("a"))
	if err := inStore(ctx, o, sop.MediumData, add(ctx, 0, 40)); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var lock sync.Mutex
	want := 40
	for w := range 6 {
		wg.Go(func() {
			from := 100 + 10*w
			// A commit can lose against the others. Then nothing of it may stay.
			if err := inCachedStore(ctx, o, sop.MediumData, add(ctx, from, from+10)); err != nil {
				t.Log(err)
				return
			}
			lock.Lock()
			defer lock.Unlock()
			want += 10
		})
	}
	wg.Wait()
	if want == 40 {
		t.Error("no writer got through")
	}
	mustHave(t, o, sop.MediumData, want)
}

func TestCrashInAnEncryptedDatabase(t *testing.T) {
	for name, size := range crashSizes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			if err := fs.CheckEncryption([]string{dir}, testKeys("a")); err != nil {
				t.Fatal(err)
			}
			before := map[int]string{}
			write(t, dir, size, func(string) {}, func(ctx context.Context, b3 btree.BtreeInterface[int, string]) {
				for k := range 40 {
					before[k] = fmt.Sprint(secret, " old ", k)
					b3.Add(ctx, k, before[k])
				}
			})
			after := maps.Clone(before)
			logs := 0
			for _, c := range writeAndCopy(t, dir, size, func(ctx context.Context, b3 btree.BtreeInterface[int, string]) {
				for k := range 10 {
					after[k] = fmt.Sprint(secret, " new ", k)
					b3.Update(ctx, k, after[k])
				}
				for k := 100; k < 120; k++ {
					after[k] = fmt.Sprint(secret, " new ", k)
					b3.Add(ctx, k, after[k])
				}
			}) {
				t.Run("step "+c.step, func(t *testing.T) {
					left, _ := filepath.Glob(filepath.Join(c.dir, "translogs", "*"))
					logs += len(left)
					if found := filesWith(t, c.dir, secret); len(found) > 0 {
						t.Errorf("plaintext after the crash in %v", found)
					}
					got := recoverCopy(t, recovery{Dir: c.dir, Size: size})
					if !maps.Equal(got.Items, before) && !maps.Equal(got.Items, after) {
						t.Errorf("%d items: neither what was there before the commit nor after it", len(got.Items))
					}
					if found := filesWith(t, c.dir, secret); len(found) > 0 {
						t.Errorf("plaintext after the cleanup in %v", found)
					}
				})
			}
			if logs == 0 {
				t.Error("no copy had a transaction log")
			}
		})
	}
}
