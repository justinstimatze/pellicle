// Package stdin reads input with a deadline, so a pipe that never closes
// cannot hang a command or a hook.
package stdin

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"
)

// Deadlines. Hooks and inject get a short one: Claude Code writes their input
// at once. Commands a person pipes into get a longer one. Tests shorten them.
var (
	Hook = 2 * time.Second
	User = 5 * time.Second
)

// ErrTimeout is returned when the input did not arrive in time.
var ErrTimeout = errors.New("no input before the deadline")

func within[T any](d time.Duration, f func() (T, error)) (T, error) {
	type res struct {
		v   T
		err error
	}
	ch := make(chan res, 1)
	go func() { v, err := f(); ch <- res{v, err} }()
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case r := <-ch:
		return r.v, r.err
	case <-t.C:
		var zero T
		return zero, fmt.Errorf("%w (%s)", ErrTimeout, d)
	}
}

// ReadAll reads r to its end, giving up after d. A read still blocked when
// the deadline passes is abandoned; the process is expected to exit soon.
func ReadAll(r io.Reader, d time.Duration) ([]byte, error) {
	return within(d, func() ([]byte, error) { return io.ReadAll(r) })
}

// Decode reads the first JSON value from r into v, giving up after d. It does
// not wait for r to close once the value is complete.
func Decode(r io.Reader, d time.Duration, v any) error {
	_, err := within(d, func() (struct{}, error) { return struct{}{}, json.NewDecoder(r).Decode(v) })
	return err
}

// IsTerminal reports whether r is a terminal (or other character device).
func IsTerminal(r io.Reader) bool {
	f, ok := r.(*os.File)
	if !ok {
		return false
	}
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}
