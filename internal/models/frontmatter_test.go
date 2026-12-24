package models

import "testing"

func TestFrontmatterStruct(t *testing.T) {
	fm := Frontmatter{
		Name:          "name",
		Description:   "desc",
		License:       "MIT",
		Compatibility: "axen>=1",
		Metadata:      map[string]any{"k": "v"},
		AllowedTools:  StringOrSlice{"tool1"},
		Targets:       []string{"t1"},
	}
	if fm.Name != "name" {
		t.Errorf("Struct fields not set correctly")
	}
}
