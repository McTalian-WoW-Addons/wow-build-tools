package build

import (
	"fmt"

	"github.com/McTalian/wow-build-tools/internal/license"
	"github.com/McTalian/wow-build-tools/internal/logger"
	"github.com/McTalian/wow-build-tools/internal/pkg"
	"github.com/McTalian/wow-build-tools/internal/repo"
	"github.com/McTalian/wow-build-tools/internal/toc"
)

func initializePkgDir(topDir string, args *BuildArgs, projectName string, tocFiles []*toc.Toc, pkgMeta *pkg.PkgMeta, vR repo.VcsRepo) (packageDir string, err error) {
	defer func() {
		if err != nil {
			l.Error("Error initializing package directory: %v", err)
		}
	}()

	copyLogGroup := logger.NewLogGroup(fmt.Sprintf("%sPreparing Package Directory", logger.Package))
	defer copyLogGroup.Flush(true)

	l.Debug("Top Directory: %s", topDir)
	l.Debug("Top Directory from Flags: %s", args.TopDir)
	l.Debug("Release Directory: %s", args.ReleaseDir)
	l.Debug("Project Name: %s", projectName)
	packageDir, err = pkg.PreparePkgDir(projectName, args.ReleaseDir, args.KeepPackageDir)
	l.Debug("Package Directory: %s", packageDir)
	if err != nil {
		return
	}

	err = license.EnsureLicensePresent(pkgMeta.License, topDir, packageDir, licenseCurseId(args.CurseId, tocFiles))
	if err != nil {
		return
	}

	if !args.SkipCopy {
		projCopy := pkg.NewPkgCopy(topDir, packageDir, pkgMeta.Ignore, vR)
		err = projCopy.CopyToPackageDir(copyLogGroup)
		if err != nil {
			return
		}
	}

	return
}

// licenseCurseId is the CurseForge project the license is downloaded from: the
// flag when given ("0" meaning none), else the TOC's X-Curse-Project-ID. Like the
// BigWigs packager, TOC files that leave the ID out are ignored. Unlike it, which
// takes the first ID it finds, differing IDs across TOC files settle nothing here
// (the upload errors on them too), so no license is downloaded.
func licenseCurseId(flag string, tocFiles []*toc.Toc) string {
	if flag != "" {
		return flag
	}

	found := ""
	for _, t := range tocFiles {
		if t.CurseId == "" {
			continue
		}
		if found != "" && found != t.CurseId {
			l.Warn("TOC files have differing X-Curse-Project-ID values; not downloading the license (pass --curseId to choose)")
			return ""
		}
		found = t.CurseId
	}
	return found
}
