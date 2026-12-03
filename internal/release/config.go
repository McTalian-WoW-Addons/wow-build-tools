package release

// Source names what decides the bump and the release notes.
type Source string

// SourceCommits derives the release from conventional-commit messages.
const SourceCommits Source = "commits"

// Section is the release-notes heading for a commit type.
type Section struct {
	Type    string
	Heading string
}

// Config describes how a repository is released.
type Config struct {
	Source Source
	// Rules maps a commit type to the bump it triggers (major, minor or
	// patch). Breaking changes are always major, whatever their type.
	Rules map[string]string
	// Sections lists the release-notes headings, in the order they appear.
	Sections []Section
	// Branches lists the release branches. It is stored only: nothing reads it
	// yet, and just the default branch is supported.
	Branches []string
}

// DefaultConfig mirrors .releaserc.json (conventionalcommits preset bumps plus
// the locale and toc release rules); tests keep the two in step. Each call
// returns a new value that the caller may modify. The file mirrored is the
// shared addon .releaserc.json, not wow-build-tools' own .releaserc.
func DefaultConfig() Config {
	return Config{
		Source: SourceCommits,
		Rules: map[string]string{
			"feat":   "minor",
			"fix":    "patch",
			"perf":   "patch",
			"revert": "patch",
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
	}
}
