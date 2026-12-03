package build

import (
	"os"
	"path/filepath"

	"github.com/McTalian/wow-build-tools/internal/changelog"
	"github.com/McTalian/wow-build-tools/internal/pkg"
	"github.com/McTalian/wow-build-tools/internal/tokens"
)

// planMoveFolders validates `move-folders` before anything is written. It
// returns nil when the pkgmeta has no `move-folders`.
func planMoveFolders(projectName, topDir, releaseDir string, pkgMeta *pkg.PkgMeta) (plan *pkg.MovePlan, err error) {
	if len(pkgMeta.MoveFolders) == 0 {
		return nil, nil
	}
	defer func() {
		if err != nil {
			l.Error("Error in move-folders: %v", err)
		}
	}()

	plan, err = pkgMeta.MoveFolders.Plan(projectName)
	if err != nil {
		return
	}
	err = plan.CheckReleaseDir(topDir, releaseDir)
	return
}

// registerMovedAddons adds the interface versions of the moved addons' TOC
// files to the build's game versions. Addons that `ignore-unless` drops from
// this build do not count.
func registerMovedAddons(plan *pkg.MovePlan, topDir string, ignoreUnless map[string][]string, bTTM tokens.BuildTypeTokenMap) (err error) {
	if plan == nil {
		return nil
	}
	defer func() {
		if err != nil {
			l.Error("Error reading moved TOC files: %v", err)
		}
	}()

	for _, move := range plan.KeptMoves(ignoreUnless, activeBuildTypes(bTTM)) {
		// As in the BigWigs packager, a nested target is not an addon folder, and
		// the package's own TOC files have been read already.
		if filepath.Base(move.Target) != move.Target || move.Target == plan.PackageName {
			continue
		}
		if err = registerMovedTocs(filepath.Join(topDir, filepath.FromSlash(move.Source)), move.Target); err != nil {
			return
		}
	}
	return
}

// registerMovedTocs reads the TOC files named after the target folder, which
// adds their interface versions to the build's game versions. A source that
// only exists once externals are fetched has none to read.
func registerMovedTocs(sourceDir, target string) error {
	if _, err := os.Stat(sourceDir); os.IsNotExist(err) {
		return nil
	}
	paths, err := findNamedTocFiles(sourceDir, target)
	if err != nil {
		return err
	}
	if len(paths) == 0 {
		l.Warn("No %s TOC file found in %s; WoW will not load that folder as an addon", target, sourceDir)
	}
	_, err = parseTocFiles(paths)
	return err
}

// applyMoveFolders moves the folders in the staged package and follows a
// changelog that moved with them.
func applyMoveFolders(plan *pkg.MovePlan, args *BuildArgs, pkgMeta *pkg.PkgMeta, bTTM tokens.BuildTypeTokenMap, cl *changelog.Changelog) (result *pkg.MoveResult, err error) {
	if plan == nil {
		return nil, nil
	}
	defer func() {
		if err != nil {
			l.Error("Error applying move-folders: %v", err)
		}
	}()

	result, err = plan.Apply(pkg.ApplyMovesArgs{
		TopDir:           args.TopDir,
		ReleaseDir:       args.ReleaseDir,
		Overwrite:        args.KeepPackageDir,
		License:          pkgMeta.License,
		IgnoreUnless:     pkgMeta.IgnoreUnless,
		ActiveBuildTypes: activeBuildTypes(bTTM),
	})
	if err != nil {
		return
	}
	for _, move := range result.Skipped {
		l.Info("Skipping %s: its source was removed by ignore-unless", move)
	}
	l.Info("Applied move-folders: %d folder(s) moved", len(plan.Moves)-len(result.Skipped))

	if cl.PreExistingFilePath != "" {
		moved := result.Remap(cl.PreExistingFilePath)
		if _, statErr := os.Stat(moved); statErr == nil {
			cl.PreExistingFilePath = moved
		}
	}
	return
}

// remapMoved returns where each path is after the moves.
func remapMoved(moves *pkg.MoveResult, paths []string) []string {
	if moves == nil {
		return paths
	}
	remapped := make([]string, len(paths))
	for i, p := range paths {
		remapped[i] = moves.Remap(p)
	}
	return remapped
}
