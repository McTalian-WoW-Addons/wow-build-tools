package pkg

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v4"
)

func TestMoveFoldersUnmarshal(t *testing.T) {
	var meta PkgMeta
	require.NoError(t, yaml.Unmarshal([]byte("move-folders:\n  P/z: Z\n  P/a: A\n  P/m: M\n"), &meta))
	assert.Equal(t, MoveFolders{{"P/z", "Z"}, {"P/a", "A"}, {"P/m", "M"}}, meta.MoveFolders, "file order is kept")

	assert.ErrorContains(t, yaml.Unmarshal([]byte("move-folders:\n  P/a: A\n  P/a: B\n"), &meta), "twice")
	assert.ErrorContains(t, yaml.Unmarshal([]byte("move-folders:\n  - P/a\n"), &meta), "must be a mapping")
}

func TestMoveFoldersPlan(t *testing.T) {
	valid := []MoveFolders{
		{{"Pkg/Pkg", "Pkg"}, {"Pkg/Mod", "Mod"}},
		{{"Pkg/Mods/A", "A"}, {"Pkg/Mods", "Rest"}},
		{{"Pkg/A", "Other/Nested"}},
		{{"Pkg/A", "Pkg/Sub"}},
	}
	for _, moves := range valid {
		_, err := moves.Plan("Pkg")
		assert.NoError(t, err, "%v", moves)
	}

	invalid := []struct {
		moves MoveFolders
		want  string
	}{
		{MoveFolders{{"Other/A", "A"}}, `must start with "Pkg/"`},
		{MoveFolders{{"Pkg", "A"}}, `must start with "Pkg/"`},
		{MoveFolders{{"Pkg/", "A"}}, "source must be a folder"},
		{MoveFolders{{"Pkg/../A", "A"}}, "source must be a folder"},
		{MoveFolders{{"Pkg/A", ""}}, "target must be"},
		{MoveFolders{{"Pkg/A", "."}}, "target must be"},
		{MoveFolders{{"Pkg/A", "/tmp/A"}}, "target must be"},
		{MoveFolders{{"Pkg/A", "../A"}}, "target must be"},
		{MoveFolders{{"Pkg/A", "B/../C"}}, "target must be"},
		{MoveFolders{{"Pkg/A", "Pkg/A"}}, "the source or inside it"},
		{MoveFolders{{"Pkg/A", "Pkg/A/B"}}, "the source or inside it"},
		{MoveFolders{{"Pkg/A", "X"}, {"Pkg/B", "x"}}, "already used"},
		{MoveFolders{{"Pkg/Mods", "M"}, {"Pkg/Mods/A", "A"}}, "moved away"},
		{MoveFolders{{"Pkg/A", "Pkg/B"}, {"Pkg/B", "C"}}, "is deleted by"},
		{MoveFolders{{"Pkg/A", "X/Y"}, {"Pkg/B", "X"}}, "would delete"},
	}
	for _, tt := range invalid {
		_, err := tt.moves.Plan("Pkg")
		assert.ErrorContains(t, err, tt.want, "%v", tt.moves)
	}
}

func readAt(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(b)
}

func applyMoves(t *testing.T, release string, moves MoveFolders, args ApplyMovesArgs) (*MoveResult, error) {
	t.Helper()
	plan, err := moves.Plan("Pkg")
	require.NoError(t, err)
	args.ReleaseDir = release
	args.TopDir = filepath.Dir(release)
	return plan.Apply(args)
}

func TestApplyMoves(t *testing.T) {
	release := filepath.Join(t.TempDir(), ".release")
	writeTree(t, release, map[string]string{
		"Pkg/LICENSE":               "license",
		"Pkg/Pkg/Pkg.toc":           "core",
		"Pkg/Pkg/Pkg/inner.lua":     "same name as its parent",
		"Pkg/Pkg/Libs/b.lua":        "b",
		"Pkg/Libs/a.lua":            "a",
		"Pkg/Mods/A/A.toc":          "a",
		"Pkg/B/B.toc":               "b",
		"Pkg/B/LICENSE":             "own license",
		"A/stale.lua":               "from an earlier build",
		"Other/Nested/stale.lua":    "stale",
		"Pkg/Nest/Nest.toc":         "n",
		"Unrelated/Unrelated.thing": "kept",
	})

	result, err := applyMoves(t, release, MoveFolders{
		{"Pkg/Pkg", "Pkg"},
		{"Pkg/Mods/A", "A"},
		{"Pkg/B", "B"},
		{"Pkg/Nest", "Other/Nested"},
	}, ApplyMovesArgs{License: "LICENSE"})
	require.NoError(t, err)
	at := func(name string) string { return filepath.Join(release, filepath.FromSlash(name)) }

	assert.Equal(t, "core", readAt(t, at("Pkg/Pkg.toc")))
	assert.Equal(t, "same name as its parent", readAt(t, at("Pkg/Pkg/inner.lua")))
	assert.FileExists(t, at("Pkg/Libs/a.lua"))
	assert.FileExists(t, at("Pkg/Libs/b.lua"))
	assert.Equal(t, "license", readAt(t, at("A/LICENSE")))
	assert.NoFileExists(t, at("A/stale.lua"), "existing target is replaced")
	assert.NoFileExists(t, at("Other/Nested/stale.lua"))
	assert.Equal(t, "own license", readAt(t, at("B/LICENSE")))
	assert.NoDirExists(t, at("Pkg/Mods"), "emptied parent is removed")
	assert.NoDirExists(t, at("Pkg/B"))
	assert.FileExists(t, at("Unrelated/Unrelated.thing"))
	leftovers, err := filepath.Glob(at(".move-*"))
	require.NoError(t, err)
	assert.Empty(t, leftovers)

	assert.Equal(t, []string{at("Pkg"), at("A"), at("B"), at("Other/Nested")}, result.ZipRoots())
	assert.Equal(t, at("Pkg/Libs/b.lua"), result.Remap(at("Pkg/Pkg/Libs/b.lua")))
	assert.Equal(t, at("A/Libs"), result.Remap(release+string(os.PathSeparator)+"Pkg/Mods/A/Libs"))
	assert.Equal(t, at("Pkg/Mods/AB"), result.Remap(at("Pkg/Mods/AB")))
}

