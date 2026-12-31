package infs_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/sharedcode/joltrin/infs"
	"github.com/sharedcode/joltrin/v5"
	"github.com/sharedcode/joltrin/v5/btree"
	l2 "github.com/sharedcode/joltrin/v5/cache"
	"github.com/sharedcode/joltrin/v5/common"
	"github.com/sharedcode/joltrin/v5/fs"
)

// These tests copy the database after every step of a commit. A copy is what a crash at that moment
// leaves on disk. A new process then opens the copy, so nothing in memory can help it.

type crashLog struct {
	*fs.TransactionLog
	step func(name string)
}

func (c crashLog) Add(ctx context.Context, tid sop.UUID, commitFunction int, payload []byte) error {
	err := c.TransactionLog.Add(ctx, tid, commitFunction, payload)
	c.step(fmt.Sprintf("%02d", commitFunction))
	return err
}

func (c crashLog) PriorityLog() sop.TransactionPriorityLog {
	return crashPriorityLog{c.TransactionLog.PriorityLog(), c.step}
}

// The updated nodes are switched over right before the priority log goes away.
type crashPriorityLog struct {
	sop.TransactionPriorityLog
	step func(name string)
}

func (c crashPriorityLog) Remove(ctx context.Context, tid sop.UUID) error {
	c.step("11 switched")
	err := c.TransactionPriorityLog.Remove(ctx, tid)
	c.step("11 switched, no priority log")
	return err
}

func crashOptions(dir string) sop.TransactionOptions {
	options := sop.TransactionOptions{
		Mode: sop.ForWriting, MaxTime: time.Minute, RegistryHashModValue: 250,
		StoresFolders: []string{dir}, CacheType: sop.InMemory,
	}
	if _, err := os.Stat(filepath.Join(dir, fs.EncryptionMarkerFilename)); err == nil {
		options.Encryption = testKeys("a")
	}
	return options
}

func openCrashItems(ctx context.Context, tx sop.Transaction, dir string, size sop.ValueDataSize) (btree.BtreeInterface[int, string], error) {
	return infs.NewBtree[int, string](ctx, sop.ConfigureStore("items", true, 4, "", size, dir), tx, nil)
}

