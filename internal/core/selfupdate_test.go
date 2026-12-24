package core

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func mockReleaseTransport(tag string) http.RoundTripper {
	return roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/repos/harishphk/axen/releases/latest" {
			body, _ := json.Marshal(githubRelease{TagName: tag})
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(bytes.NewReader(body)),
				Request:    r,
			}, nil
		}
		return &http.Response{
			StatusCode: http.StatusNotFound,
			Body:       io.NopCloser(strings.NewReader("not found")),
			Request:    r,
		}, nil
	})
}

func TestUpgradeSelfAlreadyUpToDate(t *testing.T) {
	tmpDir := t.TempDir()
	_ = os.Setenv("AXEN_TEST_HOME", tmpDir)
	defer func() { _ = os.Unsetenv("AXEN_TEST_HOME") }()

	defer SetReleaseTransportForTest(mockReleaseTransport("v0.4.0"))()

	origVersion := Version
	Version = "v999.0.0"
	defer func() { Version = origVersion }()

	res, err := UpgradeSelf(context.Background(), false, nil)
	if err != nil {
		t.Fatalf("expected no error when already up to date, got: %v", err)
	}
	if !res.AlreadyUpToDate {
		t.Errorf("expected AlreadyUpToDate to be true")
	}
}

func TestUpgradeSelfRejectsInvalidTag(t *testing.T) {
	defer SetReleaseTransportForTest(mockReleaseTransport("../../evil"))()

	origVersion := Version
	Version = "v0.1.0"
	defer func() { Version = origVersion }()

	_, err := UpgradeSelf(context.Background(), false, nil)
	if err == nil || !strings.Contains(err.Error(), "could not determine latest release tag") {
		t.Fatalf("expected invalid tag to be rejected by FetchLatestCliReleaseTag, got: %v", err)
	}
}

func TestExtractBinaryTarGz(t *testing.T) {
	binaryContent := []byte("#!/bin/sh\necho 'hello from mock binary'\n")
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)

	header := &tar.Header{
		Name:     "axen",
		Mode:     0755,
		Size:     int64(len(binaryContent)),
		Typeflag: tar.TypeReg,
	}
	if err := tw.WriteHeader(header); err != nil {
		t.Fatalf("failed to write tar header: %v", err)
	}
	if _, err := tw.Write(binaryContent); err != nil {
		t.Fatalf("failed to write binary content: %v", err)
	}
	_ = tw.Close()
	_ = gw.Close()

	archiveBytes := buf.Bytes()

	var out bytes.Buffer
	err := extractBinaryToWriter(bytes.NewReader(archiveBytes), int64(len(archiveBytes)), "linux", "axen", &out)
	if err != nil {
		t.Fatalf("extractBinaryToWriter failed: %v", err)
	}
	if !bytes.Equal(out.Bytes(), binaryContent) {
		t.Fatalf("extracted content mismatch: got %q, want %q", out.Bytes(), binaryContent)
	}

	// Test missing binary
	out.Reset()
	err = extractBinaryToWriter(bytes.NewReader(archiveBytes), int64(len(archiveBytes)), "linux", "nonexistent", &out)
	if err == nil {
		t.Fatal("expected error for missing binary, got nil")
	}

	// Test symlink entry with matching basename is ignored
	var symBuf bytes.Buffer
	symGW := gzip.NewWriter(&symBuf)
	symTW := tar.NewWriter(symGW)
	_ = symTW.WriteHeader(&tar.Header{
		Name:     "axen",
		Typeflag: tar.TypeSymlink,
		Linkname: "/etc/passwd",
	})
	_ = symTW.Close()
	_ = symGW.Close()
	out.Reset()
	err = extractBinaryToWriter(bytes.NewReader(symBuf.Bytes()), int64(symBuf.Len()), "linux", "axen", &out)
	if err == nil {
		t.Fatal("expected symlink tar entry to be ignored and return not found error")
	}
}

func TestExtractBinaryZip(t *testing.T) {
	binaryContent := []byte("MZ_MOCK_WINDOWS_EXE")
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	f, err := zw.Create("axen.exe")
	if err != nil {
		t.Fatalf("failed to create file in zip: %v", err)
	}
	if _, err := f.Write(binaryContent); err != nil {
		t.Fatalf("failed to write to zip: %v", err)
	}
	_ = zw.Close()

	archiveBytes := buf.Bytes()

	var out bytes.Buffer
	err = extractBinaryToWriter(bytes.NewReader(archiveBytes), int64(len(archiveBytes)), "windows", "axen.exe", &out)
	if err != nil {
		t.Fatalf("extractBinaryToWriter failed: %v", err)
	}
	if !bytes.Equal(out.Bytes(), binaryContent) {
		t.Fatalf("extracted zip content mismatch: got %q, want %q", out.Bytes(), binaryContent)
	}

	// Test missing binary
	out.Reset()
	err = extractBinaryToWriter(bytes.NewReader(archiveBytes), int64(len(archiveBytes)), "windows", "other.exe", &out)
	if err == nil {
		t.Fatal("expected error for missing binary, got nil")
	}
}

func TestDownloadFileToTempComputesChecksum(t *testing.T) {
	payload := []byte("mock archive payload")
	sum := sha256.Sum256(payload)
	wantHash := hex.EncodeToString(sum[:])

	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(bytes.NewReader(payload)),
				Request:    r,
			}, nil
		}),
	}

	tmp, gotHash, err := downloadFileToTemp(context.Background(), client, "https://github.com/harishphk/axen/releases/download/v0.4.0/test.tar.gz", 1024)
	if err != nil {
		t.Fatalf("downloadFileToTemp failed: %v", err)
	}
	defer func() {
		name := tmp.Name()
		_ = tmp.Close()
		_ = os.Remove(name)
	}()

	if gotHash != wantHash {
		t.Fatalf("checksum mismatch: got %s, want %s", gotHash, wantHash)
	}
}

func TestUpgradeSelfDevBuild(t *testing.T) {
	defer SetReleaseTransportForTest(mockReleaseTransport("v0.4.0"))()

	origVersion := Version
	Version = "dev"
	defer func() { Version = origVersion }()

	res, err := UpgradeSelf(context.Background(), false, nil)
	if err != nil {
		t.Fatalf("expected no error for dev build check, got: %v", err)
	}
	if !res.IsDevBuild {
		t.Errorf("expected IsDevBuild to be true")
	}
}
