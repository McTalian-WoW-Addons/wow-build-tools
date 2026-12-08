package pkg

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v4"
)

// FolderMove is one `move-folders` entry, as written in the pkgmeta file.
type FolderMove struct {
	Source string
	Target string
}

// MoveFolders is the `move-folders` section. It keeps the file order because
// the entries are applied one after another.
type MoveFolders []FolderMove

// UnmarshalYAML decodes a `source: target` mapping, preserving its order.
func (m *MoveFolders) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind != yaml.MappingNode {
		return fmt.Errorf("move-folders must be a mapping of source: target")
	}
	moves := make(MoveFolders, 0, len(value.Content)/2)
	seen := make(map[string]bool, len(value.Content)/2)
	for i := 0; i+1 < len(value.Content); i += 2 {
		var move FolderMove
		if err := value.Content[i].Decode(&move.Source); err != nil {
			return err
		}
		if err := value.Content[i+1].Decode(&move.Target); err != nil {
			return fmt.Errorf("move-folders entry %q: the target must be a folder name: %w", move.Source, err)
		}
		if seen[move.Source] {
			return fmt.Errorf("move-folders lists %q twice", move.Source)
		}
		seen[move.Source] = true
		moves = append(moves, move)
	}
	*m = moves
	return nil
}

// PlannedMove is a validated entry. Source is relative to the package folder
// and Target to the release folder; both are slash-separated.
type PlannedMove struct {
	Entry  FolderMove
	Source string
	Target string
}

func (m PlannedMove) String() string {
	return fmt.Sprintf("move-folders entry %q: %q", m.Entry.Source, m.Entry.Target)
}

// MovePlan is the validated `move-folders` section of one package.
type MovePlan struct {
	PackageName string
	Moves       []PlannedMove
}

// within reports whether the slash path p is dir or inside it. The comparison
// ignores case, as Windows, macOS and WoW do.
func within(p, dir string) bool {
	p, dir = strings.ToLower(p), strings.ToLower(dir)
	return p == dir || strings.HasPrefix(p, dir+"/")
}

// removesTarget reports whether applying the move first deletes an existing
// target. A target holding the source (such as the package folder) is merged
// into instead.
func (m PlannedMove) removesTarget(packageName string) bool {
	return !within(packageName+"/"+m.Source, m.Target)
}

func planMove(entry FolderMove, packageName string) (PlannedMove, error) {
	move := PlannedMove{Entry: entry}
	fail := func(format string, a ...any) (PlannedMove, error) {
		return move, fmt.Errorf("%s: %s", move, fmt.Sprintf(format, a...))
	}

	rest, found := strings.CutPrefix(strings.ReplaceAll(entry.Source, "\\", "/"), packageName+"/")
	if !found {
		return fail("the source must start with %q", packageName+"/")
	}
	source, err := cleanRelPath(rest)
	if err != nil || slices.Contains(strings.Split(rest, "/"), "..") {
		return fail("the source must be a folder inside %q, without `..`", packageName+"/")
	}
	target, err := cleanRelPath(entry.Target)
	if err != nil || slices.Contains(strings.Split(strings.ReplaceAll(entry.Target, "\\", "/"), "/"), "..") {
		return fail("the target must be a relative folder name, not `.`, and without `..`")
	}
	if within(target, path.Join(packageName, source)) {
		return fail("the target is the source or inside it")
	}
	move.Source, move.Target = source, target
	return move, nil
}

// checkOrder rejects a pair of entries where applying the earlier one would
// break the later one, or the later one would delete what the earlier one moved.
func checkOrder(first, second PlannedMove, packageName string) error {
	secondSource := path.Join(packageName, second.Source)
	if strings.EqualFold(first.Target, second.Target) {
		return fmt.Errorf("%s: the target is already used by %s", second, first)
	}
	if within(second.Source, first.Source) {
		return fmt.Errorf("%s: its source is moved away by the earlier %s; list it first", second, first)
	}
	if first.removesTarget(packageName) && within(secondSource, first.Target) {
		return fmt.Errorf("%s: its source is deleted by the earlier %s", second, first)
	}
	if second.removesTarget(packageName) && within(first.Target, second.Target) {
		return fmt.Errorf("%s: its target would delete what %s moved; list it first", second, first)
	}
	return nil
}

