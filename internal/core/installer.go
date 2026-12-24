package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/harishphk/axen/internal/models"
	"github.com/harishphk/axen/internal/resolvers"
	"github.com/harishphk/axen/internal/utils"
)

type Destination struct {
	Target string
	Path   string
}

type InstallStatus string

const (
	InstallStatusInstalled         InstallStatus = "installed"
	InstallStatusSkipped           InstallStatus = "skipped"
	InstallStatusConflict          InstallStatus = "conflict"
	InstallStatusUntrackedConflict InstallStatus = "untracked_conflict"
)

type InstallResult struct {
	SkillName           string
	Destinations        []Destination
	SkippedDestinations []Destination
	Status              InstallStatus
}

type ConflictCandidate struct {
	Namespace   string
	IsInstalled bool
	IsExcluded  bool
}

type UntrackedConflict struct {
	SkillName string
	Target    string
	Path      string
}

type InstallOptions struct {
	Force                     bool
	DryRun                    bool
	Targets                   []string
	SkillFilter               []string // Filter skills to install
	ConflictStrategy          string   // "prompt", "keep", "overwrite"
	ConflictResolver          func(skillName string, candidates []ConflictCandidate) (string, error)
	UntrackedConflictResolver func(conflicts []UntrackedConflict) (map[string]bool, error)
}

func ExcludeSkillFromNamespace(lockfile *models.Lockfile, ns string, skillName string) {
	entry, ok := lockfile.Namespaces[ns]
	if !ok {
		return
	}
	delete(entry.Skills.Installed, skillName)
	isExcluded := false
	for _, ex := range entry.Excluded {
		if ex == skillName {
			isExcluded = true
			break
		}
	}
	if !isExcluded {
		entry.Excluded = append(entry.Excluded, skillName)
	}
	lockfile.Namespaces[ns] = entry
}

func buildLockfileIndexes(lockfile *models.Lockfile) (tracked map[string]bool, owner map[string]string) {
	tracked = make(map[string]bool)
	owner = make(map[string]string)
	if lockfile == nil {
		return tracked, owner
	}
	for nsName, nsEntry := range lockfile.Namespaces {
		for skillName, ls := range nsEntry.Skills.Installed {
			if _, exists := owner[skillName]; !exists {
				owner[skillName] = nsName
			}
			ts := ls.Targets
			if len(ts) == 0 {
				ts = nsEntry.Targets
			}
			for _, t := range ts {
				tracked[skillName+":"+t] = true
			}
		}
	}
	return tracked, owner
}

func resolveSkillSourceDir(sourceDir, entryPath string) (string, error) {
	cleanSrc := filepath.Clean(sourceDir)
	cleanPath := filepath.Clean(entryPath)
	if strings.HasPrefix(cleanPath, "..") || filepath.IsAbs(cleanPath) {
		return "", fmt.Errorf("invalid path %q", entryPath)
	}
	skillSourceDir := filepath.Join(cleanSrc, cleanPath)
	if !utils.PathExists(skillSourceDir) {
		return "", fmt.Errorf("skill path %s: %w", entryPath, os.ErrNotExist)
	}
	realSrc, err := filepath.EvalSymlinks(cleanSrc)
	if err != nil {
		return "", fmt.Errorf("failed to resolve source dir: %w", err)
	}
	realSkillDir, err := filepath.EvalSymlinks(skillSourceDir)
	if err != nil {
		return "", fmt.Errorf("failed to resolve skill path %q: %w", entryPath, err)
	}
	if realSkillDir != realSrc && !strings.HasPrefix(realSkillDir, realSrc+string(filepath.Separator)) {
		return "", fmt.Errorf("invalid path %q escapes source directory via symlink", entryPath)
	}
	return realSkillDir, nil
}

