package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dgraph-io/badger/v4"
)

func TestDatabaseUsage(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "sparse.vlog")
	if databaseUsage(file) != nil {
		t.Fatal("missing directory should have no measurement")
	}
	if err := os.WriteFile(file, []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(file, 128<<20); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(file, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	usage := databaseUsage(dir)
	if usage == nil || usage.Apparent != 128<<20 || usage.Allocated <= 0 || usage.Allocated >= usage.Apparent {
		t.Fatalf("unexpected sparse file usage: %+v", usage)
	}
}

func TestReopenDefaultValueLog(t *testing.T) {
	dir := t.TempDir()
	db, err := badger.Open(badger.DefaultOptions(filepath.Join(dir, "badger")).WithLogger(nil))
	if err != nil {
		t.Fatal(err)
	}
	value := bytes.Repeat([]byte("a"), 2<<20)
	err = db.Update(func(txn *badger.Txn) error { return txn.Set([]byte(settingKeyPrefix+"legacy"), value) })
	if closeErr := db.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	if err != nil {
		t.Fatal(err)
	}
	store, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.db.Close()
	if store.db.Opts().ValueLogFileSize != 64<<20 || store.Snapshot().Settings["legacy"] != string(value) {
		t.Fatal("expected existing value to survive the smaller value log target")
	}
}

func TestCleanupValueLog(t *testing.T) {
	failure := errors.New("unexpected failure")
	for _, tc := range []struct {
		result, errorWant error
		calls             int
	}{{nil, nil, 5}, {badger.ErrNoRewrite, nil, 1}, {badger.ErrRejected, nil, 1}, {failure, failure, 1}} {
		calls := 0
		err := cleanupValueLog(context.Background(), func(ratio float64) error {
			calls++
			if ratio != 0.5 {
				t.Errorf("unexpected discard ratio %f", ratio)
			}
			return tc.result
		})
		if calls != tc.calls || err != tc.errorWant {
			t.Fatalf("GC result %v: %d calls, error %v", tc.result, calls, err)
		}
	}
	backupMu.Lock()
	defer backupMu.Unlock()
	if err := cleanupValueLog(context.Background(), func(float64) error { return failure }); err != nil {
		t.Fatal("cleanup ran during backup")
	}
}

func TestMaintenanceTicksAndCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ticks := make(chan time.Time, 1)
	ticks <- time.Now()
	close(ticks)
	calls := 0
	maintainDatabase(ctx, ticks, func(float64) error {
		calls++
		if calls == 1 {
			return badger.ErrNoRewrite
		}
		cancel()
		return nil
	})
	if calls != 2 {
		t.Fatalf("expected startup and one tick before cancellation, got %d", calls)
	}
}

func TestReclaimSealedLogAfterRestart(t *testing.T) {
	dir := t.TempDir()
	open := func() *Store {
		store, err := openStore(dir)
		if err != nil {
			t.Fatal(err)
		}
		return store
	}
	store := open()
	oldLogs, err := filepath.Glob(filepath.Join(dir, "badger", "*.vlog"))
	if err != nil || len(oldLogs) != 1 {
		t.Fatalf("initial logs: %v, %v", oldLogs, err)
	}
	live := bytes.Repeat([]byte("b"), 256<<10)
	for _, value := range [][]byte{bytes.Repeat([]byte("a"), 2<<20), live} {
		if err := store.db.Update(func(txn *badger.Txn) error {
			return txn.Set([]byte("test:rewrite"), value)
		}); err != nil {
			t.Fatal(err)
		}
	}
	// Advance the read watermark past the replacement before compaction.
	if err := store.db.Update(func(txn *badger.Txn) error { return txn.Set([]byte("test:other"), []byte("ok")) }); err != nil {
		t.Fatal(err)
	}
	if err := store.db.Close(); err != nil {
		t.Fatal(err)
	}
	store = open()
	defer store.db.Close()
	ticks := make(chan time.Time)
	close(ticks)
	maintainDatabase(context.Background(), ticks, store.db.RunValueLogGC)
	if _, err := os.Stat(oldLogs[0]); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("obsolete log still present: %v", err)
	}
	if err := store.db.View(func(txn *badger.Txn) error {
		item, err := txn.Get([]byte("test:rewrite"))
		if err != nil {
			return err
		}
		return item.Value(func(value []byte) error {
			if !bytes.Equal(value, live) {
				return errors.New("live value changed")
			}
			return nil
		})
	}); err != nil {
		t.Fatal(err)
	}
}
