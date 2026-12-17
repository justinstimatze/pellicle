//go:build unix

package values

import (
	"errors"
	"fmt"
	"os"
	"syscall"
	"time"
)

// lockTimeout is how long lock waits for another writer before giving up.
var lockTimeout = 10 * time.Second

// lock takes an exclusive flock on path, creating it if needed. It gives up
// with an error after lockTimeout instead of waiting forever.
func lock(path string) (func(), error) {
	return Lock(path, lockTimeout)
}

// Lock is lock with its own timeout, for callers that would rather skip
// their write than wait.
func Lock(path string, timeout time.Duration) (func(), error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(timeout)
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			_ = f.Close()
			return nil, err
		}
		if time.Now().After(deadline) {
			_ = f.Close()
			return nil, fmt.Errorf("another pellicle process has held %s for %s; try again in a moment", path, timeout)
		}
		time.Sleep(5 * time.Millisecond)
	}
	return func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN); _ = f.Close() }, nil
}
