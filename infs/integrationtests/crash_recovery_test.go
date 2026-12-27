//go:build integration
// +build integration

package integrationtests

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

	goredis "github.com/redis/go-redis/v9"
	"github.com/sharedcode/joltrin/adapters/redis"
	"github.com/sharedcode/joltrin/infs"
	"github.com/sharedcode/joltrin/v5"
	"github.com/sharedcode/joltrin/v5/btree"
	"github.com/sharedcode/joltrin/v5/common"
	"github.com/sharedcode/joltrin/v5/fs"
)

// One process dies in the middle of a commit, a second one cleans up after it. Redis keeps running, so
// what the dead process cached there is still around. infs/crash_recovery_test.go does the same
// without Redis.

const (
	crashRedisDB  = 1 // TestMain empties database 0 in every process.
	crashExitCode = 42
)

type crashJob struct {
	Dir  string
	Size sop.ValueDataSize
	// DieAt is the log write after which the process dies. 0 is the cleanup.
	DieAt int
	// AddFirst is how many items the first commit of a new store adds. 0 is a store that has 40 items.
	AddFirst int
	// UseFirst changes items before the cleanup, like another user of the database.
	UseFirst bool

	Used     bool
	Items    map[int]string
	Count    int64
	Logs     []string
	AddsWork bool
	Err      string
}

type dyingLog struct {
	*fs.TransactionLog
	left *int
}

func (d dyingLog) Add(ctx context.Context, tid sop.UUID, commitFunction int, payload []byte) error {
	err := d.TransactionLog.Add(ctx, tid, commitFunction, payload)
	if *d.left--; *d.left == 0 {
		os.Exit(crashExitCode)
	}
	return err
}

func crashTransactionOptions(dir string) sop.TransactionOptions {
	return sop.TransactionOptions{
		Mode: sop.ForWriting, MaxTime: time.Minute, RegistryHashModValue: 250, StoresFolders: []string{dir},
		CacheType: sop.Redis, RedisConfig: &sop.RedisCacheConfig{Address: redisConfig.Address, DB: crashRedisDB},
	}
}

