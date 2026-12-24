package core

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/harishphk/axen/internal/models"
	"github.com/harishphk/axen/internal/resolvers"
	"github.com/harishphk/axen/internal/sources"
	"github.com/harishphk/axen/internal/utils"
	"github.com/pterm/pterm"
)

var (
	githubAPIBaseURL     = "https://api.github.com"
	githubWebBaseURL     = "https://github.com"
	releaseHTTPTransport http.RoundTripper
)

// SetReleaseTransportForTest overrides the HTTP transport used for GitHub release
// checks/downloads in unit tests and returns a cleanup function.
func SetReleaseTransportForTest(rt http.RoundTripper) func() {
	orig := releaseHTTPTransport
	releaseHTTPTransport = rt
	return func() {
		releaseHTTPTransport = orig
	}
}

func ReadUpdateCache() (*models.UpdateCache, error) {
	cache, err := loadStateOrDefault(
		resolvers.GetUpdateCachePath(),
		func() models.UpdateCache {
			return models.UpdateCache{Namespaces: make(map[string]models.UpdateCacheEntry)}
		},
		"",
	)
	if err != nil {
		return nil, err
	}

	if cache.Namespaces == nil {
		cache.Namespaces = make(map[string]models.UpdateCacheEntry)
	}
	return &cache, nil
}

func WriteUpdateCache(cache *models.UpdateCache) error {
	return utils.WriteJson(resolvers.GetUpdateCachePath(), cache)
}

func isStderrTTY() bool {
	info, err := os.Stderr.Stat()
	if err != nil {
		return false
	}
	return (info.Mode() & os.ModeCharDevice) != 0
}

func CheckAndNotifyUpdates() {
	cache, err := ReadUpdateCache()
	if err != nil {
		return
	}

	modified := false
	useColor := isStderrTTY() && os.Getenv("NO_COLOR") == "" && !pterm.RawOutput

	cyan := func(s string) string {
		if useColor {
			return pterm.Cyan(s)
		}
		return s
	}
	green := func(s string) string {
		if useColor {
			return pterm.Green(s)
		}
		return s
	}

	successPrinter := pterm.Success.WithWriter(os.Stderr)
	infoPrinter := pterm.Info.WithWriter(os.Stderr)
	if !useColor {
		successPrinter = successPrinter.WithMessageStyle(pterm.NewStyle()).WithPrefix(pterm.Prefix{Text: " SUCCESS ", Style: pterm.NewStyle()})
		infoPrinter = infoPrinter.WithMessageStyle(pterm.NewStyle()).WithPrefix(pterm.Prefix{Text: " INFO ", Style: pterm.NewStyle()})
	}

	if len(cache.AutoUpdatedNamespaces) > 0 {
		for _, nsName := range cache.AutoUpdatedNamespaces {
			successPrinter.Printf("✨ Auto-updated %s in the background.\n", nsName)
		}
		cache.AutoUpdatedNamespaces = nil
		modified = true
	}

	// Notify about skill updates
	for nsName, entry := range cache.Namespaces {
		if entry.UpdateAvailable {
			infoPrinter.Printf("Updates are available for %s. Run 'axen update %s' to apply.\n", cyan(nsName), nsName)
			delete(cache.Namespaces, nsName)
			modified = true
		}
	}

	// Notify about CLI updates
	if cache.CliUpdate.PendingNotification != "" {
		infoPrinter.Printf("A new version of Axen (%s) is available! Run 'axen upgrade' to install it.\n", green(cache.CliUpdate.PendingNotification))
		cache.CliUpdate.LastNotifiedVersion = cache.CliUpdate.PendingNotification
		cache.CliUpdate.PendingNotification = ""
		modified = true
	}

	if modified {
		_ = WriteUpdateCache(cache)
	}
}

func shouldCheckAfter(lastChecked string, interval time.Duration) bool {
	if lastChecked == "" {
		return true
	}
	t, err := time.Parse(time.RFC3339, lastChecked)
	if err != nil {
		return true
	}
	return time.Since(t) > interval
}

func TriggerOpportunisticUpdates(ctx context.Context) {
	if os.Getenv("AXEN_TEST_HOME") != "" {
		return
	}

	lockfile, err := ReadLockfile()
	if err != nil {
		return
	}

	needsDetachedCheck := false

	for _, entry := range lockfile.Namespaces {
		policy := entry.UpdatePolicy
		if policy == "" {
			policy = "daily"
		}

		if (policy == "daily" && shouldCheckAfter(entry.LastCheckedAt, 24*time.Hour)) ||
			(policy == "weekly" && shouldCheckAfter(entry.LastCheckedAt, 7*24*time.Hour)) {
			needsDetachedCheck = true
			break
		}
	}

	if !needsDetachedCheck {
		config, _ := ReadConfig()
		cache, _ := ReadUpdateCache()
		if config != nil && config.CheckForUpdates && cache != nil && shouldCheckAfter(cache.CliUpdate.LastCheckedAt, 24*time.Hour) {
			needsDetachedCheck = true
		}
	}

	if needsDetachedCheck {
		spawnDetachedCheck()
	}
}

