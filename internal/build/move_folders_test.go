package build

import (
	"archive/zip"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/McTalian/wow-build-tools/internal/logger"
	"github.com/McTalian/wow-build-tools/internal/toc"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Addon folders in these fixtures avoid `_` and `-` in their names, so that
// they do not depend on project-name resolution for separated names (#322).

// gitProject writes files into a new tagged git repository.
func gitProject(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, contents := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(contents), 0o644))
	}
	for _, args := range [][]string{
		{"init", "-q"},
		{"remote", "add", "origin", "https://example.com/owner/core.git"},
		{"add", "-A"},
		{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "commit", "-qm", "init"},
		{"-c", "tag.gpgsign=false", "tag", "v1.2.3"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "git %v: %s", args, out)
	}
	return dir
}

func zipContents(t *testing.T, path string) (names []string, contents map[string]string) {
	t.Helper()
	r, err := zip.OpenReader(path)
	require.NoError(t, err)
	defer func() { _ = r.Close() }()
	contents = map[string]string{}
	for _, f := range r.File {
		name := filepath.ToSlash(f.Name)
		names = append(names, name)
		rc, err := f.Open()
		require.NoError(t, err)
		b, err := io.ReadAll(rc)
		require.NoError(t, err)
		require.NoError(t, rc.Close())
		contents[name] = string(b)
	}
	return names, contents
}

func buildProject(t *testing.T, topDir string, configure func(*BuildArgs)) error {
	t.Helper()
	oldStdout, oldStderr := os.Stdout, os.Stderr
	devNull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	require.NoError(t, err)
	os.Stdout, os.Stderr = devNull, devNull
	defer func() {
		os.Stdout, os.Stderr = oldStdout, oldStderr
		_ = devNull.Close()
	}()
	logger.InitLogger()
	args := &BuildArgs{TopDir: topDir, ReleaseDir: filepath.Join(topDir, ".release"), SkipUpload: true, SkipExternals: true, UnixLineEndings: true}
	if configure != nil {
		configure(args)
	}
	return Build(args)
}

func onlyZips(t *testing.T, topDir string) (main, noLib string) {
	t.Helper()
	zips, err := filepath.Glob(filepath.Join(topDir, ".release", "*.zip"))
	require.NoError(t, err)
	for _, z := range zips {
		if filepath.Base(z) == "Core-v1.2.3-nolib.zip" {
			noLib = z
		} else {
			require.Empty(t, main, "more than one main zip: %v", zips)
			main = z
		}
	}
	require.NotEmpty(t, main)
	return main, noLib
}

// A single addon in a subfolder with its own pkgmeta and no `move-folders`,
// built with `-t <folder>`: the zip must hold exactly that folder.
func TestSingleFolderZipUnchanged(t *testing.T) {
	repoDir := gitProject(t, map[string]string{
		"Makefile":             "ignored, outside the top directory",
		"Core/.pkgmeta":        "externals:\n  Libs/Lib: https://example.com/lib.git\nenable-nolib-creation: yes\nignore:\n  - types.lua\n",
		"Core/Core.toc":        "## Interface: 110207\n## Version: @project-version@\nCore.lua\n",
		"Core/Core.lua":        "-- @project-version@\n",
		"Core/types.lua":       "",
		"Core/Libs/Lib/l.lua":  "",
		"Core/locale/enUS.lua": "",
	})
	topDir := filepath.Join(repoDir, "Core")
	require.NoError(t, buildProject(t, topDir, nil))

	main, noLib := onlyZips(t, topDir)
	names, contents := zipContents(t, main)
	assert.Equal(t, []string{
		"Core/", "Core/CHANGELOG.md", "Core/Core.lua", "Core/Core.toc",
		"Core/Libs/", "Core/Libs/Lib/", "Core/Libs/Lib/l.lua",
		"Core/locale/", "Core/locale/enUS.lua",
	}, names)
	assert.Equal(t, "## Interface: 110207\n## Version: v1.2.3\nCore.lua\n", contents["Core/Core.toc"])
	assert.Equal(t, "-- v1.2.3\n", contents["Core/Core.lua"])

	noLibNames, _ := zipContents(t, noLib)
	assert.Equal(t, []string{
		"Core/", "Core/CHANGELOG.md", "Core/Core.lua", "Core/Core.toc",
		"Core/Libs/", "Core/locale/", "Core/locale/enUS.lua",
	}, noLibNames)
}

