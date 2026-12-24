package core

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestIsNewerVersion(t *testing.T) {
	tests := []struct {
		v1       string
		v2       string
		expected bool
	}{
		{"v0.3.0", "v0.2.0", true},
		{"0.3.0", "0.2.0", true},
		{"v0.2.0", "v0.2.0", false},
		{"0.2.0", "0.2.0", false},
		{"v0.2.0", "v0.3.0", false},
		{"v0.1.9", "v0.2.0", false},
		{"v1.0.0", "v0.9.9", true},
		{"v0.2.1", "v0.2.0", true},
		{"v0.2.0", "v0.2.1", false},
		{"v0.2.0", "dev", true},
		{"v0.2.0", "", true},
		{"", "v0.2.0", false},
		{"", "", false},
		{"v1.0.0-rc1", "v0.9.0", true},
		{"1.0.0", "1.0.0-rc.1", true},
		{"1.0.0-rc.1", "1.0.0", false},
		{"1.0.0-rc.2", "1.0.0-rc.1", true},
		{"1.0.0+build123", "1.0.0", false},
		{"1.0.0", "1.0.0+build123", false},
	}

	for _, tc := range tests {
		result := IsNewerVersion(tc.v1, tc.v2)
		if result != tc.expected {
			t.Errorf("IsNewerVersion(%q, %q) = %v; want %v", tc.v1, tc.v2, result, tc.expected)
		}
	}
}

func TestFetchLatestCliReleaseTag(t *testing.T) {
	defer SetReleaseTransportForTest(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"tag_name": "v0.3.0"}`)),
			Request:    r,
		}, nil
	}))()

	tag, err := FetchLatestCliReleaseTag(context.Background())
	if err != nil {
		t.Fatalf("FetchLatestCliReleaseTag failed: %v", err)
	}
	if tag != "v0.3.0" {
		t.Fatalf("FetchLatestCliReleaseTag = %q; want %q", tag, "v0.3.0")
	}
}
