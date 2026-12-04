package release

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const revertsBody = "\n\nThis reverts commit 0123456789abcdef."

// revertConfigs returns the default config with and without a "revert" rule,
// which must not matter.
func revertConfigs() map[string]Config {
	with, without := DefaultConfig(), DefaultConfig()
	with.Rules["revert"] = "patch"
	delete(without.Rules, "revert")
	return map[string]Config{"with a revert rule": with, "without a revert rule": without}
}

// The expected bumps are those of semantic-release's commit analyzer.
var revertCases = []struct{ name, msg, want string }{
	{"revert header and body", "revert: feat: shipped" + revertsBody, "patch"},
	{"git's own revert", `Revert "feat: shipped"` + revertsBody, "patch"},
	{"revert type without the body", "revert: x", ""},
	{"scoped revert is not detected", "revert(scope): x" + revertsBody, ""},
}

func TestBumpFromReverts(t *testing.T) {
	for config, cfg := range revertConfigs() {
		for _, c := range revertCases {
			assert.Equal(t, c.want, BumpFromMessages(cfg, []string{c.msg}), "%s, %s", c.name, config)
		}
		assert.Equal(t, "major", BumpFromMessages(cfg, []string{"revert: x\n\nThis reverts commit abc.\n\nBREAKING CHANGE: y"}), config)
		assert.Equal(t, "minor", BumpFromMessages(cfg, []string{"revert: x" + revertsBody, "feat: y"}), config)
	}
}

// A revert of a commit from an earlier release is planned the same way by the
// range planner and by the strategy behind "locale resolve --bump auto".
func TestRevertPlansAgree(t *testing.T) {
	for _, c := range revertCases {
		g := newTestGit(t)
		g.commit("feat: shipped")
		g.run("tag", "v1.0.0")
		g.commit(c.msg)

		for config, cfg := range revertConfigs() {
			ranged, err := PlanRange(cfg, g.dir, "", "")
			require.NoError(t, err)
			planned, err := CommitStrategy{Config: cfg}.Plan(g.dir, "v1.0.0")
			require.NoError(t, err)

			assert.Equal(t, c.want, ranged.Bump, "%s, %s", c.name, config)
			assert.Equal(t, c.want, planned.Bump, "%s, %s", c.name, config)
		}
	}
}
