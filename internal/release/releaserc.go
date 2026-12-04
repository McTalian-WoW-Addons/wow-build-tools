package release

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/McTalian/wow-build-tools/internal/commitlint"
)

// Finding is a semantic-release setting that Config cannot express, or that
// the engine would treat differently.
type Finding struct {
	Setting string
	Reason  string
}

func (f Finding) String() string { return f.Setting + ": " + f.Reason }

const (
	pluginAnalyzer = "@semantic-release/commit-analyzer"
	pluginNotes    = "@semantic-release/release-notes-generator"
	pluginGit      = "@semantic-release/git"
	pluginGitHub   = "@semantic-release/github"
	pluginNPM      = "@semantic-release/npm"
)

// semantic-release's defaults for settings a configuration leaves out.
const (
	defaultPlugins  = `["` + pluginAnalyzer + `","` + pluginNotes + `","` + pluginNPM + `","` + pluginGitHub + `"]`
	defaultBranches = `["+([0-9])?(.{+([0-9]),x}).x","master","main","next","next-major",` +
		`{"name":"beta","prerelease":true},{"name":"alpha","prerelease":true}]`
)

// releasercNames are the configuration files ReadReleaserc understands.
var releasercNames = []string{".releaserc", ".releaserc.json"}

// searchPlaces lists where semantic-release looks for its configuration, in
// order of precedence; the first one found is the only one it reads.
var searchPlaces = buildSearchPlaces()

func buildSearchPlaces() []string {
	places := []string{"package.json"}
	for _, prefix := range []string{".releaserc", ".config/releaserc"} {
		for _, ext := range []string{"", ".json", ".yaml", ".yml", ".js", ".ts", ".cjs", ".mjs"} {
			places = append(places, prefix+ext)
		}
	}
	for _, ext := range []string{".js", ".ts", ".cjs", ".mjs"} {
		places = append(places, "release.config"+ext)
	}
	return places
}

// FindReleaserc returns the path of the semantic-release configuration in dir,
// with a finding for each other configuration that semantic-release ignores in
// its favor. It errors when the configuration in effect is in a form that
// cannot be read.
func FindReleaserc(dir string) (string, []Finding, error) {
	var found []string
	for _, name := range searchPlaces {
		ok, err := holdsReleaseConfig(dir, name)
		if err != nil {
			return "", nil, err
		}
		if ok {
			found = append(found, name)
		}
	}
	if len(found) == 0 {
		return "", nil, fmt.Errorf("no semantic-release configuration found in %s", dir)
	}
	if !slices.Contains(releasercNames, found[0]) {
		return "", nil, fmt.Errorf("semantic-release reads %s in %s, which is not supported: only %s in JSON form are read",
			found[0], dir, strings.Join(releasercNames, " and "))
	}
	var findings []Finding
	for _, name := range found[1:] {
		findings = append(findings, Finding{name, "ignored: semantic-release only reads " + found[0]})
	}
	return filepath.Join(dir, filepath.FromSlash(found[0])), findings, nil
}

// holdsReleaseConfig reports whether dir/name exists and, for package.json,
// has a "release" key.
func holdsReleaseConfig(dir, name string) (bool, error) {
	data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if name != "package.json" {
		return true, nil
	}
	var pkg object
	if err := json.Unmarshal(data, &pkg); err != nil {
		return false, fmt.Errorf("parsing package.json in %s: %w", dir, err)
	}
	_, ok := pkg.take("release")
	return ok, nil
}

// object is a JSON object whose keys are removed as they are mapped, so that
// whatever remains can be reported.
type object map[string]json.RawMessage

// take removes and returns a key. As in semantic-release, null means unset.
func (o object) take(key string) (json.RawMessage, bool) {
	raw, ok := o[key]
	delete(o, key)
	return raw, ok && string(raw) != "null"
}

// decode takes a key into v, leaving v alone when the key is unset.
func (o object) decode(key string, v any) (bool, error) {
	raw, ok := o.take(key)
	if !ok {
		return false, nil
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return false, fmt.Errorf("%s: %w", key, err)
	}
	return true, nil
}

// reader accumulates the Config and findings for one configuration file.
type reader struct {
	cfg      Config
	findings []Finding
	// global holds the top-level options that plugins inherit.
	global object
}

func (r *reader) report(setting, format string, args ...any) {
	r.findings = append(r.findings, Finding{setting, fmt.Sprintf(format, args...)})
}

// leftovers reports every key of o that nothing took.
func (r *reader) leftovers(prefix string, o object, reason string) {
	keys := make([]string, 0, len(o))
	for k := range o {
		if _, set := o.take(k); set {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		r.report(prefix+k, "%s", reason)
	}
}

// ReadReleaserc reads a semantic-release configuration in JSON form and
// returns the equivalent Config, along with everything it could not map.
func ReadReleaserc(path string) (Config, []Finding, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, nil, err
	}
	cfg, findings, err := parseReleaserc(data)
	if err != nil {
		return Config{}, nil, fmt.Errorf("reading %s: %w", path, err)
	}
	return cfg, findings, nil
}

func parseReleaserc(data []byte) (Config, []Finding, error) {
	var top object
	if err := json.Unmarshal(data, &top); err != nil {
		return Config{}, nil, fmt.Errorf("not a JSON object (YAML is not supported): %w", err)
	}
	// semantic-release has no list of allowed commit types, so Types keeps the
	// default.
	cfg := Config{Source: SourceCommits, Preset: PresetConventionalCommits, Types: commitlint.DefaultTypes()}
	r := &reader{cfg: cfg, global: object{}}
	for _, key := range []string{"preset", "presetConfig", "releaseRules"} {
		if raw, ok := top.take(key); ok {
			r.global[key] = raw
		}
	}
	if err := r.branches(top); err != nil {
		return Config{}, nil, err
	}
	if err := r.plugins(top); err != nil {
		return Config{}, nil, err
	}
	r.leftovers("", top, "unsupported top-level option")
	return r.cfg, r.findings, nil
}

func (r *reader) branches(top object) error {
	raw, ok := top.take("branches")
	if !ok {
		raw = json.RawMessage(defaultBranches)
	}
	for i, item := range castArray(raw) {
		if err := r.branch(fmt.Sprintf("branches[%d]", i), item); err != nil {
			return err
		}
	}
	return nil
}

func (r *reader) branch(setting string, raw json.RawMessage) error {
	var name string
	if json.Unmarshal(raw, &name) != nil {
		var o object
		if err := json.Unmarshal(raw, &o); err != nil {
			return fmt.Errorf("%s: want a string or an object: %w", setting, err)
		}
		if _, err := o.decode("name", &name); err != nil {
			return fmt.Errorf("%s.%w", setting, err)
		}
		if len(o) > 0 || name == "" {
			// Releasing from such a branch as if it were plain would publish
			// the wrong version or channel, so it is left out.
			r.report(setting, "branch %q left out: prerelease, channel and range branches are not supported", name)
			return nil
		}
	}
	r.cfg.Branches = append(r.cfg.Branches, name)
	if name != "main" && name != "master" {
		r.report(setting, "%q is kept, but only releases from the default branch are supported", name)
	}
	return nil
}

// castArray returns the elements of a JSON array, or raw as the only element.
func castArray(raw json.RawMessage) []json.RawMessage {
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) != nil {
		return []json.RawMessage{raw}
	}
	return items
}
