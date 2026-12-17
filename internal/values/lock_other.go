//go:build !unix

package values

import "time"

// lock is a no-op where flock is unavailable; writes stay atomic by rename.
func lock(string) (func(), error) { return func() {}, nil }

// Lock is a no-op where flock is unavailable.
func Lock(string, time.Duration) (func(), error) { return func() {}, nil }
