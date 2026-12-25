package ui

import (
	"os"
	"testing"
)

func TestRequireInteractiveTTY_RejectsDevNull(t *testing.T) {
	devNull, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatalf("failed to open %s: %v", os.DevNull, err)
	}
	defer func() { _ = devNull.Close() }()

	origStdin := os.Stdin
	os.Stdin = devNull
	defer func() { os.Stdin = origStdin }()

	if err := requireInteractiveTTY(); err == nil {
		t.Fatalf("expected requireInteractiveTTY to reject %s", os.DevNull)
	}
}