// ResolveSkillDestination validates and resolves a skill destination path inside baseTargetDir,
// blocking path traversal, root-target overwrites, and symlink escapes through existing parents.
func ResolveSkillDestination(baseTargetDir, skillName, pathOverride string) (string, error) {
	base := filepath.Clean(baseTargetDir)
	var destPath string
	if pathOverride == "" {
		destPath = filepath.Join(base, skillName)
	} else {
		cleanOverride := filepath.Clean(pathOverride)
		if cleanOverride == "." || cleanOverride == ".." || strings.HasPrefix(cleanOverride, ".."+string(filepath.Separator)) || filepath.IsAbs(cleanOverride) {
			return "", fmt.Errorf("invalid path_override %q", pathOverride)
		}
		destPath = filepath.Join(base, cleanOverride)
	}
	destPath = filepath.Clean(destPath)
	if !strings.HasPrefix(destPath, base+string(filepath.Separator)) || destPath == base {
		return "", fmt.Errorf("destination %q escapes target directory %q", destPath, base)
	}

	// Ensure existing base/ancestor symlinks do not redirect writes/deletes outside baseTargetDir
	if realBase, err := filepath.EvalSymlinks(base); err == nil {
		check := destPath
		for {
			if realCheck, evalErr := filepath.EvalSymlinks(check); evalErr == nil {
				if realCheck != realBase && !strings.HasPrefix(realCheck, realBase+string(filepath.Separator)) {
					return "", fmt.Errorf("invalid path_override %q escapes target directory via symlink", pathOverride)
				}
				break
			}
			parent := filepath.Dir(check)
			if parent == check {
				break
			}
			check = parent
		}
	}

	return destPath, nil
}

func workerPoolSize(total int) int {
	n := runtime.GOMAXPROCS(0)
	if n > 8 {
		n = 8
	}
	if n < 1 {
		n = 1
	}
	if total < n {
		return total
	}
	return n
}

func canonicalDestPath(destPath string) string {
	clean := filepath.Clean(destPath)
	var suffix []string
	cur := clean
	for {
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			parts := append([]string{resolved}, suffix...)
			return filepath.Join(parts...)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return clean
		}
		suffix = append([]string{filepath.Base(cur)}, suffix...)
		cur = parent
	}
}

func InstallSkills(
	sourceDir string,
	manifest *models.Manifest,
	lockfile *models.Lockfile,
	namespaceName string,
	options InstallOptions,
) ([]InstallResult, error) {
	return InstallSkillsContext(context.Background(), sourceDir, manifest, lockfile, namespaceName, options)
}

