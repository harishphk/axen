package sources

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/harishphk/axen/internal/models"
	"github.com/harishphk/axen/internal/resolvers"
	"github.com/harishphk/axen/internal/utils"
)

const defaultGitTimeout = 60 * time.Second

func withGitTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, hasDeadline := ctx.Deadline(); hasDeadline {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, defaultGitTimeout)
}

func runGit(ctx context.Context, dir string, url string, errPrefix string, args ...string) (string, error) {
	fullArgs := append([]string{"-c", "protocol.ext.allow=never", "-c", "protocol.fd.allow=never"}, args...)
	cmd := exec.CommandContext(ctx, "git", fullArgs...)
	if dir != "" {
		cmd.Dir = dir
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return "", utils.NewSourceError(errPrefix+": "+msg, url)
	}
	return strings.TrimSpace(string(out)), nil
}

// NormalizeGitURL normalizes a git URL for cross-origin / provenance comparisons.
func NormalizeGitURL(u string) string {
	return strings.TrimSuffix(strings.TrimRight(strings.TrimSpace(u), "/"), ".git")
}

func FetchGit(ctx context.Context, url string, namespaceName string) (string, string, error) {
	if err := models.ValidateNamespaceName(namespaceName); err != nil {
		return "", "", utils.NewSourceError(err.Error(), url)
	}

	sourcesDir := filepath.Clean(resolvers.GetSourcesDir())
	if err := utils.EnsureDir(sourcesDir); err != nil {
		return "", "", err
	}

	if isUnsafeGitURL(url) {
		return "", "", utils.NewSourceError("Invalid or unsafe Git URL provided", url)
	}

	localPath := filepath.Clean(filepath.Join(sourcesDir, namespaceName))
	if !strings.HasPrefix(localPath, sourcesDir+string(filepath.Separator)) || localPath == sourcesDir {
		return "", "", utils.NewSourceError("Invalid namespace path escapes sources directory", url)
	}

	// Acquire a per-namespace lock so concurrent foreground/background git operations
	// never corrupt or race on the same cached checkout.
	locksDir := filepath.Join(resolvers.GetAxenDir(), "locks")
	if err := utils.EnsureDir(locksDir); err != nil {
		return "", "", err
	}
	nsLock := utils.NewFileLock(filepath.Join(locksDir, namespaceName+".lock"))
	if err := nsLock.Lock(); err != nil {
		return "", "", utils.NewSourceError("Failed to lock source cache: "+err.Error(), url)
	}
	defer nsLock.Unlock()

	gitCtx, cancel := withGitTimeout(ctx)
	defer cancel()

	needsClone := true
	if utils.PathExists(filepath.Join(localPath, ".git")) {
		originURL, err := runGit(gitCtx, localPath, url, "Git remote lookup failed", "remote", "get-url", "origin")
		if err != nil {
			// Preserve broken-repo behavior (surface fetch error instead of silently re-cloning)
			needsClone = false
		} else if NormalizeGitURL(originURL) == NormalizeGitURL(url) {
			needsClone = false
		} else {
			utils.Debug("Origin mismatch for %s (have %q, want %q); re-cloning...", namespaceName, originURL, url)
		}
	}

	if !needsClone {
		utils.Debug("Fetching latest for %s...", namespaceName)
		if _, err := runGit(gitCtx, localPath, url, "Git fetch failed", "fetch"); err != nil {
			return "", "", err
		}

		utils.Debug("Resetting to remote branch for %s...", namespaceName)
		if _, err := runGit(gitCtx, localPath, url, "Git reset failed", "reset", "--hard", "@{u}"); err != nil {
			return "", "", err
		}
	} else {
		if utils.PathExists(localPath) {
			if err := utils.RemoveDir(localPath); err != nil {
				return "", "", err
			}
		}
		utils.Debug("Cloning %s...", url)
		if _, err := runGit(gitCtx, "", url, "Git clone failed", "clone", "--depth=1", "--", url, localPath); err != nil {
			return "", "", err
		}
	}

	ref, err := runGit(gitCtx, localPath, url, "Git log failed", "log", "-1", "--format=%H")
	if err != nil || ref == "" {
		ref = "unknown"
	}

	return localPath, ref, nil
}
