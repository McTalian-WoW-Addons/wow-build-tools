package cmd

import (
	"bytes"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/McTalian/wow-build-tools/internal/logger"
)

// runBootSimCmd executes `boot-sim` with the given args and returns what it logged.
func runBootSimCmd(t *testing.T, args ...string) (string, error) {
	t.Helper()
	requireLua(t)
	logger.InitLogger()

	// A repeatable flag appends once it has been set, so empty it between runs.
	require.NoError(t, bootSimCmd.Flags().Lookup("topDir").Value.(pflag.SliceValue).Replace(nil))

	var buf bytes.Buffer
	previous, flags := log.Writer(), log.Flags()
	log.SetOutput(&buf)
	log.SetFlags(0)
	defer func() {
		log.SetOutput(previous)
		log.SetFlags(flags)
		resetCommands()
	}()

	rootCmd.SetArgs(append([]string{"boot-sim"}, args...))
	err := rootCmd.Execute()
	return buf.String(), err
}

func requireLua(t *testing.T) {
	t.Helper()
	for _, name := range []string{"lua5.1", "lua5.4", "lua"} {
		if _, err := exec.LookPath(name); err == nil {
			return
		}
	}
	t.Skip("no Lua interpreter on PATH")
}

// writeAddon creates root/name with a base TOC that loads main.lua.
func writeAddon(t *testing.T, root, name, directives, lua string) string {
	t.Helper()
	dir := filepath.Join(root, name)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, name+".toc"), []byte(directives+"\nmain.lua\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.lua"), []byte(lua), 0o644))
	return dir
}

// single.log was captured from the binary built before --topDir became
// repeatable, so this pins the single-directory output byte for byte. The
// fixture declares a dependency that is not installed: one directory is never
// dependency-checked.
func TestBootSimSingleDirOutputUnchanged(t *testing.T) {
	want, err := os.ReadFile("testdata/bootsim/golden/single.log")
	require.NoError(t, err)

	got, err := runBootSimCmd(t, "-t", "testdata/bootsim/golden/Single")

	assert.EqualError(t, err, "boot simulation failed")
	assert.Equal(t, string(want), got)
}

const coreLua = `
local addonName, ns = ...
ns.owner = addonName
_G.CoreShared = { loadedFor = {} }
local frame = CreateFrame("Frame")
frame:RegisterEvent("ADDON_LOADED")
frame:SetScript("OnEvent", function(_, _, name)
	table.insert(CoreShared.loadedFor, name)
end)
`

// The module asserts it sees the core's global and its ADDON_LOADED history,
// but gets its own name and private table.
const moduleLua = `
local addonName, ns = ...
assert(addonName == "CoreModule", "wrong addon name " .. tostring(addonName))
assert(ns.owner == nil, "private table is shared with the core")
assert(CoreShared, "core did not load first")
assert(CoreShared.loadedFor[1] == "Core", "core ADDON_LOADED did not fire before the module loaded")
local frame = CreateFrame("Frame")
frame:RegisterEvent("PLAYER_ENTERING_WORLD")
frame:SetScript("OnEvent", function()
	assert(CoreShared.loadedFor[2] == "CoreModule", "core did not see the module's ADDON_LOADED")
end)
`

func TestBootSimCoreAndModule(t *testing.T) {
	root := t.TempDir()
	// Separator-free names: nothing here depends on how "_" folder names are
	// resolved in single-directory mode.
	core := writeAddon(t, root, "Core", "## Interface: 120001", coreLua)
	module := writeAddon(t, root, "CoreModule", "## Dependencies: Core", moduleLua)

	for name, args := range map[string][]string{
		"core first":   {"-t", core, "-t", module},
		"module first": {"-t", module, "-t", core},
		"release dir":  {"-t", root},
	} {
		t.Run(name, func(t *testing.T) {
			out, err := runBootSimCmd(t, args...)

			require.NoError(t, err, out)
			assert.Regexp(t, `(?s)\[base\] Core \(.*PASS \(3 steps\).*\[base\] CoreModule \(.*PASS \(2 steps\)`, out)
		})
	}
}

// Module folders are conventionally named <Core>_<Module>; the folder name is
// the addon name.
func TestBootSimSeparatedModuleName(t *testing.T) {
	root := t.TempDir()
	writeAddon(t, root, "Core", "", "")
	writeAddon(t, root, "Core_Currency", "## RequiredDeps: core, Blizzard_Settings",
		`assert(... == "Core_Currency")`)

	out, err := runBootSimCmd(t, "-t", root)

	require.NoError(t, err, out)
	assert.Contains(t, out, "[base] Core_Currency (")
}

func TestBootSimReportsErrorsPerAddon(t *testing.T) {
	root := t.TempDir()
	writeAddon(t, root, "Core", "", "")
	writeAddon(t, root, "BadLoad", "## Dependencies: Core", `error("kaboom")`)
	writeAddon(t, root, "BadEvent", "## Dependencies: Core", `
local f = CreateFrame("Frame")
f:RegisterEvent("ADDON_LOADED")
f:SetScript("OnEvent", function() error("late kaboom") end)
`)
	broken := writeAddon(t, root, "BadInclude", "missing.xml", "")

	out, err := runBootSimCmd(t, "-t", root)

	assert.EqualError(t, err, "boot simulation failed for: BadEvent, BadInclude, BadLoad")
	assert.Regexp(t, `\[base\] BadLoad \(.*\[load\] .*main.lua: .*kaboom`, out)
	assert.Regexp(t, `\[base\] BadEvent \(.*\[event\] ADDON_LOADED\(BadEvent\): .*late kaboom`, out)
	assert.Regexp(t, `\[base\] BadInclude \(.*\[load\] .*`+filepath.Base(broken)+`.toc: .*missing.xml`, out)
	assert.Regexp(t, `\[base\] Core \(.*PASS`, out)
}

func TestBootSimMissingDependency(t *testing.T) {
	root := t.TempDir()
	module := writeAddon(t, root, "Module", "## Dependencies: Core", "")

	_, err := runBootSimCmd(t, "-t", module, "-t", writeAddon(t, root, "Other", "", ""))

	assert.ErrorContains(t, err, "Module: missing required dependency Core")
}

func TestBootSimNoTocAnywhere(t *testing.T) {
	_, err := runBootSimCmd(t, "-t", t.TempDir())

	assert.ErrorContains(t, err, "no TOC file found in")
}