func InstallSkillsContext(
	ctx context.Context,
	sourceDir string,
	manifest *models.Manifest,
	lockfile *models.Lockfile,
	namespaceName string,
	options InstallOptions,
) ([]InstallResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	var results []InstallResult
	stagingDir := resolvers.GetStagingDir()

	allTargets := resolvers.GetKnownTargets()
	activeTargets := options.Targets
	if len(activeTargets) == 0 {
		// Only install to targets where the agent tool is actually present on disk
		activeTargets = resolvers.GetDetectedTargets()
	}

	if len(options.Targets) > 0 {
		for _, t := range options.Targets {
			if !resolvers.IsKnownTarget(t) {
				return nil, utils.NewAxenError(fmt.Sprintf(`Unknown target: "%s". Known targets: %s`, t, strings.Join(allTargets, ", ")), "INVALID_TARGET")
			}
		}
	}

	activeTargetSet := make(map[string]bool, len(activeTargets))
	for _, t := range activeTargets {
		activeTargetSet[t] = true
	}
	trackedSet, skillOwner := buildLockfileIndexes(lockfile)

	defer func() {
		if !options.DryRun && utils.PathExists(stagingDir) {
			_ = utils.RemoveDir(stagingDir)
		}
	}()

	if !options.DryRun {
		// Clear any stale files left behind by a prior crash before staging.
		if utils.PathExists(stagingDir) {
			_ = utils.RemoveDir(stagingDir)
		}
		_ = utils.EnsureDir(stagingDir)
	}

	var skillNames []string
	filterMap := make(map[string]bool, len(options.SkillFilter))
	for _, f := range options.SkillFilter {
		filterMap[f] = true
	}

	for name := range manifest.Skills {
		if len(options.SkillFilter) > 0 && !filterMap[name] {
			continue
		}
		skillNames = append(skillNames, name)
	}
	sort.Strings(skillNames)

	resolveTargetsForSkill := func(skillEntry models.SkillEntry) []string {
		skillTargets := manifest.Targets
		if len(skillEntry.Targets) > 0 {
			skillTargets = skillEntry.Targets
		} else if len(skillTargets) == 0 {
			skillTargets = activeTargets
		}
		seen := make(map[string]bool, len(skillTargets))
		var out []string
		for _, t := range skillTargets {
			if activeTargetSet[t] && !seen[t] {
				seen[t] = true
				out = append(out, t)
			}
		}
		return out
	}

	type resolvedPlan struct {
		skillSourceDir string
		sourceErr      error
		dests          []Destination
		invalidTargets []string
	}
	plans := make(map[string]resolvedPlan, len(skillNames))

	var untrackedConflicts []UntrackedConflict
	for _, skillName := range skillNames {
		skillEntry, ok := manifest.Skills[skillName]
		if !ok {
			continue
		}

		skillSourceDir, err := resolveSkillSourceDir(sourceDir, skillEntry.Path)
		if err != nil {
			plans[skillName] = resolvedPlan{sourceErr: err}
			continue
		}

		var rp resolvedPlan
		rp.skillSourceDir = skillSourceDir
		for _, target := range resolveTargetsForSkill(skillEntry) {
			targetPath := resolvers.ResolveTargetPath(target)
			if targetPath == nil {
				rp.invalidTargets = append(rp.invalidTargets, target)
				continue
			}

			destPath, err := ResolveSkillDestination(*targetPath, skillName, skillEntry.PathOverride)
			if err != nil {
				rp.invalidTargets = append(rp.invalidTargets, target)
				continue
			}

			rp.dests = append(rp.dests, Destination{Target: target, Path: destPath})

			if utils.PathExists(destPath) && !trackedSet[skillName+":"+target] {
				untrackedConflicts = append(untrackedConflicts, UntrackedConflict{
					SkillName: skillName,
					Target:    target,
					Path:      destPath,
				})
			}
		}
		plans[skillName] = rp
	}

	skipTargets := make(map[string]bool)
	if len(untrackedConflicts) > 0 {
		if options.Force {
			// Overwrite all, so skipTargets remains empty
		} else if options.UntrackedConflictResolver != nil {
			decisions, err := options.UntrackedConflictResolver(untrackedConflicts)
			if err != nil {
				return nil, err
			}
			for _, c := range untrackedConflicts {
				key := c.SkillName + ":" + c.Target
				if !decisions[key] {
					skipTargets[key] = true
				}
			}
		} else {
			// Non-interactive: skip all
			for _, c := range untrackedConflicts {
				key := c.SkillName + ":" + c.Target
				skipTargets[key] = true
			}
		}
	}

	var cachedSources *models.SourcesCache
	sourcesLoaded := false
	claimedDestPaths := make(map[string]string) // destPath -> owning skillName in this run
	type stageJob struct {
		skillName string
		srcDir    string
		destDir   string
	}
	var stageJobs []stageJob

	for _, skillName := range skillNames {
		skillEntry := manifest.Skills[skillName]
		rp := plans[skillName]

		if rp.sourceErr != nil {
			if errors.Is(rp.sourceErr, os.ErrNotExist) {
				utils.Warn("Skill %q not found at %s, skipping", skillName, skillEntry.Path)
			} else {
				utils.Warn("Skill %q has an invalid path %q, skipping", skillName, skillEntry.Path)
			}
			results = append(results, InstallResult{SkillName: skillName, Status: InstallStatusSkipped})
			continue
		}
		skillSourceDir := rp.skillSourceDir

		existingOwnerNs := skillOwner[skillName]
		if existingOwnerNs != "" && existingOwnerNs != namespaceName {
			if options.Force || options.ConflictStrategy == "overwrite" {
				ExcludeSkillFromNamespace(lockfile, existingOwnerNs, skillName)
			} else if !options.DryRun && (options.ConflictStrategy == "prompt" || options.ConflictStrategy == "") {
				if !sourcesLoaded {
					cachedSources, _ = ReadSourcesIndex()
					sourcesLoaded = true
				}

				var candidates []ConflictCandidate
				candidates = append(candidates, ConflictCandidate{Namespace: existingOwnerNs, IsInstalled: true, IsExcluded: false})
				candidates = append(candidates, ConflictCandidate{Namespace: namespaceName, IsInstalled: false, IsExcluded: false})

				if cachedSources != nil {
					for cNs, cData := range cachedSources.Namespaces {
						if cNs == existingOwnerNs || cNs == namespaceName {
							continue
						}
						if _, ok := cData.Available[skillName]; ok {
							isExcluded := false
							if lockfileNs, ok := lockfile.Namespaces[cNs]; ok {
								for _, ex := range lockfileNs.Excluded {
									if ex == skillName {
										isExcluded = true
										break
									}
								}
							}
							if !isExcluded {
								candidates = append(candidates, ConflictCandidate{Namespace: cNs, IsInstalled: false, IsExcluded: false})
							}
						}
					}
				}

				if options.ConflictResolver != nil {
					selectedNs, err := options.ConflictResolver(skillName, candidates)
					if err != nil {
						return nil, err
					}

					if selectedNs != namespaceName {
						if selectedNs != existingOwnerNs {
							utils.Info("To activate %q from %q, run: axen install %s --skills %s", skillName, selectedNs, selectedNs, skillName)
						}
						results = append(results, InstallResult{SkillName: skillName, Status: InstallStatusConflict})
						continue
					}
					ExcludeSkillFromNamespace(lockfile, existingOwnerNs, skillName)
				} else {
					utils.Warn(`⚠ Conflict: "%s" already installed from "%s".`, skillName, existingOwnerNs)
					results = append(results, InstallResult{SkillName: skillName, Status: InstallStatusConflict})
					continue
				}
			} else {
				utils.Warn(`⚠ Conflict: "%s" already installed from "%s".`, skillName, existingOwnerNs)
				results = append(results, InstallResult{SkillName: skillName, Status: InstallStatusConflict})
				continue
			}
		}

		var destinations []Destination
		var skippedDestinations []Destination

		for _, badTarget := range rp.invalidTargets {
			if resolvers.ResolveTargetPath(badTarget) == nil {
				utils.Warn("Unknown target %q, skipping", badTarget)
			} else {
				utils.Warn("Skill %q has an invalid path_override %q, skipping target %s", skillName, skillEntry.PathOverride, badTarget)
			}
		}

		for _, dest := range rp.dests {
			target := dest.Target
			destPath := dest.Path

			canonDest := canonicalDestPath(destPath)
			if prevSkill, exists := claimedDestPaths[canonDest]; exists {
				if prevSkill == skillName {
					utils.Debug("Target %s resolves to same directory as another target for %q (%s), skipping duplicate", target, skillName, destPath)
				} else {
					utils.Warn("Skill %q destination %q collides with %q, skipping target %s", skillName, destPath, prevSkill, target)
				}
				continue
			}
			claimedDestPaths[canonDest] = skillName

			key := skillName + ":" + target
			if skipTargets[key] {
				skippedDestinations = append(skippedDestinations, dest)
				continue
			}

			destinations = append(destinations, dest)

			if options.DryRun {
				utils.Info("  INSTALL  %s → %s (%s)", skillName, destPath, target)
			}
		}

		if !options.DryRun && len(destinations) > 0 {
			stageJobs = append(stageJobs, stageJob{
				skillName: skillName,
				srcDir:    skillSourceDir,
				destDir:   filepath.Join(stagingDir, "skills", skillName),
			})
		}

		status := InstallStatusInstalled
		if len(destinations) == 0 {
			if len(skippedDestinations) > 0 {
				status = InstallStatusUntrackedConflict
			} else {
				status = InstallStatusSkipped
			}
		}
		results = append(results, InstallResult{
			SkillName:           skillName,
			Destinations:        destinations,
			SkippedDestinations: skippedDestinations,
			Status:              status,
		})
	}

	if !options.DryRun {
		// Phase A: Stage each unique skill once using a bounded worker pool with early cancel
		if len(stageJobs) > 0 {
			if err := ctx.Err(); err != nil {
				return nil, fmt.Errorf("failed to copy to staging: %w", err)
			}
			stageCtx, cancelStage := context.WithCancel(ctx)
			defer cancelStage()

			workers := workerPoolSize(len(stageJobs))
			jobsCh := make(chan stageJob, len(stageJobs))
			stageErrs := make(chan error, len(stageJobs))
			var stageWg sync.WaitGroup
			for range workers {
				stageWg.Add(1)
				go func() {
					defer stageWg.Done()
					for job := range jobsCh {
						if stageCtx.Err() != nil {
							return
						}
						if err := utils.CopyDirWithContext(stageCtx, job.srcDir, job.destDir); err != nil {
							stageErrs <- err
							cancelStage()
							return
						}
					}
				}()
			}
			for _, job := range stageJobs {
				jobsCh <- job
			}
			close(jobsCh)
			stageWg.Wait()
			close(stageErrs)
			for err := range stageErrs {
				return nil, fmt.Errorf("failed to copy to staging: %w", err)
			}
			if err := ctx.Err(); err != nil {
				return nil, fmt.Errorf("failed to copy to staging: %w", err)
			}
		}

		type rollbackInfo struct {
			Dest       Destination
			BackupPath string
		}
		type copyJob struct {
			src       string
			dst       string
			dest      Destination
			skillName string
		}

		var copyJobs []copyJob
		for _, result := range results {
			if result.Status != InstallStatusInstalled {
				continue
			}
			for _, dest := range result.Destinations {
				copyJobs = append(copyJobs, copyJob{
					src:       filepath.Join(stagingDir, "skills", result.SkillName),
					dst:       dest.Path,
					dest:      dest,
					skillName: result.SkillName,
				})
			}
		}

		var mu sync.Mutex
		var touched []Destination
		var backups []rollbackInfo
		var firstErr error

		if len(copyJobs) > 0 {
			if err := ctx.Err(); err != nil {
				return nil, fmt.Errorf("failed to install skill: %w", err)
			}
			copyCtx, cancelCopy := context.WithCancel(ctx)
			defer cancelCopy()

			workers := workerPoolSize(len(copyJobs))
			jobsCh := make(chan copyJob, len(copyJobs))
			finalErrs := make(chan error, len(copyJobs))
			var finalWg sync.WaitGroup

			for range workers {
				finalWg.Add(1)
				go func() {
					defer finalWg.Done()
					for job := range jobsCh {
						if copyCtx.Err() != nil {
							return
						}
						backupPath := filepath.Join(stagingDir, "backup", job.dest.Target, job.skillName)
						if utils.PathExists(job.dst) {
							if err := utils.CopyDirWithContext(copyCtx, job.dst, backupPath); err != nil {
								finalErrs <- fmt.Errorf("failed to back up %s: %w", job.dst, err)
								cancelCopy()
								return
							}
							mu.Lock()
							backups = append(backups, rollbackInfo{Dest: job.dest, BackupPath: backupPath})
							touched = append(touched, job.dest)
							mu.Unlock()

							if err := utils.RemoveDir(job.dst); err != nil {
								finalErrs <- fmt.Errorf("failed to remove original %s: %w", job.dst, err)
								cancelCopy()
								return
							}
						} else {
							mu.Lock()
							touched = append(touched, job.dest)
							mu.Unlock()
						}

						if err := utils.EnsureDir(filepath.Dir(job.dst)); err != nil {
							finalErrs <- err
							cancelCopy()
							return
						}
						if err := utils.CopyDirWithContext(copyCtx, job.src, job.dst); err != nil {
							finalErrs <- err
							cancelCopy()
							return
						}
					}
				}()
			}

			for _, job := range copyJobs {
				jobsCh <- job
			}
			close(jobsCh)
			finalWg.Wait()
			close(finalErrs)

			for err := range finalErrs {
				firstErr = err
				break
			}
			if firstErr == nil && ctx.Err() != nil {
				firstErr = ctx.Err()
			}
		}

		if firstErr != nil {
			utils.Warn("Installation failed. Rolling back changes...")

			// 1. Clean ONLY destination directories actually touched/backed up in this run
			for _, dest := range touched {
				if utils.PathExists(dest.Path) {
					_ = utils.RemoveDir(dest.Path)
				}
			}

			// 2. Restore backed up folders
			for _, b := range backups {
				if utils.PathExists(b.Dest.Path) {
					_ = utils.RemoveDir(b.Dest.Path)
				}
				if err := utils.CopyDir(b.BackupPath, b.Dest.Path); err != nil {
					utils.Warn("Rollback failed to restore backup at %s: %v", b.Dest.Path, err)
				}
			}

			return nil, fmt.Errorf("failed to install skill: %w", firstErr)
		}
	}

	return results, nil
}

