//go:build !unix

package values

// lock is a no-op where flock is unavailable; writes stay atomic by rename.
func lock(string) (func(), error) { return func() {}, nil }
