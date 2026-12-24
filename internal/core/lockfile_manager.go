package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/harishphk/axen/internal/models"
	"github.com/harishphk/axen/internal/resolvers"
	"github.com/harishphk/axen/internal/utils"
)

func ReadLockfile() (*models.Lockfile, error) {
	lockfilePath := resolvers.GetLockfilePath()

	data, err := os.ReadFile(lockfilePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return models.NewLockfile(), nil
		}
		return nil, utils.WrapFileSystemError("Failed to read lockfile", lockfilePath, err)
	}

	var lockfile models.Lockfile
	if err := json.Unmarshal(data, &lockfile); err != nil {
		backupPath := fmt.Sprintf("%s.corrupt.%s.bak", lockfilePath, time.Now().UTC().Format("20060102T150405Z"))
		if backupErr := os.WriteFile(backupPath, data, 0600); backupErr != nil {
			return nil, fmt.Errorf("lockfile at %s is corrupted (%w); refusing to overwrite it", lockfilePath, err)
		}
		return nil, fmt.Errorf("lockfile at %s is corrupted (%w); backup saved to %s — refusing to overwrite it", lockfilePath, err, backupPath)
	}

	// Initialize Namespaces if it was null in JSON
	if lockfile.Namespaces == nil {
		lockfile.Namespaces = make(map[string]models.NamespaceEntry)
	}

	if lockfile.AxenVersion != "1" {
		return nil, fmt.Errorf("unsupported lockfile version %q in %s (expected \"1\"); upgrade axen instead of overwriting it", lockfile.AxenVersion, lockfilePath)
	}

	// Validate each namespace individually so one bad entry doesn't wipe all state
	for name, entry := range lockfile.Namespaces {
		if err := models.ValidateNamespaceName(name); err != nil {
			utils.Warn("Skipping invalid lockfile namespace %q: %s", name, err.Error())
			delete(lockfile.Namespaces, name)
			continue
		}
		if entry.Type != "git" && entry.Type != "local" || entry.Source == "" {
			utils.Warn("Skipping invalid lockfile entry %q (type=%q, source=%q)", name, entry.Type, entry.Source)
			delete(lockfile.Namespaces, name)
			continue
		}
		if entry.Skills.Installed == nil {
			entry.Skills.Installed = make(map[string]models.LockfileSkill)
		}

		// Auto-migrate older lockfiles that didn't track Bundles/ExplicitSkills.
		// Skip if SyncAll is true — it already covers all skills.
		if !entry.SyncAll && len(entry.Bundles) == 0 && len(entry.ExplicitSkills) == 0 && len(entry.Skills.Installed) > 0 {
			var migratedSkills []string
			for skillName := range entry.Skills.Installed {
				migratedSkills = append(migratedSkills, skillName)
			}
			entry.ExplicitSkills = migratedSkills
		}

		lockfile.Namespaces[name] = entry
	}

	return &lockfile, nil
}

func WriteLockfile(lockfile *models.Lockfile) error {
	if err := utils.EnsureDir(resolvers.GetAxenDir()); err != nil {
		return err
	}
	return utils.WriteJson(resolvers.GetLockfilePath(), lockfile)
}

func UpsertNamespace(lockfile *models.Lockfile, name string, entry models.NamespaceEntry) *models.Lockfile {
	lockfile.Namespaces[name] = entry
	return lockfile
}

func RemoveNamespace(lockfile *models.Lockfile, name string) *models.Lockfile {
	delete(lockfile.Namespaces, name)
	return lockfile
}

func RemoveSkillFromLockfile(lockfile *models.Lockfile, namespaceName string, skillName string) *models.Lockfile {
	ns, ok := lockfile.Namespaces[namespaceName]
	if !ok {
		return lockfile
	}

	delete(ns.Skills.Installed, skillName)

	lockfile.Namespaces[namespaceName] = ns
	return lockfile
}

func FindSkillNamespace(lockfile *models.Lockfile, skillName string) (string, *models.NamespaceEntry) {
	for name, entry := range lockfile.Namespaces {
		if _, ok := entry.Skills.Installed[skillName]; ok {
			return name, &entry
		}
	}
	return "", nil
}

func GetAllInstalledSkills(lockfile *models.Lockfile) []string {
	var skills []string
	for _, entry := range lockfile.Namespaces {
		for skillName := range entry.Skills.Installed {
			skills = append(skills, skillName)
		}
	}
	return skills
}