func UninstallSkillFromTargets(skillName string, targets []string, dryRun bool) ([]Destination, error) {
	return UninstallSkillFromTargetsWithOverride(skillName, "", targets, dryRun)
}

func UninstallSkillFromTargetsWithOverride(skillName, pathOverride string, targets []string, dryRun bool) ([]Destination, error) {
	if skillName == "" || skillName == "." || skillName == ".." || strings.Contains(skillName, "/") || strings.Contains(skillName, "\\") {
		return nil, fmt.Errorf("critical safety error: Invalid skill name %q prevents destructive operations", skillName)
	}

	if len(targets) == 0 {
		targets = resolvers.GetDetectedTargets()
	}

	var removed []Destination
	var firstErr error
	for _, target := range targets {
		targetPath := resolvers.ResolveTargetPath(target)
		if targetPath == nil {
			continue
		}
		skillPath, err := ResolveSkillDestination(*targetPath, skillName, pathOverride)
		if err != nil {
			utils.Warn("Skill %q has an invalid path_override %q, skipping uninstall for target %s", skillName, pathOverride, target)
			continue
		}
		if utils.PathExists(skillPath) {
			if dryRun {
				utils.Info("  REMOVE  %s ← %s (%s)", skillName, skillPath, target)
				removed = append(removed, Destination{Target: target, Path: skillPath})
			} else {
				if err := utils.RemoveDir(skillPath); err != nil {
					utils.Warn("Failed to remove %s (%s): %v", skillName, skillPath, err)
					if firstErr == nil {
						firstErr = err
					}
					continue
				}
				removed = append(removed, Destination{Target: target, Path: skillPath})
			}
		}
	}
	return removed, firstErr
}