func spawnDetachedCheck() {
	exe, err := os.Executable()
	if err != nil {
		exe = os.Args[0]
	}
	// #nosec G702
	cmd := exec.Command(exe, "_internal_check_updates")
	setSysProcAttr(cmd)
	_ = cmd.Start()
}

type fetchedUpdate struct {
	namespace   string
	source      string
	prevRef     string
	checkedAt   string
	fetchResult *sources.FetchResult
	manifest    *models.Manifest
}

// PerformBackgroundUpdateChecks fetches updates without holding the global process lock,
// then briefly acquires the lock via acquireLock only when reconciling and persisting state.
func PerformBackgroundUpdateChecks(ctx context.Context, acquireLock func() (*utils.FileLock, error)) {
	if ctx == nil {
		ctx = context.Background()
	}

	lockfile, err := ReadLockfile()
	if err != nil {
		return
	}
	cache, err := ReadUpdateCache()
	if err != nil {
		return
	}

	// Phase 1: Perform network fetches outside axen.lock so foreground commands are never blocked.
	var fetched []fetchedUpdate
	for nsName, entry := range lockfile.Namespaces {
		if ctx.Err() != nil {
			return
		}
		policy := entry.UpdatePolicy
		if policy == "" {
			policy = "daily"
		}
		if policy == "manual" {
			continue
		}

		interval := 24 * time.Hour
		if policy == "weekly" {
			interval = 7 * 24 * time.Hour
		}
		if !shouldCheckAfter(entry.LastCheckedAt, interval) {
			continue
		}

		fetchResult, manifest, err := FetchAndResolve(ctx, entry.Source, nsName)
		if err != nil {
			continue
		}

		fetched = append(fetched, fetchedUpdate{
			namespace:   nsName,
			source:      entry.Source,
			prevRef:     entry.Ref,
			checkedAt:   time.Now().UTC().Format(time.RFC3339),
			fetchResult: fetchResult,
			manifest:    manifest,
		})
	}

	// Check for CLI updates outside the lock as well.
	var latestCliTag string
	var cliChecked bool
	config, cfgErr := ReadConfig()
	if cfgErr == nil && config != nil && config.CheckForUpdates && Version != "dev" && shouldCheckAfter(cache.CliUpdate.LastCheckedAt, 24*time.Hour) {
		if tag, err := FetchLatestCliReleaseTag(ctx); err == nil {
			latestCliTag = tag
			cliChecked = true
		}
	}

	if len(fetched) == 0 && !cliChecked {
		return
	}

	// Phase 2: Acquire lock briefly to merge and persist updates against fresh state.
	var lock *utils.FileLock
	if acquireLock != nil {
		lock, err = acquireLock()
		if err != nil {
			return
		}
		defer lock.Unlock()
	}

	freshLockfile, err := ReadLockfile()
	if err != nil {
		return
	}
	freshCache, err := ReadUpdateCache()
	if err != nil {
		return
	}

	lockfileDirty := false
	cacheModified := false

	for _, upd := range fetched {
		entry, ok := freshLockfile.Namespaces[upd.namespace]
		if !ok {
			continue
		}
		// Skip entries that were modified concurrently while Phase 1 ran unlocked.
		if entry.Source != upd.source || entry.Ref != upd.prevRef {
			continue
		}
		entry.LastCheckedAt = upd.checkedAt
		freshLockfile.Namespaces[upd.namespace] = entry

		if upd.fetchResult.Ref != entry.Ref {
			if !utils.PathExists(upd.fetchResult.LocalPath) {
				continue
			}
			intent := GetIntent(freshLockfile, upd.namespace)
			result, err := Reconcile(ctx, freshLockfile, upd.namespace, upd.source, upd.fetchResult, upd.manifest, intent, ReconcileOpts{
				Force:            false,
				UpdateMode:       true,
				ConflictStrategy: "keep",
			})
			if err != nil {
				lockfileDirty = true
			} else if len(result.Installed) > 0 {
				freshCache.AutoUpdatedNamespaces = append(freshCache.AutoUpdatedNamespaces, upd.namespace)
				cacheModified = true
			} else {
				lockfileDirty = true
			}
		} else {
			lockfileDirty = true
		}
	}

	if lockfileDirty {
		_ = WriteLockfile(freshLockfile)
	}

	if cliChecked {
		freshCache.CliUpdate.LastCheckedAt = time.Now().UTC().Format(time.RFC3339)
		if IsNewerVersion(latestCliTag, Version) && IsNewerVersion(latestCliTag, freshCache.CliUpdate.LastNotifiedVersion) {
			freshCache.CliUpdate.PendingNotification = latestCliTag
		}
		cacheModified = true
	}

	if cacheModified {
		_ = WriteUpdateCache(freshCache)
	}
}

