package release

import "github.com/McTalian/wow-build-tools/internal/commitlint"

// Source names what decides the bump and the release notes.
type Source string

// SourceCommits derives the release from conventional-commit messages.
const SourceCommits Source = "commits"

// PresetConventionalCommits is the only commit convention the engine follows.
const PresetConventionalCommits = "conventionalcommits"

// Section is the release-notes heading for a commit type.
type Section struct {
	Type    string `yaml:"type"`
	Heading string `yaml:"heading"`
}

// GitConfig describes the commit that records a release in the repository.
type GitConfig struct {
	// Assets lists the files, or globs, included in the release commit.
	Assets []string `yaml:"assets"`
	// Message is the release commit message template, in semantic-release
	// syntax such as ${nextRelease.version}.
	Message string `yaml:"message"`
}

// Asset is a file attached to a GitHub release.
type Asset struct {
	// Path is a file path or glob.
	Path  string `yaml:"path"`
	Name  string `yaml:"name,omitempty"`
	Label string `yaml:"label,omitempty"`
}

// GitHubConfig describes the GitHub release.
type GitHubConfig struct {
	Assets []Asset `yaml:"assets,omitempty"`
	// SuccessComment is the comment on released pull requests and issues; nil
	// means the default one.
	SuccessComment *SuccessComment `yaml:"successComment,omitempty"`
	// ReleasedLabels are added to released pull requests and issues; nil means
	// "released", and an empty list none.
	ReleasedLabels *[]string `yaml:"releasedLabels,omitempty"`
	// Draft creates the release as a draft. Finalize publishes it, once its
	// assets are attached, and does what follows a release.
	Draft bool `yaml:"draft,omitempty"`
}

// Config describes how a repository is released.
type Config struct {
	Source Source `yaml:"source"`
	// Preset names the commit convention.
	Preset string `yaml:"preset"`
	// Rules maps a commit type to the bump it triggers (major, minor or
	// patch). Breaking changes are always major, whatever their type.
	Rules map[string]string `yaml:"rules"`
	// Sections lists the release-notes headings, in the order they appear.
	Sections []Section `yaml:"sections"`
	// Branches lists the release branches. Only publishing reads it, and just
	// one plain name among them is released from.
	Branches []string `yaml:"branches"`
	// Git is nil when releases are not committed back to the repository.
	Git *GitConfig `yaml:"git,omitempty"`
	// GitHub is nil when no GitHub release is created.
	GitHub *GitHubConfig `yaml:"github,omitempty"`
	// Types lists the commit types that pull request titles and commits may
	// use.
	Types []string `yaml:"types"`
}

// DraftReleases reports whether releases stay drafts until they are finalized.
func (c Config) DraftReleases() bool { return c.GitHub != nil && c.GitHub.Draft }

// DraftsOptedIn reports whether the release config in dir asks for draft
// releases. An unreadable config does not.
func DraftsOptedIn(dir string) bool {
	cfg, err := LoadConfig(dir)
	return err == nil && cfg.DraftReleases()
}

// DefaultConfig is the shared addon rules: the conventionalcommits preset bumps
// plus the locale and toc release rules, as in the .releaserc.json that v1
// shared with addons. Each call returns a new value that the caller may modify.
func DefaultConfig() Config {
	return Config{
		Source: SourceCommits,
		Preset: PresetConventionalCommits,
		Rules: map[string]string{
			"feat":   "minor",
			"fix":    "patch",
			"perf":   "patch",
			"locale": "patch",
			"toc":    "patch",
		},
		Sections: []Section{
			{Type: "feat", Heading: "✨ Features"},
			{Type: "fix", Heading: "🪲 Bug Fixes"},
			{Type: "perf", Heading: "⚡ Performance"},
			{Type: "locale", Heading: "🌏 i18n Translations"},
			{Type: "toc", Heading: "📋 TOC Version Changes"},
		},
		Branches: []string{"+([0-9])?(.{+([0-9]),x}).x", "main"},
		GitHub:   &GitHubConfig{},
		Types:    commitlint.DefaultTypes(),
	}
}
