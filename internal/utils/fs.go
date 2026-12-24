package utils

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func EnsureDir(dirPath string) error {
	err := os.MkdirAll(dirPath, 0755)
	if err != nil {
		return WrapFileSystemError("Failed to create directory", dirPath, err)
	}
	return nil
}

func CopyDir(src, dest string) error {
	return CopyDirWithContext(context.Background(), src, dest)
}

func CopyDirWithContext(ctx context.Context, src, dest string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := EnsureDir(filepath.Dir(dest)); err != nil {
		return err
	}
	cleanSrc := filepath.Clean(src)
	realSrc, err := filepath.EvalSymlinks(cleanSrc)
	if err != nil {
		realSrc = cleanSrc
	}
	return filepath.Walk(cleanSrc, func(path string, info fs.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		relPath, err := filepath.Rel(cleanSrc, path)
		if err != nil {
			return err
		}
		destPath := filepath.Join(dest, relPath)

		if info.IsDir() {
			return EnsureDir(destPath)
		}

		if info.Mode()&fs.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			// Security: resolve symlinks strictly (including chained symlinks)
			// and ensure the final target remains strictly inside the source directory.
			resolvedTarget := target
			if !filepath.IsAbs(target) {
				resolvedTarget = filepath.Join(filepath.Dir(path), target)
			}
			resolvedTarget = filepath.Clean(resolvedTarget)
			if !strings.HasPrefix(resolvedTarget, cleanSrc+string(filepath.Separator)) {
				return fmt.Errorf("symlink %q escapes skill directory (target: %q): skipping for safety", path, target)
			}
			if evalTarget, evalErr := filepath.EvalSymlinks(path); evalErr == nil {
				if !strings.HasPrefix(evalTarget, realSrc+string(filepath.Separator)) && evalTarget != realSrc {
					return fmt.Errorf("symlink %q escapes skill directory via symlink chain (target: %q): skipping for safety", path, target)
				}
			} else {
				// Dangling symlink: resolve its parent directory to detect chained directory escapes
				parentDir := filepath.Dir(resolvedTarget)
				if evalParent, parentErr := filepath.EvalSymlinks(parentDir); parentErr == nil {
					if !strings.HasPrefix(evalParent, realSrc+string(filepath.Separator)) && evalParent != realSrc {
						return fmt.Errorf("symlink %q escapes skill directory via parent symlink (target: %q): skipping for safety", path, target)
					}
				}
			}
			return os.Symlink(target, destPath)
		}

		return copyFile(path, destPath, info.Mode())
	})
}

func copyFile(src, dest string, mode fs.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()

	out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func RemoveDir(dirPath string) error {
	if PathExists(dirPath) {
		if err := os.RemoveAll(dirPath); err != nil {
			return WrapFileSystemError("Failed to remove", dirPath, err)
		}
	}
	return nil
}

func PathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// ReadFileLimitedRegular rejects symlinks/special files via Lstat and reads at most maxBytes.
func ReadFileLimitedRegular(filePath string, maxBytes int64) ([]byte, error) {
	info, err := os.Lstat(filePath)
	if err != nil {
		return nil, WrapFileSystemError("Failed to stat file", filePath, err)
	}
	if !info.Mode().IsRegular() {
		return nil, WrapFileSystemError("Refusing to read non-regular file (symlink or special file)", filePath, os.ErrInvalid)
	}
	f, err := os.Open(filePath)
	if err != nil {
		return nil, WrapFileSystemError("Failed to open file", filePath, err)
	}
	defer func() { _ = f.Close() }()

	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, WrapFileSystemError("Failed to read file", filePath, err)
	}
	if int64(len(data)) > maxBytes {
		return nil, NewFileSystemError(fmt.Sprintf("File exceeds maximum allowed size (%d bytes)", maxBytes), filePath)
	}
	return data, nil
}

func ReadJson[T any](filePath string) (T, error) {
	var result T
	data, err := os.ReadFile(filePath)
	if err != nil {
		return result, WrapFileSystemError("Failed to read JSON", filePath, err)
	}
	err = json.Unmarshal(data, &result)
	if err != nil {
		return result, WrapFileSystemError("Failed to parse JSON", filePath, err)
	}
	return result, nil
}

func WriteJson(filePath string, data any) error {
	if err := EnsureDir(filepath.Dir(filePath)); err != nil {
		return err
	}
	bytes, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}
	bytes = append(bytes, '\n')

	tmpFile, err := os.CreateTemp(filepath.Dir(filePath), filepath.Base(filePath)+".*.tmp")
	if err != nil {
		return NewFileSystemError("Failed to create JSON temp file", filePath)
	}
	tmpPath := tmpFile.Name()

	if _, err := tmpFile.Write(bytes); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		return NewFileSystemError("Failed to write JSON temp file", tmpPath)
	}

	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return NewFileSystemError("Failed to close JSON temp file", tmpPath)
	}

	if err := os.Rename(tmpPath, filePath); err != nil {
		_ = os.Remove(tmpPath)
		return NewFileSystemError("Failed to atomically rename JSON file", filePath)
	}
	return nil
}

func FindSkillDirs(rootDir string) ([]string, error) {
	var skillDirs []string

	var walk func(dir string, depth int) error
	walk = func(dir string, depth int) error {
		if depth > 4 {
			return nil
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}

		hasSkillMd := false
		for _, e := range entries {
			if !e.IsDir() && strings.ToUpper(e.Name()) == "SKILL.MD" {
				hasSkillMd = true
				break
			}
		}

		if hasSkillMd {
			skillDirs = append(skillDirs, dir)
			return nil
		}

		for _, e := range entries {
			if e.IsDir() && !strings.HasPrefix(e.Name(), ".") && e.Name() != "node_modules" {
				if err := walk(filepath.Join(dir, e.Name()), depth+1); err != nil {
					return err
				}
			}
		}
		return nil
	}

	err := walk(rootDir, 0)
	return skillDirs, err
}

// GetDirectoryFingerprint computes a deterministic SHA-256 hash over relative
// file paths, sizes, and modification timestamps so additions, deletions, renames,
// and edits in local skill sources are all detected reliably.
func GetDirectoryFingerprint(rootDir string) (string, error) {
	var entries []string
	err := filepath.Walk(rootDir, func(path string, info fs.FileInfo, err error) error {
		if err != nil {
			return nil // ignore unreadable entries
		}
		if info.IsDir() && (strings.HasPrefix(info.Name(), ".") || info.Name() == "node_modules") && path != rootDir {
			return filepath.SkipDir
		}
		if !info.IsDir() {
			rel, relErr := filepath.Rel(rootDir, path)
			if relErr != nil {
				return nil
			}
			entries = append(entries, fmt.Sprintf("%s\x00%d\x00%d", filepath.ToSlash(rel), info.Size(), info.ModTime().UnixNano()))
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(entries)
	h := sha256.New()
	for _, e := range entries {
		_, _ = io.WriteString(h, e+"\n")
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func GetDirectoryMtime(rootDir string) (int64, error) {
	var maxMtime int64 = 0

	err := filepath.Walk(rootDir, func(path string, info fs.FileInfo, err error) error {
		if err != nil {
			return nil // ignore errors
		}
		if info.IsDir() && (strings.HasPrefix(info.Name(), ".") || info.Name() == "node_modules") && path != rootDir {
			return filepath.SkipDir
		}
		if !info.IsDir() {
			if m := info.ModTime().UnixMilli(); m > maxMtime {
				maxMtime = m
			}
		}
		return nil
	})

	return maxMtime, err
}