func (j *crashJob) inTransaction(ctx context.Context, tx sop.Transaction, do func(btree.BtreeInterface[int, string]) error) error {
	if err := tx.Begin(ctx); err != nil {
		return err
	}
	b3, err := infs.NewBtree[int, string](ctx, sop.ConfigureStore("items", true, 4, "", j.Size, j.Dir), tx, nil)
	if err != nil {
		return err
	}
	if err := do(b3); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func crashFirstItems(added int) map[int]string {
	items := map[int]string{}
	for k := range added {
		items[k] = fmt.Sprint("old ", k)
	}
	return items
}

func addAll(ctx context.Context, b3 btree.BtreeInterface[int, string], items map[int]string) error {
	for k, v := range items {
		if ok, err := b3.Add(ctx, k, v); err != nil || !ok {
			return fmt.Errorf("add %d: %v %v", k, ok, err)
		}
	}
	return nil
}

func (j *crashJob) commitAndDie(ctx context.Context) error {
	cache := sop.GetL2Cache(crashTransactionOptions(j.Dir))
	rt, err := fs.NewReplicationTracker(ctx, []string{j.Dir}, false, cache)
	if err != nil {
		return err
	}
	sr, err := fs.NewStoreRepository(ctx, rt, fs.NewManageStoreFolder(fs.NewFileIO()), cache, 250)
	if err != nil {
		return err
	}
	two, err := common.NewTwoPhaseCommitTransaction(sop.ForWriting, time.Minute, fs.NewBlobStore(j.Dir, nil, nil), sr,
		fs.NewRegistry(true, 250, rt, cache), cache, dyingLog{fs.NewTransactionLog(cache, rt), &j.DieAt})
	if err != nil {
		return err
	}
	rt.SetTransactionID(two.GetID())
	tx, err := sop.NewTransaction(sop.ForWriting, two)
	if err != nil {
		return err
	}
	return j.inTransaction(ctx, tx, func(b3 btree.BtreeInterface[int, string]) error {
		if j.AddFirst > 0 {
			return addAll(ctx, b3, crashFirstItems(j.AddFirst))
		}
		for k := range 10 {
			if ok, err := b3.Update(ctx, k, "new"); err != nil || !ok {
				return fmt.Errorf("update %d: %v %v", k, ok, err)
			}
		}
		for k := 10; k < 25; k++ {
			if ok, err := b3.Remove(ctx, k); err != nil || !ok {
				return fmt.Errorf("remove %d: %v %v", k, ok, err)
			}
		}
		for k := 100; k < 110; k++ {
			if ok, err := b3.Add(ctx, k, "new"); err != nil || !ok {
				return fmt.Errorf("add %d: %v %v", k, ok, err)
			}
		}
		return nil
	})
}

func (j *crashJob) cleanUp(ctx context.Context) error {
	open := func(do func(btree.BtreeInterface[int, string]) error) error {
		tx, err := infs.NewTransaction(ctx, crashTransactionOptions(j.Dir))
		if err != nil {
			return err
		}
		return j.inTransaction(ctx, tx, do)
	}
	conn, err := crashRedis(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	// Old logs wait for more than an hour before they count as dead, so move the clock, here and in Redis.
	var passed time.Duration
	wait := func(d time.Duration) error {
		passed += d
		sop.Now = func() time.Time { return time.Now().Add(passed) }
		keys, err := conn.Keys(ctx, "*").Result()
		if err != nil {
			return err
		}
		for _, k := range keys {
			// A key without a TTL stays, and so does one that lives longer than the wait.
			if ttl := conn.PTTL(ctx, k).Val(); ttl > 0 {
				conn.PExpire(ctx, k, ttl-d)
			}
		}
		return nil
	}
	if err := wait(10 * time.Minute); err != nil {
		return err
	}
	if j.UseFirst {
		if err := open(func(b3 btree.BtreeInterface[int, string]) error {
			for k := range 40 {
				if ok, err := b3.Upsert(ctx, k, "later"); err != nil || !ok {
					return fmt.Errorf("upsert %d: %v %v", k, ok, err)
				}
			}
			return nil
		}); err == nil {
			j.Used = true
		}
		// Else the store refuses it: nodes of the dead transaction are in the way until the cleanup.
	}
	for i := range 4 {
		if err := wait(5 * time.Hour); err != nil {
			return err
		}
		if err := open(func(b3 btree.BtreeInterface[int, string]) error {
			j.Items, j.Count = map[int]string{}, b3.Count()
			ok, err := b3.First(ctx)
			for ; ok && err == nil; ok, err = b3.Next(ctx) {
				if j.Items[b3.GetCurrentKey().Key], err = b3.GetCurrentValue(ctx); err != nil {
					return err
				}
			}
			return err
		}); err != nil {
			return fmt.Errorf("read %d: %w", i, err)
		}
	}
	if j.Logs, err = filepath.Glob(filepath.Join(j.Dir, "translogs", "*")); err != nil {
		return err
	}
	return open(func(b3 btree.BtreeInterface[int, string]) (err error) {
		j.AddsWork, err = b3.Add(ctx, 9999, "after the cleanup")
		return err
	})
}

// Test_CrashHelper only does something in the processes that runCrashJob starts.
func Test_CrashHelper(t *testing.T) {
	file := os.Getenv("JOLTRIN_CRASH_JOB")
	if file == "" {
		return
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var j crashJob
	if err := json.Unmarshal(data, &j); err != nil {
		t.Fatal(err)
	}
	do := j.cleanUp
	if j.DieAt > 0 {
		do = j.commitAndDie
	}
	if err := do(t.Context()); err != nil {
		j.Err = err.Error()
	}
	if data, err = json.Marshal(j); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func crashRedis(ctx context.Context) (*goredis.Conn, error) {
	shared, err := redis.OpenConnection(redisConfig)
	if err != nil {
		return nil, err
	}
	conn := shared.Client.Conn()
	return conn, conn.Select(ctx, crashRedisDB).Err()
}

func runCrashJob(t *testing.T, j crashJob) (result crashJob, died bool) {
	t.Helper()
	data, err := json.Marshal(j)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "job.json")
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^Test_CrashHelper$")
	cmd.Env = append(os.Environ(), "JOLTRIN_CRASH_JOB="+file)
	if out, err := cmd.CombinedOutput(); cmd.ProcessState.ExitCode() == crashExitCode {
		return j, true
	} else if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if data, err = os.ReadFile(file); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	return result, false
}

func Test_CrashCleanupWithRedis(t *testing.T) {
	ctx := t.Context()
	conn, err := crashRedis(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	for name, size := range map[string]sop.ValueDataSize{"small": sop.SmallData, "medium": sop.MediumData, "big": sop.BigData} {
		for _, first := range []bool{false, true} {
			for _, restarted := range []bool{false, true} {
				for _, useFirst := range []bool{false, true} {
					t.Run(fmt.Sprintf("%s first=%v restarted=%v used=%v", name, first, restarted, useFirst), func(t *testing.T) {
						used := false
						for dieAt := 1; ; dieAt++ {
							got, died := crashAndCleanUp(t, conn, size, first, restarted, useFirst, dieAt)
							if !died {
								break
							}
							used = used || got.Used
						}
						if used != useFirst {
							t.Errorf("another transaction wrote before the cleanup: %v, want %v", used, useFirst)
						}
					})
				}
			}
		}
	}
}

// crashAndCleanUp returns false when the commit was done before it got to dieAt.
func crashAndCleanUp(t *testing.T, conn *goredis.Conn, size sop.ValueDataSize, first, restarted, useFirst bool, dieAt int) (got crashJob, died bool) {
	t.Helper()
	ctx, dir := t.Context(), t.TempDir()
	if err := conn.FlushDB(ctx).Err(); err != nil {
		t.Fatal(err)
	}
	before, after, addFirst := map[int]string{}, crashFirstItems(10), 10
	if !first {
		addFirst = 0
		before = crashFirstItems(40)
		if r, _ := runCrashJob(t, crashJob{Dir: dir, Size: size, AddFirst: 40, DieAt: 1000}); r.Err != "" {
			t.Fatal(r.Err)
		}
		after = maps.Clone(before)
		for k := range 25 {
			delete(after, k)
			if k < 10 {
				after[k], after[100+k] = "new", "new"
			}
		}
	}
	r, died := runCrashJob(t, crashJob{Dir: dir, Size: size, AddFirst: addFirst, DieAt: dieAt})
	if !died {
		if r.Err != "" {
			t.Fatal(r.Err)
		}
		if dieAt < 9 {
			t.Fatalf("the commit has only %d steps", dieAt-1)
		}
		return r, false
	}
	if restarted {
		conn.FlushDB(ctx)
	}
	got, _ = runCrashJob(t, crashJob{Dir: dir, Size: size, UseFirst: useFirst})
	if got.Err != "" {
		t.Errorf("died at %d: %s", dieAt, got.Err)
	}
	if got.Used {
		for k := range 40 {
			before[k], after[k] = "later", "later"
		}
	}
	if !maps.Equal(got.Items, before) && !maps.Equal(got.Items, after) {
		t.Errorf("died at %d: %d items, neither what was there before the commit nor after it", dieAt, len(got.Items))
	}
	if int(got.Count) != len(got.Items) {
		t.Errorf("died at %d: Count is %d, the store holds %d items", dieAt, got.Count, len(got.Items))
	}
	if len(got.Logs) > 0 {
		t.Errorf("died at %d: %d logs are left", dieAt, len(got.Logs))
	}
	if !got.AddsWork {
		t.Errorf("died at %d: the store does not take a new key", dieAt)
	}
	return got, true
}
