package release

import (
	"regexp"
	"strings"
)

// This file reads breaking-change notes and issue references out of a commit
// message the way semantic-release's notes generator does
// (conventional-commits-parser 6 with the conventionalcommits preset), so that
// rendered notes match the ones it publishes.

var (
	noteRe = regexp.MustCompile(`(?i)^[\s|*]*(?:BREAKING CHANGE|BREAKING-CHANGE)[:\s]+(.*)`)
	// actionRe finds a closing keyword followed by what it applies to; the
	// longer spellings come first so that they win.
	actionRe     = regexp.MustCompile(`(?i)(?:closes|closed|close|fixes|fixed|fix|resolves|resolved|resolve)\s+`)
	actionWordRe = regexp.MustCompile(`(?i)close|fix|resolve`)
	referenceRe  = regexp.MustCompile(`([\w\-./]*)#([\w-]+)`)
	urlRe        = regexp.MustCompile(`\bhttps?://(?:www\.)?[-a-zA-Z0-9@:%_+.~#?&/=]+\b`)
	breakingHdr  = regexp.MustCompile(`^\w*(?:\(.*\))?!: (.*)$`)
	wordEndRe    = regexp.MustCompile(`\w$`)
)

// reference is a mention of an issue or pull request.
type reference struct {
	// owner and repo are empty for the repository being released.
	owner, repo, issue string
	// key identifies repeats of the same mention.
	key string
	// closes is set when a closing keyword applies to the reference directly.
	closes bool
}

type footers struct {
	notes []string
	refs  []reference
	seen  map[string]bool
}

func (f *footers) add(refs []reference) {
	for _, r := range refs {
		if !f.seen[r.key] {
			f.seen[r.key] = true
			f.refs = append(f.refs, r)
		}
	}
}

// refsFollow reports whether the character after a reference lets it count.
func refsFollow(s string, end int) bool {
	return end == len(s) || strings.ContainsRune(" \t\r\f\v,;)]", rune(s[end]))
}

// sentenceReferences reads the references of a sentence. direct is set when it
// follows a closing keyword that is a word of its own.
func sentenceReferences(sentence, action string, direct bool) []reference {
	if urlRe.MatchString(sentence) {
		return nil
	}
	var refs []reference
	last := 0
	for _, m := range referenceRe.FindAllStringSubmatchIndex(sentence, -1) {
		if !refsFollow(sentence, m[1]) {
			continue
		}
		r := reference{repo: sentence[m[2]:m[3]], issue: sentence[m[4]:m[5]]}
		if owner, repo, ok := strings.Cut(r.repo, "/"); ok {
			r.owner, r.repo = owner, repo
		}
		r.key = strings.ToLower(action + " " + sentence[last:m[1]])
		direct = direct && listSeparatorRe.MatchString(sentence[last:m[0]])
		r.closes = direct
		last = m[1]
		refs = append(refs, r)
	}
	return refs
}

// lineReferences returns the references on one line. When the line uses closing
// keywords only what follows them counts; otherwise the whole line does.
func lineReferences(line string) []reference {
	loc := actionRe.FindStringIndex(line)
	if loc == nil {
		return sentenceReferences(line, "", false)
	}
	var refs []reference
	for loc != nil {
		action := strings.TrimSpace(line[loc[0]:loc[1]])
		start, end := loc[1], len(line)
		if next := actionWordRe.FindStringIndex(line[start:]); next != nil {
			end = start + next[0]
		}
		refs = append(refs, sentenceReferences(line[start:end], action, startsWord(line, loc[0]))...)
		if loc = actionRe.FindStringIndex(line[end:]); loc != nil {
			loc = []int{loc[0] + end, loc[1] + end}
		}
	}
	return refs
}

// startsWord reports whether the text at i does not continue a word.
func startsWord(s string, i int) bool {
	return i == 0 || !wordEndRe.MatchString(s[:i])
}

// readNote consumes a note starting at lines[i] and returns the index after it.
// A note runs until the next note or the first line holding a reference; like
// the upstream parser, the line after such a reference never starts a note.
func (f *footers) readNote(lines []string, i int, first string) int {
	text := []string{first}
	for i++; i < len(lines); i++ {
		if noteRe.MatchString(lines[i]) {
			break
		}
		if refs := lineReferences(lines[i]); len(refs) > 0 {
			f.add(refs)
			if i++; i < len(lines) {
				f.add(lineReferences(lines[i]))
				i++
			}
			break
		}
		text = append(text, lines[i])
	}
	f.notes = append(f.notes, strings.Trim(strings.Join(text, "\n"), "\r\n"))
	return i
}

// parseFooters returns the breaking-change notes and references of a message.
func parseFooters(message string) footers {
	f := footers{seen: map[string]bool{}}
	lines := strings.Split(strings.ReplaceAll(strings.Trim(message, "\r\n"), "\r\n", "\n"), "\n")
	f.add(lineReferences(lines[0]))
	for i := 1; i < len(lines); {
		if m := noteRe.FindStringSubmatch(lines[i]); m != nil {
			i = f.readNote(lines, i, m[1])
			continue
		}
		f.add(lineReferences(lines[i]))
		i++
	}
	// A "!" header is its own note unless a footer says more.
	if m := breakingHdr.FindStringSubmatch(lines[0]); m != nil && len(f.notes) == 0 {
		f.notes = []string{m[1]}
	}
	return f
}
