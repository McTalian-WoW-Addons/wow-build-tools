package release

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"
)

var (
	issueMentionRe = regexp.MustCompile(`#([a-z0-9]+)`)
	userMentionRe  = regexp.MustCompile("`[^`]*`|\\B@([a-z0-9](?:-?[a-z0-9/]){0,38})")
)

// NotesOptions describes the release that notes are rendered for.
type NotesOptions struct {
	// Version is the version being released.
	Version string
	// PreviousTag and CurrentTag name the ends of the compare link; a first
	// release has no PreviousTag and so no link.
	PreviousTag string
	CurrentTag  string
	Repo        Repo
	// Date is the release date as YYYY-MM-DD.
	Date string
}

type noteLine struct{ scope, text string }

type commitLine struct{ scope, subject, text string }

type group struct {
	heading string
	lines   []commitLine
}

type document struct {
	notes  []noteLine
	groups []*group
}

func (d *document) group(heading string) *group {
	for _, g := range d.groups {
		if g.heading == heading {
			return g
		}
	}
	g := &group{heading: heading}
	d.groups = append(d.groups, g)
	return g
}

func (c Config) section(commitType string) (Section, bool) {
	for _, s := range c.Sections {
		if s.Type == commitType {
			return s, true
		}
	}
	return Section{}, false
}

// heading returns the group an entry is listed under, and whether it is listed
// at all: types with a section are, and so is any breaking change.
func (c Config) heading(e Entry, breaking bool) (string, bool) {
	key := strings.ToLower(e.Type)
	if revertRe.MatchString(e.Message) {
		key = "revert"
	}
	if s, ok := c.section(key); ok {
		return s.Heading, true
	}
	return e.Type, breaking
}

// linkSubject links the issues and users a description mentions, and returns
// the issue numbers it linked.
func linkSubject(repo Repo, subject string) (string, map[string]bool) {
	issues := map[string]bool{}
	subject = issueMentionRe.ReplaceAllStringFunc(subject, func(m string) string {
		issues[m[1:]] = true
		return fmt.Sprintf("[%s](%s)", m, repo.issueURL("", "", m[1:]))
	})
	subject = userMentionRe.ReplaceAllStringFunc(subject, func(m string) string {
		if m[0] != '@' || strings.Contains(m, "/") {
			return m
		}
		return fmt.Sprintf("[%s](%s)", m, repo.userURL(m[1:]))
	})
	return subject, issues
}

func closes(repo Repo, refs []reference, skip map[string]bool) string {
	var links []string
	for _, r := range refs {
		if skip[r.issue] {
			continue
		}
		label := r.repo + "#" + r.issue
		if r.owner != "" {
			label = r.owner + "/" + label
		}
		links = append(links, fmt.Sprintf("[%s](%s)", label, repo.issueURL(r.owner, r.repo, r.issue)))
	}
	if len(links) == 0 {
		return ""
	}
	return ", closes " + strings.Join(links, " ")
}

func renderLine(repo Repo, e Entry, refs []reference) commitLine {
	l := commitLine{scope: e.Scope}
	if l.scope == "*" {
		l.scope = ""
	}
	text, issues := e.Description, map[string]bool{}
	if e.Type != "" {
		text, issues = linkSubject(repo, e.Description)
		l.subject = text
	}
	var b strings.Builder
	b.WriteString("*")
	if l.scope != "" {
		fmt.Fprintf(&b, " **%s:**", l.scope)
	}
	b.WriteString(" " + text)
	if e.Hash != "" {
		fmt.Fprintf(&b, " ([%s](%s))", shortHash(e.Hash), repo.commitURL(e.Hash))
	}
	b.WriteString(closes(repo, refs, issues))
	l.text = b.String()
	return l
}

func shortHash(hash string) string {
	return hash[:min(len(hash), 7)]
}

func buildDocument(cfg Config, entries []Entry, repo Repo) document {
	var d document
	for _, e := range entries {
		f := parseFooters(e.Message)
		heading, listed := cfg.heading(e, len(f.notes) > 0)
		if !listed {
			continue
		}
		line := renderLine(repo, e, f.refs)
		for _, n := range f.notes {
			d.notes = append(d.notes, noteLine{scope: line.scope, text: n})
		}
		g := d.group(heading)
		g.lines = append(g.lines, line)
	}
	d.sort(cfg)
	return d
}

// sort orders groups as the sections are configured, with unconfigured ones
// first, and the lines of each by scope and then subject.
func (d *document) sort(cfg Config) {
	rank := func(heading string) int {
		return slices.IndexFunc(cfg.Sections, func(s Section) bool { return s.Heading == heading })
	}
	slices.SortStableFunc(d.groups, func(a, b *group) int { return rank(a.heading) - rank(b.heading) })
	c := collate.New(language.English)
	for _, g := range d.groups {
		slices.SortStableFunc(g.lines, func(a, b commitLine) int {
			return c.CompareString(a.scope+a.subject, b.scope+b.subject)
		})
	}
}

func (o NotesOptions) header() string {
	title := o.Version
	if o.PreviousTag != "" && o.CurrentTag != "" {
		title = fmt.Sprintf("[%s](%s)", o.Version, o.Repo.compareURL(o.PreviousTag, o.CurrentTag))
	}
	return fmt.Sprintf("## %s (%s)\n", title, o.Date)
}

// RenderNotes renders the markdown release notes for entries, given newest
// first, in the style of semantic-release's conventionalcommits preset.
func RenderNotes(cfg Config, entries []Entry, opts NotesOptions) string {
	d := buildDocument(cfg, entries, opts.Repo)
	var b strings.Builder
	b.WriteString(opts.header())
	if len(d.notes) > 0 {
		b.WriteString("\n### ⚠ BREAKING CHANGES\n\n")
		for _, n := range d.notes {
			b.WriteString("* ")
			if n.scope != "" {
				fmt.Fprintf(&b, "**%s:** ", n.scope)
			}
			b.WriteString(n.text + "\n")
		}
	}
	for _, g := range d.groups {
		b.WriteString("\n")
		if g.heading != "" {
			fmt.Fprintf(&b, "### %s\n\n", g.heading)
		}
		for _, l := range g.lines {
			b.WriteString(l.text + "\n")
		}
	}
	return b.String()
}