// The layout of a repository without a root TOC: every addon is a folder.
func TestMoveFoldersWithoutRootToc(t *testing.T) {
	dir := gitProject(t, map[string]string{
		".pkgmeta": `package-as: Core
license-output: LICENSE
enable-nolib-creation: yes
externals:
  Core/Libs/Lib: https://example.com/lib.git
  CoreMod/Libs/Other: https://example.com/other.git
move-folders:
  Core/Core: Core
  Core/CoreMod: CoreMod
ignore:
  - Makefile
  - CoreSpec
  - CoreMod/types.lua
`,
		"Makefile":                  "",
		"LICENSE":                   "the license",
		"CoreSpec/spec.lua":         "",
		"Core/.pkgmeta":             "ignore:\n  - Core.lua\n",
		"Core/Core.toc":             "## Interface: 110207\n## Version: @project-version@\nCore.lua\n",
		"Core/Core.lua":             "-- @package-name@\n",
		"Core/Libs/Lib/l.lua":       "",
		"CoreMod/CoreMod.toc":       "## Interface: 38007\n## Version: @project-version@\n## Dependencies: Core\n#@no-lib-strip@\nLibs\\Other\\o.lua\n#@end-no-lib-strip@\nlocale\\enUS.lua\n",
		"CoreMod/locale/enUS.lua":   "-- @project-version@\n",
		"CoreMod/types.lua":         "",
		"CoreMod/Libs/Other/o.lua":  "",
		"CoreMod/.pkgmeta":          "ignore:\n  - locale\n",
		"CoreMod/Libs/keep/own.lua": "",
	})
	require.NoError(t, buildProject(t, dir, nil))

	main, noLib := onlyZips(t, dir)
	names, contents := zipContents(t, main)
	assert.Equal(t, []string{
		"Core/", "Core/CHANGELOG.md", "Core/Core.lua", "Core/Core.toc", "Core/LICENSE",
		"Core/Libs/", "Core/Libs/Lib/", "Core/Libs/Lib/l.lua",
		"CoreMod/", "CoreMod/CoreMod.toc", "CoreMod/LICENSE",
		"CoreMod/Libs/", "CoreMod/Libs/Other/", "CoreMod/Libs/Other/o.lua",
		"CoreMod/Libs/keep/", "CoreMod/Libs/keep/own.lua",
		"CoreMod/locale/", "CoreMod/locale/enUS.lua",
	}, names)
	assert.Equal(t, "## Interface: 110207\n## Version: v1.2.3\nCore.lua\n", contents["Core/Core.toc"])
	assert.Equal(t, "-- Core\n", contents["Core/Core.lua"])
	assert.Contains(t, contents["CoreMod/CoreMod.toc"], "## Version: v1.2.3")
	assert.Equal(t, "-- v1.2.3\n", contents["CoreMod/locale/enUS.lua"])
	assert.Equal(t, "the license", contents["CoreMod/LICENSE"])
	assert.Contains(t, toc.GetGameVersions(), "3.80.7", "moved TOC interface versions are registered")

	noLibNames, noLibContents := zipContents(t, noLib)
	assert.NotContains(t, noLibNames, "Core/Libs/Lib/l.lua")
	assert.NotContains(t, noLibNames, "CoreMod/Libs/Other/o.lua")
	assert.Contains(t, noLibNames, "CoreMod/Libs/keep/own.lua")
	assert.NotContains(t, noLibContents["CoreMod/CoreMod.toc"], `Libs\Other\o.lua`)
}

func TestMoveFoldersWithRootToc(t *testing.T) {
	dir := gitProject(t, map[string]string{
		".pkgmeta": `package-as: Core
manual-changelog:
  filename: Modules/Mod/CHANGES.md
move-folders:
  Core/Modules/Mod: CoreMod
ignore-unless:
  alpha:
    - Tests
`,
		"Core.toc":                "## Interface: 110207\nCore.lua\n",
		"Core.lua":                "",
		"Modules/Mod/CoreMod.toc": "## Interface: 110207\nMod.lua\n",
		"Modules/Mod/Mod.lua":     "",
		"Modules/Mod/CHANGES.md":  "changes\n",
	})
	require.NoError(t, buildProject(t, dir, nil))

	main, _ := onlyZips(t, dir)
	names, _ := zipContents(t, main)
	assert.Equal(t, []string{
		"Core/", "Core/Core.lua", "Core/Core.toc",
		"CoreMod/", "CoreMod/CHANGES.md", "CoreMod/CoreMod.toc", "CoreMod/Mod.lua",
	}, names)

	// Rebuilding into the kept package folder, as watch does.
	require.NoError(t, buildProject(t, dir, func(a *BuildArgs) { a.KeepPackageDir, a.SkipZip = true, true }))
	assert.FileExists(t, filepath.Join(dir, ".release", "CoreMod", "Mod.lua"))
	assert.NoDirExists(t, filepath.Join(dir, ".release", "Core", "Modules"))
}

