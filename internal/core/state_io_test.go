package core

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadStateOrDefault(t *testing.T) {
	dir := t.TempDir()
	fallback := func() map[string]string { return map[string]string{"default": "yes"} }

	// 1. Missing file returns fallback with no error
	val, err := loadStateOrDefault(filepath.Join(dir, "missing.json"), fallback, "")
	if err != nil {
		t.Fatalf("expected nil error for missing file, got %v", err)
	}
	if val["default"] != "yes" {
		t.Fatalf("expected fallback value, got %v", val)
	}

	// 2. Malformed JSON returns fallback with no error
	badJSON := filepath.Join(dir, "bad.json")
	_ = os.WriteFile(badJSON, []byte("{bad"), 0644)
	val, err = loadStateOrDefault(badJSON, fallback, "")
	if err != nil {
		t.Fatalf("expected nil error for malformed JSON, got %v", err)
	}
	if val["default"] != "yes" {
		t.Fatalf("expected fallback value on malformed JSON, got %v", val)
	}

	// 3. Directory (non-parse IO error) returns error instead of fallback
	subDir := filepath.Join(dir, "isdir.json")
	_ = os.MkdirAll(subDir, 0755)
	if _, err := loadStateOrDefault(subDir, fallback, ""); err == nil {
		t.Fatal("expected IO error when reading directory as JSON file")
	}
}
