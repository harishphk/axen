package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/harishphk/axen/internal/core"
	"github.com/harishphk/axen/internal/models"
	"github.com/harishphk/axen/internal/resolvers"
)

func TestDoctorCmd(t *testing.T) {
	tmpDir := t.TempDir()
	_ = os.Setenv("AXEN_TEST_HOME", tmpDir)
	defer func() { _ = os.Unsetenv("AXEN_TEST_HOME") }()
	resolvers.ResetTargetPathCache()
	defer resolvers.ResetTargetPathCache()

	t.Run("Doctor empty lockfile", func(t *testing.T) {
		rootCmd := NewRootCmd(NewDependencies())
		rootCmd.SetArgs([]string{"doctor"})
		err := rootCmd.Execute()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
	})

	t.Run("Doctor returns error when missing skill and honors path_override", func(t *testing.T) {
		targetDir := filepath.Join(tmpDir, ".claude", "skills")
		overrideDir := filepath.Join(targetDir, "custom", "overridden")
		_ = os.MkdirAll(overrideDir, 0755)
		_ = os.WriteFile(filepath.Join(overrideDir, "SKILL.md"), []byte("ok"), 0644)

		lf := models.NewLockfile()
		lf.Namespaces["ns"] = models.NamespaceEntry{
			Source:  "https://example.com/repo.git",
			Type:    "git",
			Targets: []string{"claude"},
			Skills: models.NamespaceSkills{
				Installed: map[string]models.LockfileSkill{
					"overridden": {PathOverride: "custom/overridden"},
				},
			},
		}
		if err := core.WriteLockfile(lf); err != nil {
			t.Fatal(err)
		}

		rootCmd := NewRootCmd(NewDependencies())
		rootCmd.SetArgs([]string{"doctor"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("expected overridden skill on disk to pass doctor, got: %v", err)
		}

		// Top-level overridden skill must NOT be flagged as an orphan either
		topOverrideDir := filepath.Join(targetDir, "renamed-skill")
		_ = os.MkdirAll(topOverrideDir, 0755)
		_ = os.WriteFile(filepath.Join(topOverrideDir, "SKILL.md"), []byte("ok"), 0644)
		nsTop := lf.Namespaces["ns"]
		nsTop.Skills.Installed["orig-skill"] = models.LockfileSkill{PathOverride: "renamed-skill"}
		lf.Namespaces["ns"] = nsTop
		if err := core.WriteLockfile(lf); err != nil {
			t.Fatal(err)
		}
		rootCmd = NewRootCmd(NewDependencies())
		rootCmd.SetArgs([]string{"doctor"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("expected top-level overridden skill not to be flagged as orphan, got: %v", err)
		}

		// Now add a missing skill and expect non-nil error (non-zero exit)
		ns := lf.Namespaces["ns"]
		ns.Skills.Installed["missing-skill"] = models.LockfileSkill{}
		lf.Namespaces["ns"] = ns
		if err := core.WriteLockfile(lf); err != nil {
			t.Fatal(err)
		}

		rootCmd = NewRootCmd(NewDependencies())
		rootCmd.SetArgs([]string{"doctor"})
		if err := rootCmd.Execute(); err == nil {
			t.Fatal("expected doctor to return an error when issues are found")
		}
	})
}
