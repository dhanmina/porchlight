package app

import (
	"fmt"
	"io"
	"os"
	"testing"

	"github.com/dhanmina/porchlight/logs"
	"github.com/dhanmina/porchlight/store"
)

// The tests take seconds and not minutes, because they do not wait for slow passwords or
// for the disk. What Porchlight really uses is checked first.
func TestMain(m *testing.M) {
	if hashRepeats < 600_000 || store.Synchronous != "NORMAL" {
		fmt.Println("Porchlight must be slow and careful here")
		os.Exit(1)
	}
	hashRepeats, store.Synchronous = 1000, "OFF"
	logs.To(io.Discard)
	os.Exit(m.Run())
}