type PrunedSkill struct {
	SkillName string
	Removed   []Destination
}

func PruneSkills(
	oldSkillsState map[string]models.LockfileSkill,
	newInstallResults []InstallResult,
	oldNamespaceTargets []string,
	dryRun bool,
	filter []string,
) ([]PrunedSkill, error) {
	var prunes []PrunedSkill

	newState := make(map[string][]string)
	for _, res := range newInstallResults {
		switch res.Status {
		case InstallStatusInstalled:
			var tgs []string
			for _, d := range res.Destinations {
				tgs = append(tgs, d.Target)
			}
			for _, d := range res.SkippedDestinations {
				tgs = append(tgs, d.Target)
			}
			newState[res.SkillName] = tgs
		default:
			if old, ok := oldSkillsState[res.SkillName]; ok {
				targets := old.Targets
				if len(targets) == 0 {
					targets = oldNamespaceTargets
				}
				if len(targets) == 0 {
					targets = resolvers.GetDetectedTargets()
				}
				newState[res.SkillName] = targets
			}
		}
	}

	filterMap := make(map[string]bool, len(filter))
	for _, f := range filter {
		filterMap[f] = true
	}

	for skillName, oldInfo := range oldSkillsState {
		if len(filter) > 0 && !filterMap[skillName] {
			continue
		}

		newTargets, exists := newState[skillName]
		oldTargets := oldInfo.Targets
		if len(oldTargets) == 0 {
			oldTargets = oldNamespaceTargets
		}
		if len(oldTargets) == 0 {
			oldTargets = resolvers.GetDetectedTargets()
		}

		if !exists {
			removed, err := UninstallSkillFromTargetsWithOverride(skillName, oldInfo.PathOverride, oldTargets, dryRun)
			if err == nil {
				prunes = append(prunes, PrunedSkill{SkillName: skillName, Removed: removed})
			}
		} else {
			var targetsToRemove []string
			newTargetsMap := make(map[string]bool, len(newTargets))
			for _, nt := range newTargets {
				newTargetsMap[nt] = true
			}
			for _, ot := range oldTargets {
				if !newTargetsMap[ot] {
					targetsToRemove = append(targetsToRemove, ot)
				}
			}

			if len(targetsToRemove) > 0 {
				removed, err := UninstallSkillFromTargetsWithOverride(skillName, oldInfo.PathOverride, targetsToRemove, dryRun)
				if err == nil && len(removed) > 0 {
					prunes = append(prunes, PrunedSkill{SkillName: skillName, Removed: removed})
				}
			}
		}
	}

	return prunes, nil
}
