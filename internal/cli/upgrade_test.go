package cli

import (
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/harishphk/axen/internal/core"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestUpgradeCmdFlags(t *testing.T) {
	cmd := NewCmdUpgrade()
	flag := cmd.Flags().Lookup("force")
	if flag == nil {
		t.Fatal("expected --force flag to exist on upgrade command")
	}
	if flag.Shorthand != "f" {
		t.Errorf("expected shorthand 'f', got %q", flag.Shorthand)
	}
}

func TestUpgradeAlreadyUpToDate(t *testing.T) {
	tmpDir := t.TempDir()
	_ = os.Setenv("AXEN_TEST_HOME", tmpDir)
	defer func() { _ = os.Unsetenv("AXEN_TEST_HOME") }()

	defer core.SetReleaseTransportForTest(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"tag_name":"v0.4.0"}`)),
			Request:    r,
		}, nil
	}))()

	origVersion := core.Version
	// Set to high version so it's guaranteed to be up to date
	core.Version = "v999.0.0"
	defer func() { core.Version = origVersion }()

	cmd := NewCmdUpgrade()
	cmd.SetArgs([]string{})

	err := cmd.Execute()
	if err != nil {
		t.Fatalf("expected no error when already up to date, got: %v", err)
	}
}
