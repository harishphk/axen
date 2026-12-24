package models

import (
	"fmt"
	"regexp"
	"strings"
)

// skillNameRegex matches lowercase alphanumeric names with hyphens and underscores.
var skillNameRegex = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-_]*[a-z0-9])?$`)

// namespaceNameRegex matches safe single-segment namespace names (no separators or leading hyphens/dots).
var namespaceNameRegex = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)

// ValidateSkillName validates a skill identifier for manifests, frontmatter, and scaffolding.
func ValidateSkillName(name string) error {
	if name == "" {
		return fmt.Errorf("name is required")
	}
	if len(name) > 64 {
		return fmt.Errorf("name must be at most 64 characters, got %d", len(name))
	}
	if !skillNameRegex.MatchString(name) {
		return fmt.Errorf("name %q must be lowercase kebab-case (a-z, 0-9, hyphens, underscores)", name)
	}
	if strings.Contains(name, "--") {
		return fmt.Errorf("name %q must not contain consecutive hyphens", name)
	}
	return nil
}

// ValidateNamespaceName validates that a source namespace is a safe single path segment.
func ValidateNamespaceName(name string) error {
	if name == "" {
		return fmt.Errorf("namespace name is required")
	}
	if name == "." || name == ".." || strings.Contains(name, "..") || strings.ContainsAny(name, `/\`) {
		return fmt.Errorf("invalid namespace name %q: must not contain path separators or traversal segments", name)
	}
	if !namespaceNameRegex.MatchString(name) {
		return fmt.Errorf("invalid namespace name %q: must start with an alphanumeric character and contain only letters, digits, '.', '_', or '-'", name)
	}
	return nil
}

// ValidateFrontmatter validates a Frontmatter struct against the agentskills.io spec.
func ValidateFrontmatter(f *Frontmatter) error {
	if err := ValidateSkillName(f.Name); err != nil {
		return fmt.Errorf("frontmatter: %w", err)
	}
	if f.Description == "" {
		return fmt.Errorf("frontmatter: description is required")
	}
	return nil
}

// ValidateManifest validates a Manifest struct.
func ValidateManifest(m *Manifest) error {
	if m.AxenVersion == "" {
		return fmt.Errorf("manifest: axen_version is required")
	}
	if m.AxenVersion != "1" {
		return fmt.Errorf("manifest: unsupported axen_version %q (expected \"1\")", m.AxenVersion)
	}
	if m.Name == "" {
		return fmt.Errorf("manifest: name is required")
	}

	for skillName := range m.Skills {
		if err := ValidateSkillName(skillName); err != nil {
			return fmt.Errorf("manifest: skill %w", err)
		}
	}

	hasDefaultBundle := false
	for bundleName, bundle := range m.Bundles {
		if bundle.IsDefault {
			if hasDefaultBundle {
				return fmt.Errorf("manifest: multiple default bundles defined")
			}
			hasDefaultBundle = true
		}
		for _, skillName := range bundle.Skills {
			if _, exists := m.Skills[skillName]; !exists {
				return fmt.Errorf("manifest: bundle %q references missing skill %q", bundleName, skillName)
			}
		}
	}

	return nil
}

// ValidateLockfile validates a Lockfile struct.
func ValidateLockfile(l *Lockfile) error {
	if l.AxenVersion == "" {
		return fmt.Errorf("lockfile: axen_version is required")
	}
	if l.AxenVersion != "1" {
		return fmt.Errorf("lockfile: unsupported axen_version %q (expected \"1\")", l.AxenVersion)
	}
	validTypes := map[string]bool{"git": true, "local": true}
	for name, entry := range l.Namespaces {
		if err := ValidateNamespaceName(name); err != nil {
			return fmt.Errorf("lockfile: %w", err)
		}
		if !validTypes[entry.Type] {
			return fmt.Errorf("lockfile: namespace %q has invalid type %q (expected git or local)", name, entry.Type)
		}
		if entry.Source == "" {
			return fmt.Errorf("lockfile: namespace %q has empty source", name)
		}
	}
	return nil
}
