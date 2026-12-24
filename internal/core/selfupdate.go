package core

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	maxChecksumFileSize = 1 << 20   // 1 MiB
	maxArchiveSize      = 200 << 20 // 200 MiB
	maxBinarySize       = 200 << 20 // 200 MiB
)

// SelfUpdateResult holds the outcome of a self-upgrade attempt.
type SelfUpdateResult struct {
	AlreadyUpToDate bool
	IsDevBuild      bool
	CurrentVersion  string
	NewVersion      string
	ExecutablePath  string
}

// UpgradeSelf performs a native in-process upgrade of the running binary.
// It uses only the Go standard library to check versions, download release archives,
// verify SHA-256 checksums, and atomically replace the current executable.
func UpgradeSelf(ctx context.Context, force bool, onProgress func(string)) (*SelfUpdateResult, error) {
	currentVersion := Version

	// 1. Resolve latest release tag
	latestTag, err := FetchLatestCliReleaseTag(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch latest release: %w", err)
	}
	if !validReleaseTagRegex.MatchString(latestTag) {
		return nil, fmt.Errorf("invalid release tag format %q", latestTag)
	}

	// 2. Safeguard for local development builds: do not overwrite without --force
	if currentVersion == "dev" && !force {
		return &SelfUpdateResult{
			IsDevBuild:     true,
			CurrentVersion: currentVersion,
			NewVersion:     latestTag,
		}, nil
	}

	// 3. Check if already up to date
	if !force && !IsNewerVersion(latestTag, currentVersion) {
		return &SelfUpdateResult{
			AlreadyUpToDate: true,
			CurrentVersion:  currentVersion,
			NewVersion:      latestTag,
		}, nil
	}

	// 4. Locate current executable and check for Homebrew installation
	exePath, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("failed to find current executable path: %w", err)
	}
	exePath, err = filepath.EvalSymlinks(exePath)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve symlink for %s: %w", exePath, err)
	}
	if strings.Contains(exePath, "/Cellar/") || strings.Contains(exePath, "/homebrew/") {
		return nil, fmt.Errorf("axen was installed via Homebrew (%s)\nPlease upgrade using: brew upgrade axen", exePath)
	}

	// 5. Build URLs and file metadata
	versionNum := strings.TrimPrefix(latestTag, "v")
	osName := runtime.GOOS
	archName := runtime.GOARCH

	ext := ".tar.gz"
	binaryName := "axen"
	if osName == "windows" {
		ext = ".zip"
		binaryName = "axen.exe"
	}
	fileName := fmt.Sprintf("axen_%s_%s_%s%s", versionNum, osName, archName, ext)
	downloadURL := fmt.Sprintf("%s/harishphk/axen/releases/download/%s/%s", githubWebBaseURL, latestTag, fileName)
	checksumURL := fmt.Sprintf("%s/harishphk/axen/releases/download/%s/checksums.txt", githubWebBaseURL, latestTag)

	client := &http.Client{Timeout: 60 * time.Second, Transport: releaseHTTPTransport, CheckRedirect: httpsOnlyRedirect}

	// 6. Fetch expected checksum
	expectedChecksum, err := fetchExpectedChecksum(ctx, client, checksumURL, fileName)
	if err != nil {
		return nil, err
	}

	// 7. Stream release archive to temp file while computing SHA-256 checksum
	if onProgress != nil {
		onProgress(fmt.Sprintf("Downloading Axen %s (%s/%s)...", latestTag, osName, archName))
	}
	archiveFile, actualChecksum, err := downloadFileToTemp(ctx, client, downloadURL, maxArchiveSize)
	if err != nil {
		return nil, fmt.Errorf("failed to download release %s: %w", fileName, err)
	}
	defer func() {
		name := archiveFile.Name()
		_ = archiveFile.Close()
		_ = os.Remove(name)
	}()

	// 8. Verify checksum
	if onProgress != nil {
		onProgress("Verifying SHA-256 checksum...")
	}
	if actualChecksum != strings.ToLower(strings.TrimSpace(expectedChecksum)) {
		return nil, fmt.Errorf("checksum verification failed for %s: checksum mismatch (expected %s, got %s)", fileName, expectedChecksum, actualChecksum)
	}

	// 9. Stream-extract binary directly into a temp file next to exePath
	dir := filepath.Dir(exePath)
	tmpFile, err := os.CreateTemp(dir, ".axen-upgrade-*")
	if err != nil {
		if os.IsPermission(err) {
			return nil, fmt.Errorf("permission denied writing to %s (try running with elevated permissions)", dir)
		}
		return nil, fmt.Errorf("failed to create temporary update file: %w", err)
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := func() {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
	}

	stat, err := archiveFile.Stat()
	if err != nil {
		cleanupTmp()
		return nil, fmt.Errorf("failed to stat downloaded archive: %w", err)
	}
	if err := extractBinaryToWriter(archiveFile, stat.Size(), osName, binaryName, tmpFile); err != nil {
		cleanupTmp()
		return nil, fmt.Errorf("failed to extract binary from release: %w", err)
	}

	if err := tmpFile.Chmod(0755); err != nil {
		cleanupTmp()
		return nil, fmt.Errorf("failed to set executable permissions: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return nil, fmt.Errorf("failed to finalize temporary update file: %w", err)
	}

	// 10. Atomically replace current executable
	if err := replaceExecutableFile(exePath, tmpPath); err != nil {
		_ = os.Remove(tmpPath)
		return nil, err
	}

	return &SelfUpdateResult{
		AlreadyUpToDate: false,
		CurrentVersion:  currentVersion,
		NewVersion:      latestTag,
		ExecutablePath:  exePath,
	}, nil
}

// fetchExpectedChecksum downloads checksums.txt and finds the SHA-256 for the target file.
func fetchExpectedChecksum(ctx context.Context, client *http.Client, checksumURL, targetFileName string) (string, error) {
	data, err := downloadFileBytesLimited(ctx, client, checksumURL, maxChecksumFileSize)
	if err != nil {
		return "", fmt.Errorf("failed to download checksums: %w", err)
	}

	for _, line := range strings.Split(string(data), "\n") {
		parts := strings.Fields(line)
		if len(parts) >= 2 && parts[1] == targetFileName {
			return strings.ToLower(strings.TrimSpace(parts[0])), nil
		}
	}
	return "", fmt.Errorf("release archive %s not found in checksums.txt", targetFileName)
}

// downloadFileBytesLimited performs an HTTP GET with context and reads at most maxBytes.
func downloadFileBytesLimited(ctx context.Context, client *http.Client, url string, maxBytes int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "axen-cli/"+Version)

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected HTTP status %d", resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("response exceeds maximum allowed size (%d bytes)", maxBytes)
	}
	return data, nil
}

