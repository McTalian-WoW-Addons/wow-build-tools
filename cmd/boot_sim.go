/*
Copyright © 2025 Rob "McTalian" Anderson

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in
all copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN
THE SOFTWARE.
*/
package cmd

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/McTalian/wow-build-tools/internal/bootsim"
	"github.com/McTalian/wow-build-tools/internal/logger"
	"github.com/McTalian/wow-build-tools/internal/toc"
)

var bootSimTopDirs []string
var bootSimMockPath string

var bootSimCmd = &cobra.Command{
	Use:   "boot-sim",
	Short: "Simulate a client login to catch Lua errors before they reach a player",
	Long: `Resolves each .toc file's real load order (following XML Script/Include
chains), loads every file through a real Lua interpreter, and fires the
ADDON_LOADED and PLAYER_ENTERING_WORLD events the same way a real client
does on login.

A curated set of known WoW API globals (see KNOWN_WOW_APIS in boot_sim.lua)
silently resolves to a no-op stub rather than erroring; everything else is
real nil, including addon/library-defined globals like LibStub — that's
deliberate, so common init-guard idioms ("if not LibStub then ...") behave
correctly instead of reading as already loaded. So by default this catches
bugs in the addon's own code — nil references, load-order mistakes, syntax
errors — not general WoW API coverage gaps. Pass --mocks with a plain Lua
file (e.g. a busted _mocks/helper.lua, if it has no busted-specific
dependencies) to seed real WoW API globals first; anything it sets is used
as-is. It runs against every .toc file found (one per game flavor).

Requires lua5.1, lua5.4, or lua on PATH (checked in that order) — the
simulator script is embedded in this binary, but it needs a real
interpreter to run on. lua5.1 matches the WoW client exactly.

Several addons (for example a core addon and its module addons) are
simulated together by repeating --topDir, one per addon package directory,
or by pointing it at a release directory that holds the addon folders. Each
folder name is the addon name. They are ordered by ## Dependencies and
## RequiredDeps (## OptionalDeps only affects order), share one global
environment, each get their own private addon table, and errors are
reported per addon. A cycle or a required dependency that was not passed in
is an error; Blizzard_* dependencies are assumed present. There is one
session per TOC flavor suffix found.

A single --topDir that contains .toc files simulates just that addon and
does not check its dependencies.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		if len(bootSimTopDirs) == 1 {
			if tocFiles, err := toc.FindTocFiles(bootSimTopDirs[0]); err == nil {
				return bootSimSingle(tocFiles, bootSimMockPath)
			}
		}

		return bootSimAddons(bootSimTopDirs, bootSimMockPath)
	},
}

// bootSimSingle simulates one addon directory, one session per .toc file.
func bootSimSingle(tocFiles []string, mockPath string) error {
	l := logger.GetSubLog("BOOT_SIM")
	addonName := toc.DetermineProjectName(tocFiles)

	anyFailed := false
	for _, tocFile := range tocFiles {
		ok, steps, err := bootsim.Run(tocFile, addonName, mockPath)
		if err != nil {
			anyFailed = true
			l.Error("%s: %v", tocFile, err)
			continue
		}

		if !ok {
			anyFailed = true
			logFailedSteps(l, tocFile, steps)
			continue
		}

		l.Info("%s: PASS (%d steps)", tocFile, len(steps))
	}

	if anyFailed {
		return fmt.Errorf("boot simulation failed")
	}

	return nil
}

// bootSimAddons simulates several addons together, in dependency order.
func bootSimAddons(topDirs []string, mockPath string) error {
	l := logger.GetSubLog("BOOT_SIM")
	addons, err := bootsim.DiscoverAddons(topDirs)
	if err != nil {
		return err
	}
	sessions, err := bootsim.PlanSessions(addons)
	if err != nil {
		return err
	}

	failed := map[string]bool{}
	for _, session := range sessions {
		for _, name := range bootSimSession(l, session, mockPath) {
			failed[name] = true
		}
	}

	if len(failed) > 0 {
		return fmt.Errorf("boot simulation failed for: %s", strings.Join(slices.Sorted(maps.Keys(failed)), ", "))
	}

	return nil
}

// bootSimSession runs one session, logs a result per addon, and returns the
// names of the addons that failed.
func bootSimSession(l *logger.Logger, session bootsim.Session, mockPath string) (failed []string) {
	for _, skip := range session.Skipped {
		l.Info("[%s] %s: skipped, %s", session.Variant, skip.Addon, skip.Reason)
	}

	_, steps, err := bootsim.RunAddons(session.Targets, mockPath)
	if err != nil {
		l.Error("[%s] %v", session.Variant, err)
		for _, target := range session.Targets {
			failed = append(failed, target.Name)
		}
		return failed
	}

	byAddon := map[string][]bootsim.Step{}
	for _, step := range steps {
		byAddon[step.Addon] = append(byAddon[step.Addon], step)
	}

	for _, target := range session.Targets {
		label := fmt.Sprintf("[%s] %s (%s)", session.Variant, target.Name, target.TocPath)
		own := byAddon[target.Name]
		if slices.ContainsFunc(own, func(s bootsim.Step) bool { return !s.OK }) {
			failed = append(failed, target.Name)
			logFailedSteps(l, label, own)
			continue
		}
		l.Info("%s: PASS (%d steps)", label, len(own))
	}

	return failed
}

func logFailedSteps(l *logger.Logger, label string, steps []bootsim.Step) {
	for _, step := range steps {
		if !step.OK {
			l.Error("%s [%s] %s: %s", label, step.Phase, step.Label, step.Err)
		}
	}
}

func init() {
	rootCmd.AddCommand(bootSimCmd)

	bootSimCmd.Flags().StringArrayVarP(&bootSimTopDirs, "topDir", "t", []string{"."},
		"The top level directory of the addon; repeat for several addons, or give a release directory holding them")
	bootSimCmd.Flags().StringVarP(&bootSimMockPath, "mocks", "m", "", "Path to a Lua file that seeds real WoW API globals before simulation")
}
