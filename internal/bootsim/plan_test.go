package bootsim

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// releaseDir writes a release directory from "Folder/File.toc" -> contents.
func releaseDir(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, contents := range files {
		path := filepath.Join(root, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(contents), 0o644))
	}
	return root
}

func plan(t *testing.T, files map[string]string) ([]Session, error) {
	t.Helper()
	addons, err := DiscoverAddons([]string{releaseDir(t, files)})
	require.NoError(t, err)
	return PlanSessions(addons)
}

// summary renders sessions as "variant: Name=File.toc ...".
func summary(sessions []Session) []string {
	var lines []string
	for _, session := range sessions {
		parts := []string{session.Variant + ":"}
		for _, target := range session.Targets {
			parts = append(parts, target.Name+"="+filepath.Base(target.TocPath))
		}
		for _, skip := range session.Skipped {
			parts = append(parts, "skip="+skip.Addon)
		}
		lines = append(lines, strings.Join(parts, " "))
	}
	return lines
}

func TestPlanSessionsOrder(t *testing.T) {
	tests := map[string]struct {
		files map[string]string
		want  string
	}{
		"alphabetical without dependencies": {
			map[string]string{"B/B.toc": "", "A/A.toc": ""},
			"base: A=A.toc B=B.toc",
		},
		"dependencies first, case insensitive, with BOM": {
			map[string]string{
				"A/A.toc": "\xef\xbb\xbf## Dependencies: b",
				"B/B.toc": "## RequiredDeps: C",
				"C/C.toc": "",
			},
			"base: C=C.toc B=B.toc A=A.toc",
		},
		"optional dependency orders when present": {
			map[string]string{"A/A.toc": "## OptionalDeps: Absent, B", "B/B.toc": ""},
			"base: B=B.toc A=A.toc",
		},
		"optional cycle gives way to required": {
			map[string]string{"A/A.toc": "## OptionalDeps: B", "B/B.toc": "## Dependencies: A"},
			"base: A=A.toc B=B.toc",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			sessions, err := plan(t, tt.files)

			require.NoError(t, err)
			assert.Equal(t, []string{tt.want}, summary(sessions))
		})
	}
}

func TestPlanSessionsFlavors(t *testing.T) {
	sessions, err := plan(t, map[string]string{
		"Core/Core.toc":                    "",
		"Core/Core_Vanilla.toc":            "",
		"Core/Core_Notes.toc":              "", // not a flavor: the client never loads it
		"Mod/Mod.toc":                      "## Dependencies: Core",
		"Retail/Retail.toc":                "",
		"RetailMod/RetailMod-Mainline.toc": "## Dependencies: Retail",
		"Libs/readme.txt":                  "",
	})

	require.NoError(t, err)
	assert.ElementsMatch(t, []string{
		"base: Core=Core.toc Mod=Mod.toc Retail=Retail.toc",
		"Mainline: Core=Core.toc Mod=Mod.toc Retail=Retail.toc RetailMod=RetailMod-Mainline.toc",
		"Vanilla: Core=Core_Vanilla.toc Mod=Mod.toc Retail=Retail.toc",
	}, summary(sessions))
}

func TestPlanSessionsDependencyNotOnFlavor(t *testing.T) {
	// A module only falling back to its base TOC is skipped where the core
	// does not load.
	sessions, err := plan(t, map[string]string{
		"Core/Core_Vanilla.toc": "",
		"Mod/Mod.toc":           "## Dependencies: Core",
		"Sub/Sub.toc":           "## Dependencies: Mod",
	})

	require.NoError(t, err)
	assert.ElementsMatch(t, []string{
		"base: skip=Mod skip=Sub",
		"Vanilla: Core=Core_Vanilla.toc Mod=Mod.toc Sub=Sub.toc",
	}, summary(sessions))
}

func TestPlanSessionsErrors(t *testing.T) {
	tests := map[string]struct {
		files map[string]string
		want  string
	}{
		"missing dependency": {
			map[string]string{"Mod/Mod.toc": "## Dependencies: Core"},
			"Mod: missing required dependency Core",
		},
		"cycle": {
			map[string]string{
				"A/A.toc": "## Dependencies: B",
				"B/B.toc": "## Dependencies: C",
				"C/C.toc": "## Dependencies: B",
			},
			"dependency cycle: B -> C -> B",
		},
		"flavor TOC without its dependency's flavor": {
			map[string]string{"Core/Core_Mainline.toc": "", "Mod/Mod_Vanilla.toc": "## Dependencies: Core"},
			"requires Core, which does not load on Vanilla",
		},
		"module that loads on no flavor": {
			map[string]string{"Core/Core_Mainline.toc": "", "Mod/Mod_Vanilla.toc": "", "Sub/Sub.toc": "## Dependencies: Core, Mod"},
			"Sub.toc would never load",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := plan(t, tt.files)

			assert.ErrorContains(t, err, tt.want)
		})
	}
}

func TestDiscoverAddonsErrors(t *testing.T) {
	root := releaseDir(t, map[string]string{"A/A.toc": "", "B/Other.toc": ""})

	_, err := DiscoverAddons([]string{filepath.Join(root, "A"), root})
	assert.ErrorContains(t, err, "addon A given twice")

	_, err = DiscoverAddons([]string{filepath.Join(root, "B")})
	assert.ErrorContains(t, err, "is named after its folder")

	_, err = DiscoverAddons([]string{filepath.Join(root, "nowhere")})
	assert.ErrorContains(t, err, "no TOC file found in")
}
