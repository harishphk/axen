package resolvers

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"sync"

	"github.com/harishphk/axen/internal/models"
	"github.com/harishphk/axen/internal/utils"
)

var (
	cachedTargetPathsMu sync.RWMutex
	cachedTargetPaths   map[string]string
)

func ensureTargetPaths() {
	cachedTargetPathsMu.RLock()
	loaded := cachedTargetPaths != nil
	cachedTargetPathsMu.RUnlock()
	if loaded {
		return
	}

	cachedTargetPathsMu.Lock()
	defer cachedTargetPathsMu.Unlock()
	if cachedTargetPaths != nil {
		return
	}

	targets := models.GetDefaultTargets()

	configPath := GetConfigPath()
	config, err := utils.ReadJson[models.Config](configPath)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			utils.Warn("Failed to parse config.json, using defaults")
		}
	} else {
		for k, v := range config.Targets {
			targets[k] = v
		}
	}

	cachedTargetPaths = targets
}

func GetTargetPaths() map[string]string {
	ensureTargetPaths()
	cachedTargetPathsMu.RLock()
	defer cachedTargetPathsMu.RUnlock()
	return maps.Clone(cachedTargetPaths)
}

func ResolveTargetPath(targetName string) *string {
	ensureTargetPaths()
	cachedTargetPathsMu.RLock()
	path, ok := cachedTargetPaths[targetName]
	cachedTargetPathsMu.RUnlock()
	if !ok {
		return nil
	}
	expanded := ExpandTilde(path)
	return &expanded
}

func GetKnownTargets() []string {
	targets := GetTargetPaths()
	keys := make([]string, 0, len(targets))
	for k := range targets {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// GetDetectedTargets returns only targets whose agent directory exists on disk.
// For targets ending in "skills" (e.g. ~/.cursor/skills/), the parent agent
// directory (~/.cursor) is checked. For root-level targets without a /skills/
// subdirectory (e.g. ~/.dexto/, ~/.warp/), the target directory itself is checked.
func GetDetectedTargets() []string {
	targets := GetTargetPaths()
	var detected []string
	home := filepath.Clean(GetHomeDir())
	for name, path := range targets {
		expanded := filepath.Clean(ExpandTilde(path))
		checkDir := filepath.Dir(expanded)
		if checkDir == home {
			checkDir = expanded
		}
		if utils.PathExists(checkDir) {
			detected = append(detected, name)
		}
	}
	sort.Strings(detected)
	return detected
}

func IsKnownTarget(targetName string) bool {
	ensureTargetPaths()
	cachedTargetPathsMu.RLock()
	_, ok := cachedTargetPaths[targetName]
	cachedTargetPathsMu.RUnlock()
	return ok
}

func ResetTargetPathCache() {
	cachedTargetPathsMu.Lock()
	cachedTargetPaths = nil
	cachedTargetPathsMu.Unlock()
}
