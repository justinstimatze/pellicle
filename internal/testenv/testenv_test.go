package testenv

import (
	"os"
	"testing"
)

func TestCleanUnsets(t *testing.T) {
	t.Setenv("PELLICLE_ALL_PROJECTS", "1")
	t.Setenv("STALE_MINUTES", "3")
	Clean()
	for _, v := range vars {
		if _, ok := os.LookupEnv(v); ok {
			t.Errorf("%s still set", v)
		}
	}
}
