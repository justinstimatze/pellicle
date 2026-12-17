package stdin

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func openPipe(t *testing.T) (*os.File, *os.File) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close(); _ = w.Close() })
	return r, w
}

func TestReadAllTimesOutOnOpenPipe(t *testing.T) {
	r, _ := openPipe(t)
	start := time.Now()
	_, err := ReadAll(r, 100*time.Millisecond)
	if !errors.Is(err, ErrTimeout) || time.Since(start) > 2*time.Second {
		t.Fatalf("err %v after %v", err, time.Since(start))
	}
}

func TestDecodeReturnsWithoutEOF(t *testing.T) {
	r, w := openPipe(t)
	_, _ = w.WriteString(`{"a":1}`) // pipe stays open
	var v struct{ A int }
	if err := Decode(r, 2*time.Second, &v); err != nil || v.A != 1 {
		t.Fatalf("%v %+v", err, v)
	}
}

func TestDecodeTimesOutOnOpenPipe(t *testing.T) {
	r, _ := openPipe(t)
	var v any
	if err := Decode(r, 100*time.Millisecond, &v); !errors.Is(err, ErrTimeout) {
		t.Fatalf("err %v", err)
	}
}

func TestReadAllReads(t *testing.T) {
	b, err := ReadAll(strings.NewReader("x"), time.Second)
	if err != nil || string(b) != "x" {
		t.Fatal(string(b), err)
	}
}