// Plan validates every entry for a package named packageName, without touching
// the filesystem.
func (m MoveFolders) Plan(packageName string) (*MovePlan, error) {
	plan := &MovePlan{PackageName: packageName}
	var errs []error
	for _, entry := range m {
		move, err := planMove(entry, packageName)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		for _, earlier := range plan.Moves {
			if err := checkOrder(earlier, move, packageName); err != nil {
				errs = append(errs, err)
			}
		}
		plan.Moves = append(plan.Moves, move)
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return plan, nil
}

// CoreSource returns the source folder (relative to the package root) that is
// moved onto the package folder itself.
func (p *MovePlan) CoreSource() (string, bool) {
	for _, move := range p.Moves {
		if move.Target == p.PackageName {
			return move.Source, true
		}
	}
	return "", false
}

type ApplyMovesArgs struct {
	TopDir     string
	ReleaseDir string
	// Overwrite merges into existing targets instead of replacing them.
	Overwrite bool
	// License is the pkgmeta `license-output` path, copied into moved folders.
	License string
	// IgnoreUnless and ActiveBuildTypes identify sources that `ignore-unless`
	// removed on purpose; their entries are skipped.
	IgnoreUnless     map[string][]string
	ActiveBuildTypes map[string]bool
}

type appliedMove struct {
	from string
	to   string
}

// MoveResult records the moves that were applied.
type MoveResult struct {
	packageDir string
	releaseDir string
	applied    []appliedMove
	targets    []string
	Skipped    []PlannedMove
}

// Remap returns where a path from before the moves is now.
func (r *MoveResult) Remap(p string) string {
	p = filepath.Clean(p)
	for _, m := range r.applied {
		if p == m.from {
			p = m.to
		} else if rest, found := strings.CutPrefix(p, m.from+string(os.PathSeparator)); found {
			p = filepath.Join(m.to, rest)
		}
	}
	return p
}

// ZipRoots lists the folders that make up the package: the package folder,
// then each move target in entry order. Folders inside another root are left
// out, as are folders that no longer exist.
func (r *MoveResult) ZipRoots() []string {
	candidates := append([]string{r.packageDir}, r.targets...)
	var roots []string
	for i, c := range candidates {
		covered := slices.Contains(candidates[:i], c) || slices.ContainsFunc(candidates, func(o string) bool {
			return strings.HasPrefix(c, o+string(os.PathSeparator))
		})
		if _, err := os.Stat(c); err == nil && !covered {
			roots = append(roots, c)
		}
	}
	return roots
}

func ignoredUnless(source string, rules map[string][]string, active map[string]bool) bool {
	segments := strings.Split(source, "/")
	for buildType, patterns := range rules {
		if active[buildType] {
			continue
		}
		for _, pattern := range patterns {
			clean, err := cleanRelPath(pattern)
			if err != nil {
				continue
			}
			for i := range segments {
				if ok, _ := path.Match(clean, strings.Join(segments[:i+1], "/")); ok {
					return true
				}
			}
		}
	}
	return false
}

// CheckReleaseDir stops a release folder that would let a move delete the
// project being packaged.
func (p *MovePlan) CheckReleaseDir(topDir, releaseDir string) error {
	top, err := filepath.Abs(topDir)
	if err != nil {
		return err
	}
	release, err := filepath.Abs(releaseDir)
	if err != nil {
		return err
	}
	if top == release {
		return fmt.Errorf("move-folders: the release directory must differ from the top directory (%s)", top)
	}
	for _, move := range p.Moves {
		target := filepath.Join(release, filepath.FromSlash(move.Target))
		if target == top || strings.HasPrefix(top, target+string(os.PathSeparator)) {
			return fmt.Errorf("%s: the target %s contains the top directory", move, target)
		}
	}
	return nil
}

// KeptMoves returns the entries whose source `ignore-unless` leaves in the
// package for the given active build types.
func (p *MovePlan) KeptMoves(rules map[string][]string, active map[string]bool) []PlannedMove {
	var kept []PlannedMove
	for _, move := range p.Moves {
		if !ignoredUnless(move.Source, rules, active) {
			kept = append(kept, move)
		}
	}
	return kept
}

// sourcesToMove checks that every source is a folder in the staged package,
// and separates out the ones `ignore-unless` removed.
func (p *MovePlan) sourcesToMove(packageDir string, args ApplyMovesArgs) (moves, skipped []PlannedMove, err error) {
	var errs []error
	for _, move := range p.Moves {
		source := filepath.Join(packageDir, filepath.FromSlash(move.Source))
		info, statErr := os.Stat(source)
		switch {
		case statErr == nil && info.IsDir():
			moves = append(moves, move)
		case errors.Is(statErr, fs.ErrNotExist) && ignoredUnless(move.Source, args.IgnoreUnless, args.ActiveBuildTypes):
			skipped = append(skipped, move)
		case statErr == nil || errors.Is(statErr, fs.ErrNotExist):
			errs = append(errs, fmt.Errorf("%s: source folder %s does not exist in the package (check the path, `ignore` rules and externals)", move, source))
		default:
			errs = append(errs, fmt.Errorf("%s: %w", move, statErr))
		}
	}
	return moves, skipped, errors.Join(errs...)
}

// Apply moves the folders inside args.ReleaseDir. Nothing is changed unless
// every source is present.
func (p *MovePlan) Apply(args ApplyMovesArgs) (*MoveResult, error) {
	if err := p.CheckReleaseDir(args.TopDir, args.ReleaseDir); err != nil {
		return nil, err
	}
	releaseDir := filepath.Clean(args.ReleaseDir)
	packageDir := filepath.Join(releaseDir, p.PackageName)
	moves, skipped, err := p.sourcesToMove(packageDir, args)
	if err != nil {
		return nil, err
	}

	result := &MoveResult{packageDir: packageDir, releaseDir: releaseDir, Skipped: skipped}
	for _, move := range moves {
		source := filepath.Join(packageDir, filepath.FromSlash(move.Source))
		target := filepath.Join(releaseDir, filepath.FromSlash(move.Target))
		replace := !args.Overwrite && move.removesTarget(p.PackageName)
		if err := moveFolder(releaseDir, source, target, replace); err != nil {
			return nil, fmt.Errorf("%s: %w", move, err)
		}
		result.applied = append(result.applied, appliedMove{from: source, to: target})
		result.targets = append(result.targets, target)
		if err := result.copyLicense(args.License, target); err != nil {
			return nil, fmt.Errorf("%s: %w", move, err)
		}
		if err := removeEmptyParents(filepath.Dir(source), releaseDir); err != nil {
			return nil, fmt.Errorf("%s: %w", move, err)
		}
	}
	return result, nil
}

// moveFolder moves the contents of source into target. It goes through a
// temporary folder so that source may be inside target.
func moveFolder(releaseDir, source, target string, replace bool) error {
	staging, err := os.MkdirTemp(releaseDir, ".move-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(staging) }()

	staged := filepath.Join(staging, "folder")
	if err := os.Rename(source, staged); err != nil {
		return err
	}
	if replace {
		if err := os.RemoveAll(target); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(target), os.ModePerm); err != nil {
		return err
	}
	return mergeInto(staged, target)
}

// mergeInto renames source to target, merging folders that exist in both and
// overwriting files.
func mergeInto(source, target string) error {
	targetInfo, err := os.Stat(target)
	if errors.Is(err, fs.ErrNotExist) {
		return os.Rename(source, target)
	}
	if err != nil {
		return err
	}
	sourceInfo, err := os.Stat(source)
	if err != nil {
		return err
	}
	if sourceInfo.IsDir() != targetInfo.IsDir() {
		return fmt.Errorf("cannot merge %s: it is a file on one side and a folder on the other", target)
	}
	if !sourceInfo.IsDir() {
		return os.Rename(source, target)
	}
	entries, err := os.ReadDir(source)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := mergeInto(filepath.Join(source, entry.Name()), filepath.Join(target, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

func (r *MoveResult) copyLicense(license, target string) error {
	if license == "" || target == r.packageDir {
		return nil
	}
	source := filepath.Join(r.packageDir, license)
	if info, err := os.Stat(source); err != nil || info.IsDir() {
		return nil
	}
	dest := filepath.Join(target, license)
	if _, err := os.Stat(dest); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dest), os.ModePerm); err != nil {
		return err
	}
	return CopySingleFile(source, dest, nil)
}

func removeEmptyParents(dir, stop string) error {
	for dir != stop && dir != filepath.Dir(dir) {
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) > 0 {
			return err
		}
		if err := os.Remove(dir); err != nil {
			return err
		}
		dir = filepath.Dir(dir)
	}
	return nil
}