// downloadFileToTemp streams an HTTP GET response to a temp file and returns its SHA-256 hex digest.
func downloadFileToTemp(ctx context.Context, client *http.Client, url string, maxBytes int64) (*os.File, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "axen-cli/"+Version)

	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("unexpected HTTP status %d", resp.StatusCode)
	}

	tmp, err := os.CreateTemp("", "axen-download-*")
	if err != nil {
		return nil, "", err
	}
	hasher := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, hasher), io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		name := tmp.Name()
		_ = tmp.Close()
		_ = os.Remove(name)
		return nil, "", err
	}
	if n > maxBytes {
		name := tmp.Name()
		_ = tmp.Close()
		_ = os.Remove(name)
		return nil, "", fmt.Errorf("download exceeds maximum allowed size (%d bytes)", maxBytes)
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		name := tmp.Name()
		_ = tmp.Close()
		_ = os.Remove(name)
		return nil, "", err
	}
	return tmp, hex.EncodeToString(hasher.Sum(nil)), nil
}

func extractBinaryToWriter(r io.ReaderAt, size int64, osName, binaryName string, dst io.Writer) error {
	if osName == "windows" {
		return extractFromZipToWriter(r, size, binaryName, dst)
	}
	return extractFromTarGzToWriter(io.NewSectionReader(r, 0, size), binaryName, dst)
}

func copyLimited(dst io.Writer, src io.Reader, maxBytes int64) error {
	n, err := io.Copy(dst, io.LimitReader(src, maxBytes+1))
	if err != nil {
		return err
	}
	if n > maxBytes {
		return fmt.Errorf("extracted binary exceeds maximum allowed size (%d bytes)", maxBytes)
	}
	return nil
}

func extractFromZipToWriter(r io.ReaderAt, size int64, binaryName string, dst io.Writer) error {
	zipReader, err := zip.NewReader(r, size)
	if err != nil {
		return fmt.Errorf("failed to parse zip archive: %w", err)
	}
	for _, f := range zipReader.File {
		if !f.Mode().IsRegular() {
			continue
		}
		if filepath.Base(f.Name) == binaryName {
			rc, err := f.Open()
			if err != nil {
				return err
			}
			err = copyLimited(dst, rc, maxBinarySize)
			_ = rc.Close()
			return err
		}
	}
	return fmt.Errorf("binary %s not found in zip archive", binaryName)
}

func extractFromTarGzToWriter(r io.Reader, binaryName string, dst io.Writer) error {
	gzReader, err := gzip.NewReader(r)
	if err != nil {
		return fmt.Errorf("failed to decompress gzip stream: %w", err)
	}
	defer func() { _ = gzReader.Close() }()

	tarReader := tar.NewReader(gzReader)
	for {
		header, err := tarReader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("failed reading tar archive: %w", err)
		}
		if header.Typeflag != tar.TypeReg {
			continue
		}
		if filepath.Base(header.Name) == binaryName {
			return copyLimited(dst, tarReader, maxBinarySize)
		}
	}
	return fmt.Errorf("binary %s not found in tar archive", binaryName)
}

// replaceExecutableFile replaces exePath with the already-staged temp file tmpPath.
func replaceExecutableFile(exePath, tmpPath string) error {
	if runtime.GOOS == "windows" {
		oldPath := exePath + ".old"
		_ = os.Remove(oldPath)
		if err := os.Rename(exePath, oldPath); err != nil {
			return fmt.Errorf("failed to rename running executable: %w", err)
		}
		if err := os.Rename(tmpPath, exePath); err != nil {
			_ = os.Rename(oldPath, exePath) // rollback
			return fmt.Errorf("failed to install new executable: %w", err)
		}
		_ = os.Remove(oldPath)
		return nil
	}

	// On Unix (Linux & macOS), atomic rename replaces the directory entry
	if err := os.Rename(tmpPath, exePath); err != nil {
		if os.IsPermission(err) {
			return fmt.Errorf("permission denied writing to %s (try running with elevated permissions)", exePath)
		}
		return fmt.Errorf("failed to replace binary at %s: %w", exePath, err)
	}

	return nil
}
