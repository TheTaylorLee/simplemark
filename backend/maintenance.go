package main

import (
	"context"
	"errors"
	"log"
	"os"
	"syscall"
	"time"

	"github.com/dgraph-io/badger/v4"
)

type diskUsage struct {
	Allocated int64 `json:"allocatedBytes"`
	Apparent  int64 `json:"apparentBytes"`
}

// Badger keeps its files in a single directory. Sparse files only consume
// their allocated blocks, which Linux reports in 512-byte units.
func databaseUsage(dir string) *diskUsage {
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var usage diskUsage
	for _, file := range files {
		info, err := file.Info()
		if errors.Is(err, os.ErrNotExist) {
			continue // Concurrent compaction can remove a listed file.
		}
		if err != nil {
			return nil
		}
		if !info.Mode().IsRegular() {
			continue
		}
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !ok {
			return nil
		}
		usage.Allocated += stat.Blocks * 512
		usage.Apparent += info.Size()
	}
	return &usage
}

func maintainDatabase(ctx context.Context, ticks <-chan time.Time, gc func(float64) error) {
	// Check sealed logs immediately, including on short-lived restarts.
	for {
		if err := cleanupValueLog(ctx, gc); err != nil {
			log.Printf("Badger value log cleanup: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case _, ok := <-ticks:
			if !ok {
				return
			}
		}
	}
}

func cleanupValueLog(ctx context.Context, gc func(float64) error) error {
	for i := 0; i < 5 && ctx.Err() == nil; i++ {
		// Yield to active or pending backup and restore operations between files.
		if !backupMu.TryRLock() {
			break
		}
		err := gc(0.5)
		backupMu.RUnlock()
		if errors.Is(err, badger.ErrNoRewrite) || errors.Is(err, badger.ErrRejected) {
			break
		}
		if err != nil {
			return err
		}
	}
	return nil
}