func TestApplyMovesOverwriteMerges(t *testing.T) {
	release := filepath.Join(t.TempDir(), ".release")
	writeTree(t, release, map[string]string{
		"Pkg/A/new.lua":     "new",
		"Pkg/A/sub/x.lua":   "updated",
		"A/old.lua":         "old",
		"A/sub/x.lua":       "outdated",
		"Pkg/Pkg.toc":       "",
		"A/sub/another.lua": "",
	})
	_, err := applyMoves(t, release, MoveFolders{{"Pkg/A", "A"}}, ApplyMovesArgs{Overwrite: true})
	require.NoError(t, err)
	assert.FileExists(t, filepath.Join(release, "A", "old.lua"))
	assert.FileExists(t, filepath.Join(release, "A", "new.lua"))
	assert.FileExists(t, filepath.Join(release, "A", "sub", "another.lua"))
	assert.Equal(t, "updated", readAt(t, filepath.Join(release, "A", "sub", "x.lua")))
}

func TestApplyMovesMissingSourceChangesNothing(t *testing.T) {
	release := filepath.Join(t.TempDir(), ".release")
	writeTree(t, release, map[string]string{"Pkg/A/a.lua": "", "Pkg/File": "", "Gone/keep.lua": ""})

	_, err := applyMoves(t, release, MoveFolders{{"Pkg/A", "A"}, {"Pkg/Gone", "Gone"}, {"Pkg/File", "F"}}, ApplyMovesArgs{})
	require.Error(t, err)
	assert.ErrorContains(t, err, `"Pkg/Gone": "Gone"`)
	assert.ErrorContains(t, err, filepath.Join(release, "Pkg", "Gone"))
	assert.ErrorContains(t, err, `"Pkg/File": "F"`)
	assert.FileExists(t, filepath.Join(release, "Pkg", "A", "a.lua"))
	assert.NoDirExists(t, filepath.Join(release, "A"))
	assert.FileExists(t, filepath.Join(release, "Gone", "keep.lua"))
}

func TestApplyMovesIgnoreUnless(t *testing.T) {
	release := filepath.Join(t.TempDir(), ".release")
	writeTree(t, release, map[string]string{"Pkg/A/a.lua": ""})
	moves := MoveFolders{{"Pkg/A", "A"}, {"Pkg/Tests/Suite", "Suite"}}
	rules := map[string][]string{"alpha": {"Tests"}}

	_, err := applyMoves(t, release, moves, ApplyMovesArgs{IgnoreUnless: rules, ActiveBuildTypes: map[string]bool{"alpha": true}})
	assert.ErrorContains(t, err, "does not exist", "an active build type must have the source")

	result, err := applyMoves(t, release, moves, ApplyMovesArgs{IgnoreUnless: rules})
	require.NoError(t, err)
	require.Len(t, result.Skipped, 1)
	assert.Equal(t, "Suite", result.Skipped[0].Target)
	assert.NoDirExists(t, filepath.Join(release, "Suite"))
}

func TestApplyMovesMergeConflict(t *testing.T) {
	release := filepath.Join(t.TempDir(), ".release")
	writeTree(t, release, map[string]string{"Pkg/Core/thing": "file", "Pkg/thing/x": "folder"})
	_, err := applyMoves(t, release, MoveFolders{{"Pkg/Core", "Pkg"}}, ApplyMovesArgs{})
	assert.ErrorContains(t, err, "a file on one side and a folder on the other")
}

func TestApplyMovesProtectsTopDir(t *testing.T) {
	parent := t.TempDir()
	writeTree(t, parent, map[string]string{"project/Mod/Mod.toc": "", "Pkg/Mod/Mod.toc": ""})
	plan, err := MoveFolders{{"Pkg/Mod", "project"}}.Plan("Pkg")
	require.NoError(t, err)

	_, err = plan.Apply(ApplyMovesArgs{TopDir: filepath.Join(parent, "project"), ReleaseDir: parent})
	assert.ErrorContains(t, err, "contains the top directory")
	_, err = plan.Apply(ApplyMovesArgs{TopDir: parent, ReleaseDir: parent})
	assert.ErrorContains(t, err, "must differ")
	assert.FileExists(t, filepath.Join(parent, "project", "Mod", "Mod.toc"))
}

func TestMoveFolders_NonTextTargetNamesEntry(t *testing.T) {
	for name, target := range map[string]string{"mapping": "{}", "list": "[]"} {
		t.Run(name, func(t *testing.T) {
			var pkgMeta PkgMeta

			err := yaml.Unmarshal([]byte("move-folders:\n  A/x: "+target+"\n"), &pkgMeta)

			require.ErrorContains(t, err, `move-folders entry "A/x": the target must be a folder name`)
		})
	}
}
