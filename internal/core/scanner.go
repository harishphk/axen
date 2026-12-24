package core

import (
	"errors"
	"github.com/harishphk/axen/internal/models"
	"github.com/harishphk/axen/internal/utils"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

type ScannedSkill struct {
	Frontmatter  models.Frontmatter
	DirPath      string
	RelativePath string
	Body         string
}

// extractFrontmatter splits line-anchored YAML frontmatter (opening --- on line 1,
// closing --- on its own line) so "---" inside descriptions/values does not break parsing.
func extractFrontmatter(content string) (frontmatterStr string, body string, ok bool) {
	content = strings.TrimPrefix(content, "\xef\xbb\xbf") // strip UTF-8 BOM if present
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	if !strings.HasPrefix(normalized, "---\n") {
		return "", "", false
	}
	rest := normalized[4:]
	lines := strings.Split(rest, "\n")
	for i, line := range lines {
		if strings.TrimRight(line, " \t") == "---" {
			return strings.Join(lines[:i], "\n"), strings.TrimSpace(strings.Join(lines[i+1:], "\n")), true
		}
	}
	return "", "", false
}

const maxSkillMdSize = 4 << 20 // 4 MiB

func ParseSkillMd(skillDir string) (models.Frontmatter, string, error) {
	var filePath string
	var fileContent string

	if entries, err := os.ReadDir(skillDir); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() && strings.EqualFold(entry.Name(), "SKILL.md") {
				candidate := filepath.Join(skillDir, entry.Name())
				data, err := utils.ReadFileLimitedRegular(candidate, maxSkillMdSize)
				if err == nil {
					filePath = candidate
					fileContent = string(data)
					break
				}
			}
		}
	}

	if filePath == "" || fileContent == "" {
		return models.Frontmatter{}, "", utils.NewFrontmatterError("No SKILL.md file found", skillDir)
	}

	frontmatterStr, body, ok := extractFrontmatter(fileContent)
	if !ok {
		return models.Frontmatter{}, "", utils.NewFrontmatterError("SKILL.md has no YAML frontmatter", filePath)
	}

	var frontmatter models.Frontmatter
	err := yaml.Unmarshal([]byte(frontmatterStr), &frontmatter)
	if err != nil {
		return models.Frontmatter{}, "", utils.NewFrontmatterError("Invalid frontmatter: "+err.Error(), filePath)
	}

	// Basic validation
	if frontmatter.Name == "" {
		return models.Frontmatter{}, "", utils.NewFrontmatterError("Invalid frontmatter: missing name", filePath)
	}

	if err := models.ValidateFrontmatter(&frontmatter); err != nil {
		return models.Frontmatter{}, "", utils.NewFrontmatterError(err.Error(), filePath)
	}

	return frontmatter, body, nil
}

func ScanSkills(rootDir string) ([]ScannedSkill, error) {
	skillDirs, err := utils.FindSkillDirs(rootDir)
	if err != nil {
		return nil, err
	}

	var scanned []ScannedSkill
	var errorsCount int

	for _, dir := range skillDirs {
		frontmatter, body, err := ParseSkillMd(dir)
		if err != nil {
			var axErr *utils.AxenError
			if errors.As(err, &axErr) {
				utils.Warn("Skipping invalid skill: %s", err.Error())
				errorsCount++
				continue
			}
			return nil, err
		}

		rel, _ := filepath.Rel(rootDir, dir)
		rel = filepath.ToSlash(rel)
		if rel == "." {
			rel = ""
		}

		scanned = append(scanned, ScannedSkill{
			Frontmatter:  frontmatter,
			DirPath:      dir,
			RelativePath: rel,
			Body:         body,
		})
	}

	if errorsCount > 0 {
		utils.Warn("%d skill(s) skipped due to invalid frontmatter", errorsCount)
	}

	return scanned, nil
}
