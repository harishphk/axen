package core

import (
	"path/filepath"

	"github.com/harishphk/axen/internal/models"
	"github.com/harishphk/axen/internal/resolvers"
	"github.com/harishphk/axen/internal/utils"
)

func GetSourcesIndexPath() string {
	return filepath.Join(resolvers.GetAxenDir(), "sources.json")
}

func ReadSourcesIndex() (*models.SourcesCache, error) {
	cache, err := loadStateOrDefault(
		GetSourcesIndexPath(),
		func() models.SourcesCache { return *models.NewSourcesCache() },
		"Cache file is corrupted, starting fresh",
	)
	if err != nil {
		return nil, err
	}

	if cache.Namespaces == nil {
		cache.Namespaces = make(map[string]models.CacheNamespace)
	}

	for name, entry := range cache.Namespaces {
		if entry.Available == nil {
			entry.Available = make(map[string]models.AvailableSkill)
		}
		cache.Namespaces[name] = entry
	}

	return &cache, nil
}

func WriteSourcesIndex(cache *models.SourcesCache) error {
	if err := utils.EnsureDir(resolvers.GetAxenDir()); err != nil {
		return err
	}
	return utils.WriteJson(GetSourcesIndexPath(), cache)
}
