package build

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/McTalian/wow-build-tools/internal/pkg"
	"github.com/McTalian/wow-build-tools/internal/toc"
)

func getTocFiles(topDir string) (projectName string, tocFiles []*toc.Toc, err error) {
	tocFilePaths, err := toc.FindTocFiles(topDir)
	if err != nil {
		return
	}

	projectName = toc.DetermineProjectName(tocFilePaths)

	tocFiles, err = parseTocFiles(tocFilePaths)
	if err != nil {
		return
	}

	if len(tocFiles) == 0 {
		err = fmt.Errorf("no TOC files found in %s", topDir)
		return
	}

	return
}

func parseTocFiles(tocFilePaths []string) (tocFiles []*toc.Toc, err error) {
	for _, tocFilePath := range tocFilePaths {
		var t *toc.Toc
		t, err = toc.NewToc(tocFilePath)
		if err != nil {
			return
		}
		tocFiles = append(tocFiles, t)
	}
	return
}

// getProjectTocFiles is getTocFiles for a project root. A root without TOC
// files is also accepted when its pkgmeta names the package and `move-folders`
// moves a folder holding the package's TOC files onto it.
func getProjectTocFiles(topDir, pkgmetaFile string) (string, []*toc.Toc, error) {
	projectName, tocFiles, rootErr := getTocFiles(topDir)
	if rootErr == nil {
		return projectName, tocFiles, nil
	}
	if matches, err := filepath.Glob(filepath.Join(topDir, "*.toc")); err != nil || len(matches) > 0 {
		return "", nil, rootErr
	}

	pkgMeta, err := pkg.Parse(&pkg.ParseArgs{PkgDir: topDir, PkgmetaFile: pkgmetaFile})
	var notFound *pkg.PkgMetaFileNotFound
	switch {
	case errors.As(err, &notFound):
		return "", nil, rootErr
	case err != nil:
		return "", nil, err
	case pkgMeta.PackageAs == "" || len(pkgMeta.MoveFolders) == 0:
		return "", nil, rootErr
	}

	tocFiles, err = movedCoreTocFiles(topDir, pkgMeta, rootErr)
	if err != nil {
		return "", nil, err
	}
	return pkgMeta.PackageAs, tocFiles, nil
}

// movedCoreTocFiles reads the package's TOC files from the folder that
// `move-folders` moves onto the package folder.
func movedCoreTocFiles(topDir string, pkgMeta *pkg.PkgMeta, rootErr error) ([]*toc.Toc, error) {
	plan, err := pkgMeta.MoveFolders.Plan(pkgMeta.PackageAs)
	if err != nil {
		return nil, err
	}
	source, found := plan.CoreSource()
	if !found {
		return nil, fmt.Errorf("%w, and no move-folders entry targets %q", rootErr, pkgMeta.PackageAs)
	}
	coreDir := filepath.Join(topDir, filepath.FromSlash(source))
	paths, err := findNamedTocFiles(coreDir, pkgMeta.PackageAs)
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("no %s TOC file found in %s", pkgMeta.PackageAs, coreDir)
	}
	return parseTocFiles(paths)
}

// findNamedTocFiles returns the TOC files in dir that belong to an addon folder
// called name: name.toc, or name followed by a flavor suffix.
func findNamedTocFiles(dir, name string) ([]string, error) {
	matches, err := filepath.Glob(filepath.Join(dir, "*.toc"))
	if err != nil {
		return nil, err
	}
	var named []string
	for _, match := range matches {
		rest, found := strings.CutPrefix(strings.TrimSuffix(filepath.Base(match), ".toc"), name)
		if found && (rest == "" || isFlavorSuffix(rest)) {
			named = append(named, match)
		}
	}
	return named, nil
}

// isFlavorSuffix reports whether s is a separator followed by a known flavor,
// such as "_Mainline" or "-Vanilla".
func isFlavorSuffix(s string) bool {
	if len(s) < 2 || (s[0] != '-' && s[0] != '_') {
		return false
	}
	flavor, suffix := toc.TocFileToGameFlavor(s)
	return flavor != toc.Unknown && suffix == s[1:]
}
