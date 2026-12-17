package statusdata

import (
	"os"
	"testing"

	"github.com/justinstimatze/pellicle/internal/testenv"
)

func TestMain(m *testing.M) {
	testenv.Clean()
	os.Exit(m.Run())
}
