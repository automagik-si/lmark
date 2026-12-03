//go:build unix

package eval

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// acquireEvalLock serializes Chrome GPU evaluation + FPS benchmarking across parallel panes
// using an OS advisory flock on <storeRoot>/eval.lock so two panes never contend for the GPU.
func acquireEvalLock(ctx context.Context, storeRoot string, onProgress func(string)) (func(), error) {
	if storeRoot == "" {
		return func() {}, nil
	}
	lockPath := filepath.Join(storeRoot, "eval.lock")
	if err := os.MkdirAll(storeRoot, 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open eval lock: %w", err)
	}

	announced := false
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			_ = f.Truncate(0)
			_, _ = f.Seek(0, 0)
			_, _ = fmt.Fprintf(f, "%d\n", os.Getpid())
			return func() {
				_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
				_ = f.Close()
			}, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EAGAIN) {
			_ = f.Close()
			return nil, fmt.Errorf("flock %s: %w", lockPath, err)
		}
		if !announced {
			announced = true
			if onProgress != nil {
				onProgress("Waiting for exclusive GPU eval lock (another pane is running Chrome FPS pass)…")
			}
		}
		select {
		case <-ctx.Done():
			_ = f.Close()
			return nil, ctx.Err()
		case <-time.After(400 * time.Millisecond):
		}
	}
}