func write(t *testing.T, dir string, size sop.ValueDataSize, step func(string), change func(context.Context, btree.BtreeInterface[int, string])) {
	t.Helper()
	ctx, cache := t.Context(), sop.GetL2Cache(crashOptions(dir))
	rt, err := fs.NewReplicationTracker(ctx, []string{dir}, false, cache)
	if err != nil {
		t.Fatal(err)
	}
	sr, err := fs.NewStoreRepository(ctx, rt, fs.NewManageStoreFolder(fs.NewFileIO()), cache, 250)
	if err != nil {
		t.Fatal(err)
	}
	blobs, dataCache := fs.NewBlobStore(dir, nil, nil), cache
	if keys := crashOptions(dir).Encryption; keys != nil {
		blobs, dataCache = fs.NewEncryptedBlobStore(blobs, keys), l2.NewL2EncryptedCache(cache, keys)
	}
	two, err := common.NewTwoPhaseCommitTransaction(sop.ForWriting, time.Minute, blobs, sr,
		fs.NewRegistry(true, 250, rt, cache), dataCache, crashLog{fs.NewTransactionLog(cache, rt), step})
	if err != nil {
		t.Fatal(err)
	}
	rt.SetTransactionID(two.GetID())
	tx, err := sop.NewTransaction(sop.ForWriting, two)
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Begin(ctx); err != nil {
		t.Fatal(err)
	}
	b3, err := openCrashItems(ctx, tx, dir, size)
	if err != nil {
		t.Fatal(err)
	}
	change(ctx, b3)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

type crashCopy struct{ dir, step string }

// writeAndCopy does the change and returns a copy of the database for every step of its commit.
func writeAndCopy(t *testing.T, dir string, size sop.ValueDataSize, change func(context.Context, btree.BtreeInterface[int, string])) []crashCopy {
	t.Helper()
	var copies []crashCopy
	write(t, dir, size, func(step string) {
		if len(copies) > 0 && copies[len(copies)-1].step == step {
			return
		}
		c := filepath.Join(t.TempDir(), "db")
		if err := os.CopyFS(c, os.DirFS(dir)); err != nil {
			t.Error(err)
		}
		copies = append(copies, crashCopy{c, step})
	}, change)
	if len(copies) < 8 {
		t.Fatalf("only %d steps copied", len(copies))
	}
	return copies
}

type recovery struct {
	Dir  string
	Size sop.ValueDataSize
	// UseFirst adds items before the cleanup, like another user of the database.
	UseFirst bool
	// UpdateFirst does the same with the items that are there.
	UpdateFirst bool
	// DropFirst deletes the store before the cleanup.
	DropFirst bool

	Used     []int
	Updated  bool
	Items    map[int]string
	Count    int64
	Logs     int
	AddsWork bool
	Err      string
}

// TestRecoverHelper only does something in the process that recoverCopy starts.
func TestRecoverHelper(t *testing.T) {
	file := os.Getenv("JOLTRIN_RECOVERY")
	if file == "" {
		return
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var r recovery
	if err := json.Unmarshal(data, &r); err != nil {
		t.Fatal(err)
	}
	if err := r.run(t.Context()); err != nil {
		r.Err = err.Error()
	}
	if data, err = json.Marshal(r); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func (r *recovery) run(ctx context.Context) error {
	inTx := func(do func(btree.BtreeInterface[int, string]) error) error {
		tx, err := infs.NewTransaction(ctx, crashOptions(r.Dir))
		if err != nil {
			return err
		}
		if err := tx.Begin(ctx); err != nil {
			return err
		}
		b3, err := openCrashItems(ctx, tx, r.Dir, r.Size)
		if err != nil {
			return err
		}
		if err := do(b3); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	read := func(b3 btree.BtreeInterface[int, string]) error {
		r.Items, r.Count = map[int]string{}, b3.Count()
		ok, err := b3.First(ctx)
		for ; ok && err == nil; ok, err = b3.Next(ctx) {
			if r.Items[b3.GetCurrentKey().Key], err = b3.GetCurrentValue(ctx); err != nil {
				return err
			}
		}
		return err
	}
	if r.UseFirst {
		if err := inTx(func(b3 btree.BtreeInterface[int, string]) error {
			for k := 9000; k < 9005; k++ {
				if ok, err := b3.Add(ctx, k, "later"); err != nil {
					return err
				} else if ok {
					r.Used = append(r.Used, k)
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	if r.UpdateFirst {
		// The nodes that the dead transaction was changing refuse this until the cleanup.
		r.Updated = nil == inTx(func(b3 btree.BtreeInterface[int, string]) error {
			for k := range 40 {
				if ok, err := b3.Upsert(ctx, k, "later"); err != nil || !ok {
					return fmt.Errorf("upsert %d: %v %w", k, ok, err)
				}
			}
			return nil
		})
	}
	if r.DropFirst {
		if err := infs.RemoveBtree(ctx, "items", []string{r.Dir}, nil, sop.InMemory); err != nil {
			return err
		}
	}
	// Old logs wait for more than an hour before they count as dead, so move the clock.
	now := time.Now
	for i := range 4 {
		sop.Now = func() time.Time { return now().Add(time.Duration(i*5) * time.Hour) }
		if err := inTx(read); err != nil {
			return err
		}
	}
	logs, err := filepath.Glob(filepath.Join(r.Dir, "translogs", "*"))
	if err != nil {
		return err
	}
	r.Logs = len(logs)
	return inTx(func(b3 btree.BtreeInterface[int, string]) (err error) {
		r.AddsWork, err = b3.Add(ctx, 9999, "after the cleanup")
		return err
	})
}

func recoverCopy(t *testing.T, r recovery) recovery {
	t.Helper()
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "recovery.json")
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestRecoverHelper$")
	cmd.Env = append(os.Environ(), "JOLTRIN_RECOVERY="+file)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if data, err = os.ReadFile(file); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &r); err != nil {
		t.Fatal(err)
	}
	if r.Err != "" {
		t.Errorf("recovery failed: %s", r.Err)
	}
	if r.Logs != 0 {
		t.Errorf("%d logs of the dead transaction are left", r.Logs)
	}
	if !r.AddsWork {
		t.Error("the store does not take a new key after the cleanup")
	}
	return r
}

var crashSizes = map[string]sop.ValueDataSize{"small": sop.SmallData, "medium": sop.MediumData, "big": sop.BigData}

func TestCrashLeavesAllOfACommitOrNothing(t *testing.T) {
	for name, size := range crashSizes {
		for _, added := range []int{10, 1500} {
			// 1,500 new items make log entries of more than 64 KB, for values and for nodes. Once is enough.
			if added == 1500 && size != sop.MediumData {
				continue
			}
			t.Run(fmt.Sprint(name, " ", added), func(t *testing.T) {
				t.Parallel()
				dir := t.TempDir()
				before := map[int]string{}
				write(t, dir, size, func(string) {}, func(ctx context.Context, b3 btree.BtreeInterface[int, string]) {
					for k := range 40 {
						before[k] = fmt.Sprint("old ", k)
						b3.Add(ctx, k, before[k])
					}
				})
				after := maps.Clone(before)
				copies := writeAndCopy(t, dir, size, func(ctx context.Context, b3 btree.BtreeInterface[int, string]) {
					for k := range 10 {
						after[k] = fmt.Sprint("new ", k)
						b3.Update(ctx, k, after[k])
					}
					for k := 10; k < 25; k++ {
						delete(after, k)
						b3.Remove(ctx, k)
					}
					for k := 100; k < 100+added; k++ {
						after[k] = fmt.Sprint("new ", k)
						b3.Add(ctx, k, after[k])
					}
				})
				for _, c := range copies {
					t.Run("step "+c.step, func(t *testing.T) {
						got := recoverCopy(t, recovery{Dir: c.dir, Size: size})
						if !maps.Equal(got.Items, before) && !maps.Equal(got.Items, after) {
							t.Errorf("%d items: neither what was there before the commit nor after it", len(got.Items))
						}
						if int(got.Count) != len(got.Items) {
							t.Errorf("Count is %d, the store holds %d items", got.Count, len(got.Items))
						}
					})
				}
			})
		}
	}
}

func TestCleanupKeepsWhatOthersUpdated(t *testing.T) {
	for name, size := range crashSizes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			write(t, dir, size, func(string) {}, func(ctx context.Context, b3 btree.BtreeInterface[int, string]) {
				for k := range 40 {
					b3.Add(ctx, k, "old")
				}
			})
			updated := 0
			for _, c := range writeAndCopy(t, dir, size, func(ctx context.Context, b3 btree.BtreeInterface[int, string]) {
				for k := range 10 {
					b3.Update(ctx, k, "new")
				}
			}) {
				t.Run("step "+c.step, func(t *testing.T) {
					got := recoverCopy(t, recovery{Dir: c.dir, Size: size, UpdateFirst: true})
					if len(got.Items) != 40 {
						t.Errorf("%d of 40 items are left", len(got.Items))
					}
					if !got.Updated {
						return
					}
					updated++
					for k, v := range got.Items {
						if v != "later" {
							t.Errorf("item %d is %q, another transaction saved %q", k, v, "later")
						}
					}
				})
			}
			if updated == 0 {
				t.Error("no step let another transaction write before the cleanup")
			}
		})
	}
}

// The store is deleted after the crash, and a new one with the same name is made before the cleanup.
// A log that can never be finished would also keep the logs after it from being cleaned up.
func TestCleanupFinishesWhenTheStoreIsGone(t *testing.T) {
	for name, size := range crashSizes {
		for _, first := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s first commit=%v", name, first), func(t *testing.T) {
				t.Parallel()
				dir := t.TempDir()
				add := func(ctx context.Context, b3 btree.BtreeInterface[int, string]) {
					n := int(b3.Count())
					for k := range n + 40 {
						b3.Upsert(ctx, k, "value")
					}
				}
				if !first {
					write(t, dir, size, func(string) {}, add)
				}
				for _, c := range writeAndCopy(t, dir, size, add) {
					t.Run("step "+c.step, func(t *testing.T) {
						if got := recoverCopy(t, recovery{Dir: c.dir, Size: size, DropFirst: true}); len(got.Items) != 0 || got.Count != 0 {
							t.Errorf("the new store has %d items and a count of %d", len(got.Items), got.Count)
						}
					})
				}
			})
		}
	}
}

func TestCrashInTheFirstCommitOfAStore(t *testing.T) {
	for name, size := range crashSizes {
		if size == sop.MediumData {
			continue // Takes the same path as big here.
		}
		for _, exists := range []bool{false, true} {
			// Three items fit in the root node, 40 do not.
			for _, added := range []int{3, 40} {
				for _, useFirst := range []bool{false, true} {
					t.Run(fmt.Sprintf("%s %d exists=%v used=%v", name, added, exists, useFirst), func(t *testing.T) {
						t.Parallel()
						dir := t.TempDir()
						if exists {
							write(t, dir, size, func(string) {}, func(context.Context, btree.BtreeInterface[int, string]) {})
						}
						copies := writeAndCopy(t, dir, size, func(ctx context.Context, b3 btree.BtreeInterface[int, string]) {
							for k := range added {
								b3.Add(ctx, k, "first")
							}
						})
						for _, c := range copies {
							t.Run("step "+c.step, func(t *testing.T) {
								got := recoverCopy(t, recovery{Dir: c.dir, Size: size, UseFirst: useFirst})
								for _, k := range got.Used {
									if got.Items[k] != "later" {
										t.Errorf("the cleanup lost item %d that another transaction committed", k)
									}
								}
								if first := len(got.Items) - len(got.Used); first != 0 && first != added {
									t.Errorf("%d of the %d items of the first commit are left", first, added)
								}
								// Not checked for a store that was used: when the crash came before the new count was
								// saved, the items of the first commit stay but are not counted.
								if !useFirst && int(got.Count) != len(got.Items) {
									t.Errorf("Count is %d, the store holds %d items", got.Count, len(got.Items))
								}
							})
						}
					})
				}
			}
		}
	}
}