func TestMoveFoldersIgnoreUnlessGameVersions(t *testing.T) {
	files := map[string]string{
		".pkgmeta": `package-as: Core
move-folders:
  Core/Mod: Mod
  Core/TestMod: TestMod
ignore-unless:
  alpha:
    - TestMod
`,
		"Core.toc":            "## Interface: 110207\n",
		"Mod/Mod.toc":         "## Interface: 110207, 50503\n",
		"TestMod/TestMod.toc": "## Interface: 110207, 38007\n",
	}
	tests := []struct {
		name      string
		configure func(*BuildArgs)
		included  bool
	}{
		{"release", func(a *BuildArgs) { a.ForceRelease = true }, false},
		{"alpha", func(a *BuildArgs) { a.ForceAlpha = true }, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			toc.ResetGameVersions()
			dir := gitProject(t, files)
			require.NoError(t, buildProject(t, dir, func(a *BuildArgs) { a.SkipZip = true; tt.configure(a) }))

			assert.Contains(t, toc.GetGameVersions(), "5.5.3", "a module in every build counts")
			if tt.included {
				assert.Contains(t, toc.GetGameVersions(), "3.80.7")
				assert.DirExists(t, filepath.Join(dir, ".release", "TestMod"))
			} else {
				assert.NotContains(t, toc.GetGameVersions(), "3.80.7")
				assert.NoDirExists(t, filepath.Join(dir, ".release", "TestMod"))
			}
		})
	}
}

func TestMoveFoldersErrors(t *testing.T) {
	tests := []struct {
		name    string
		pkgmeta string
		want    string
	}{
		{"missing source", "package-as: Core\nmove-folders:\n  Core/Nope: Nope\n", `"Core/Nope": "Nope"`},
		{"invalid entry", "package-as: Core\nmove-folders:\n  Core/Mod: ..\n", "target must be"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := gitProject(t, map[string]string{".pkgmeta": tt.pkgmeta, "Core.toc": "## Interface: 110207\n", "Mod/Mod.toc": ""})
			assert.ErrorContains(t, buildProject(t, dir, nil), tt.want)
			zips, err := filepath.Glob(filepath.Join(dir, ".release", "*.zip"))
			require.NoError(t, err)
			assert.Empty(t, zips)
		})
	}
}

// A release folder equal to the top directory would make preparing the package
// folder delete a source folder, so it is rejected before anything is written.
func TestMoveFoldersRejectsTopDirAsReleaseDir(t *testing.T) {
	dir := gitProject(t, map[string]string{
		".pkgmeta":      "package-as: Core\nmove-folders:\n  Core/Core: Core\n",
		"Core/Core.toc": "## Interface: 110207\n",
	})
	assert.ErrorContains(t, buildProject(t, dir, func(a *BuildArgs) { a.ReleaseDir = dir }), "must differ")
	assert.FileExists(t, filepath.Join(dir, "Core", "Core.toc"))
}

func TestGetProjectTocFilesErrors(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"no pkgmeta", map[string]string{"x": ""}, "no TOC file found"},
		{"bad pkgmeta", map[string]string{".pkgmeta": "move-folders: [a]\n"}, "must be a mapping"},
		{"no move-folders", map[string]string{".pkgmeta": "package-as: Core\n"}, "no TOC file found"},
		{"nothing targets the package", map[string]string{".pkgmeta": "package-as: Core\nmove-folders:\n  Core/Mod: Mod\n"}, `no move-folders entry targets "Core"`},
		{"core without its TOC", map[string]string{".pkgmeta": "package-as: Core\nmove-folders:\n  Core/Src: Core\n", "Src/Other.toc": ""}, "no Core TOC file found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := gitProject(t, tt.files)
			_, _, err := getProjectTocFiles(dir, "")
			assert.ErrorContains(t, err, tt.want)
		})
	}
}

func TestFindNamedTocFiles(t *testing.T) {
	dir := gitProject(t, map[string]string{
		"Mod.toc": "", "Mod_Mainline.toc": "", "Mod-Vanilla.toc": "",
		"ModExtra.toc": "", "Mod_Extra.toc": "", "Mod_Extra_Mainline.toc": "", "Mod_.toc": "",
	})
	found, err := findNamedTocFiles(dir, "Mod")
	require.NoError(t, err)
	for i := range found {
		found[i] = filepath.Base(found[i])
	}
	slices.Sort(found)
	assert.Equal(t, []string{"Mod-Vanilla.toc", "Mod.toc", "Mod_Mainline.toc"}, found)
}

func TestDetermineDirsToWatchMoveFolders(t *testing.T) {
	dir := gitProject(t, map[string]string{
		".pkgmeta":      "package-as: Core\nmove-folders:\n  Core/Core: Core\n  Core/Mod: Mod\n",
		"Core/Core.toc": "Core.lua\n", "Core/Core.lua": "",
		"Mod/Mod.toc": "sub\\Mod.lua\n", "Mod/sub/Mod.lua": "",
	})
	dirs, err := determineDirsToWatch(dir)
	require.NoError(t, err)
	assert.Contains(t, dirs, filepath.Join(dir, "Core"))
	assert.Equal(t, "Core", func() string { n, _ := determineProjectNameForWatch(dir); return n }())
}