var validReleaseTagRegex = regexp.MustCompile(`^v?[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?$`)

type githubRelease struct {
	TagName string `json:"tag_name"`
}

func httpsOnlyRedirect(req *http.Request, via []*http.Request) error {
	if req.URL.Scheme != "https" {
		return fmt.Errorf("refusing redirect to non-HTTPS URL: %s", req.URL.Scheme)
	}
	if len(via) >= 10 {
		return fmt.Errorf("stopped after 10 redirects")
	}
	return nil
}

// FetchLatestCliReleaseTag retrieves the latest release tag from GitHub,
// falling back to inspecting the redirect header if API rate-limited.
func FetchLatestCliReleaseTag(ctx context.Context) (string, error) {
	// 1. Try standard GitHub API
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, githubAPIBaseURL+"/repos/harishphk/axen/releases/latest", nil)
	if err == nil {
		req.Header.Set("User-Agent", "axen-cli/"+Version)
		client := &http.Client{Timeout: 5 * time.Second, Transport: releaseHTTPTransport, CheckRedirect: httpsOnlyRedirect}
		resp, err := client.Do(req)
		if err == nil {
			defer func() { _ = resp.Body.Close() }()
			if resp.StatusCode == http.StatusOK {
				var release githubRelease
				limited := io.LimitReader(resp.Body, 1<<20)
				if err := json.NewDecoder(limited).Decode(&release); err == nil && validReleaseTagRegex.MatchString(release.TagName) {
					return release.TagName, nil
				}
			}
		}
	}

	// 2. Fallback: HEAD request to releases/latest to follow Location redirect without API rate-limiting
	headReq, err := http.NewRequestWithContext(ctx, http.MethodHead, githubWebBaseURL+"/harishphk/axen/releases/latest", nil)
	if err != nil {
		return "", err
	}
	headReq.Header.Set("User-Agent", "axen-cli/"+Version)
	noRedirectClient := &http.Client{
		Timeout:   5 * time.Second,
		Transport: releaseHTTPTransport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	headResp, err := noRedirectClient.Do(headReq)
	if err != nil {
		return "", err
	}
	defer func() { _ = headResp.Body.Close() }()

	loc := headResp.Header.Get("Location")
	if loc != "" {
		parts := strings.Split(strings.TrimRight(loc, "/"), "/")
		tag := parts[len(parts)-1]
		if validReleaseTagRegex.MatchString(tag) {
			return tag, nil
		}
	}

	return "", fmt.Errorf("could not determine latest release tag")
}

func splitSemver(v string) (core string, prerelease string) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if idx := strings.IndexByte(v, '+'); idx != -1 {
		v = v[:idx]
	}
	if idx := strings.IndexByte(v, '-'); idx != -1 {
		return v[:idx], v[idx+1:]
	}
	return v, ""
}

func comparePrerelease(p1, p2 string) int {
	if p1 == p2 {
		return 0
	}
	if p1 == "" {
		return 1 // release > prerelease
	}
	if p2 == "" {
		return -1
	}
	parts1 := strings.Split(p1, ".")
	parts2 := strings.Split(p2, ".")
	minLen := len(parts1)
	if len(parts2) < minLen {
		minLen = len(parts2)
	}
	for i := 0; i < minLen; i++ {
		if parts1[i] == parts2[i] {
			continue
		}
		n1, err1 := strconv.Atoi(parts1[i])
		n2, err2 := strconv.Atoi(parts2[i])
		switch {
		case err1 == nil && err2 == nil:
			if n1 > n2 {
				return 1
			}
			return -1
		case err1 == nil:
			return -1 // numeric identifiers have lower precedence than non-numeric
		case err2 == nil:
			return 1
		default:
			if parts1[i] > parts2[i] {
				return 1
			}
			return -1
		}
	}
	if len(parts1) > len(parts2) {
		return 1
	}
	if len(parts1) < len(parts2) {
		return -1
	}
	return 0
}

// IsNewerVersion compares two SemVer 2.0 strings (with or without 'v' prefix)
// and returns true if v1 is strictly newer than v2.
func IsNewerVersion(v1, v2 string) bool {
	core1, pre1 := splitSemver(v1)
	core2, pre2 := splitSemver(v2)
	if core1 == "" {
		return false
	}
	if core2 == "" || core2 == "dev" {
		return true
	}

	p1 := strings.Split(core1, ".")
	p2 := strings.Split(core2, ".")

	maxLen := len(p1)
	if len(p2) > maxLen {
		maxLen = len(p2)
	}

	for i := 0; i < maxLen; i++ {
		var n1, n2 int
		if i < len(p1) {
			n1, _ = strconv.Atoi(p1[i])
		}
		if i < len(p2) {
			n2, _ = strconv.Atoi(p2[i])
		}
		if n1 > n2 {
			return true
		}
		if n1 < n2 {
			return false
		}
	}
	return comparePrerelease(pre1, pre2) > 0
}
