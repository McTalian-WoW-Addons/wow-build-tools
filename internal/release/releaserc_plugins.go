package release

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// plugins maps the plugin list. Plugins are handled in a fixed order, so the
// result does not depend on how the list is arranged.
func (r *reader) plugins(top object) error {
	raw, ok := top.take("plugins")
	if !ok {
		raw = json.RawMessage(defaultPlugins)
	}
	known := map[string]object{}
	for i, item := range castArray(raw) {
		setting := fmt.Sprintf("plugins[%d]", i)
		name, opts, err := parsePlugin(item)
		if err != nil {
			return fmt.Errorf("%s: %w", setting, err)
		}
		r.collect(known, setting, name, opts)
	}
	// semantic-release runs the commit analyzer even when it is not listed.
	analyzer := known[pluginAnalyzer]
	if analyzer == nil {
		analyzer = object{}
	}
	if err := r.analyzer(analyzer); err != nil {
		return fmt.Errorf("%s: %w", pluginAnalyzer, err)
	}
	return r.optionalPlugins(known)
}

func (r *reader) collect(known map[string]object, setting, name string, opts object) {
	switch name {
	case pluginAnalyzer, pluginNotes, pluginGit, pluginGitHub:
		if known[name] != nil {
			r.report(setting, "%s is listed more than once; only the first entry is mapped", name)
			return
		}
		known[name] = opts
	case "":
		r.report(setting, "inline plugin definitions are not supported")
	default:
		r.report(setting, "unknown plugin %s: nothing it does will happen", name)
	}
}

func (r *reader) optionalPlugins(known map[string]object) error {
	handlers := []struct {
		name  string
		apply func(object) error
	}{
		{pluginNotes, r.notes},
		{pluginGit, r.git},
		{pluginGitHub, r.github},
	}
	for _, h := range handlers {
		opts := known[h.name]
		if opts == nil {
			continue
		}
		if err := h.apply(opts); err != nil {
			return fmt.Errorf("%s: %w", h.name, err)
		}
	}
	if known[pluginNotes] == nil {
		r.report(pluginNotes, "not configured, so no release-notes sections are set")
		if _, ok := r.global["presetConfig"]; ok {
			r.report("presetConfig", "not mapped without the release-notes generator")
		}
	}
	return nil
}

// parsePlugin reads any of the forms of a plugin list entry: "name",
// ["name", {options}] or {"path": "name", options...}. The name is empty for
// an inline definition.
func parsePlugin(raw json.RawMessage) (string, object, error) {
	var name string
	if json.Unmarshal(raw, &name) == nil {
		return name, object{}, nil
	}
	var o object
	if json.Unmarshal(raw, &o) == nil {
		return pluginPath(o), o, nil
	}
	var tuple []json.RawMessage
	if err := json.Unmarshal(raw, &tuple); err != nil || len(tuple) < 1 || len(tuple) > 2 {
		return "", nil, fmt.Errorf("invalid plugin entry %s", raw)
	}
	opts := object{}
	if len(tuple) == 2 {
		if err := json.Unmarshal(tuple[1], &opts); err != nil {
			return "", nil, fmt.Errorf("invalid plugin options: %w", err)
		}
	}
	if opts == nil { // null options
		opts = object{}
	}
	name, err := tupleName(tuple[0])
	return name, opts, err
}

// tupleName reads the first element of a ["name", {options}] entry.
func tupleName(raw json.RawMessage) (string, error) {
	var name string
	if json.Unmarshal(raw, &name) == nil {
		return name, nil
	}
	var def object
	if err := json.Unmarshal(raw, &def); err != nil {
		return "", fmt.Errorf("invalid plugin name %s", raw)
	}
	return pluginPath(def), nil
}

func pluginPath(o object) string {
	var path string
	if _, err := o.decode("path", &path); err != nil {
		return ""
	}
	return path
}

// inherit adds to opts the top-level options that it does not override.
func (r *reader) inherit(opts object, keys ...string) {
	for _, k := range keys {
		if raw, set := opts[k]; set && string(raw) != "null" {
			continue
		}
		if raw, ok := r.global[k]; ok {
			opts[k] = raw
		}
	}
}

// preset reports a preset other than conventionalcommits. An unset preset
// means angular to semantic-release.
func (r *reader) preset(plugin string, opts object) error {
	preset := "angular"
	if _, err := opts.decode("preset", &preset); err != nil {
		return err
	}
	if !strings.EqualFold(preset, PresetConventionalCommits) {
		r.report(plugin+".preset", "preset %q is not supported; %s is used instead", preset, PresetConventionalCommits)
	}
	return nil
}

type releaseRules map[string]string

// presetRules are the bumps of the conventionalcommits preset. Breaking
// changes are always major, so they need no rule. A "revert:" header releases
// nothing: semantic-release's revert rule matches git's "This reverts commit"
// messages, not a commit type.
var presetRules = releaseRules{"feat": "minor", "fix": "patch", "perf": "patch"}

func (r *reader) analyzer(opts object) error {
	// The preset's bumps do not depend on presetConfig, so it is not mapped.
	if _, own := opts.take("presetConfig"); own {
		r.report(pluginAnalyzer+".presetConfig", "unsupported option")
	}
	r.inherit(opts, "preset", "releaseRules")
	if err := r.preset(pluginAnalyzer, opts); err != nil {
		return err
	}
	r.cfg.Rules = maps.Clone(presetRules)
	if raw, ok := opts.take("releaseRules"); ok {
		if err := r.releaseRules(raw); err != nil {
			return err
		}
	}
	r.leftovers(pluginAnalyzer+".", opts, "unsupported option")
	return nil
}

// releaseRules applies custom rules over the preset's. As in semantic-release,
// a custom rule for a type replaces the preset's, and the highest of several
// custom rules for one type wins.
//
// Breaking changes deliberately differ: the engine always releases them as
// major, whatever their type's rule says, while in semantic-release a matching
// custom rule also replaces the preset's breaking-change rule. This is intended,
// so it is not reported.
func (r *reader) releaseRules(raw json.RawMessage) error {
	var rules []object
	if err := json.Unmarshal(raw, &rules); err != nil {
		r.report(pluginAnalyzer+".releaseRules", "only an inline list of rules is supported")
		return nil
	}
	custom := releaseRules{}
	for i, rule := range rules {
		typ, level, reason := parseRule(rule)
		if typ == "revert" {
			reason = `the engine ignores the "revert" type and releases a detected revert (a "This reverts commit" line) as at least a patch`
		}
		if reason != "" {
			r.report(fmt.Sprintf("%s.releaseRules[%d]", pluginAnalyzer, i), "rule left out: %s", reason)
			continue
		}
		if old, seen := custom[typ]; !seen || bumpPrecedences[level] > bumpPrecedences[old] {
			custom[typ] = level
		}
	}
	for _, typ := range slices.Sorted(maps.Keys(custom)) {
		r.applyRule(typ, custom[typ])
	}
	return nil
}

// applyRule sets the bump of a type; an empty level stops it releasing.
func (r *reader) applyRule(typ, level string) {
	if level == "" {
		delete(r.cfg.Rules, typ)
		return
	}
	r.cfg.Rules[typ] = level
	r.allowType(typ)
}

// allowType adds a type that releases to the allowed commit types, which a
// config requires of every type with a rule.
func (r *reader) allowType(typ string) {
	if !slices.Contains(r.cfg.Types, typ) {
		r.cfg.Types = append(r.cfg.Types, typ)
		r.report(pluginAnalyzer+".releaseRules", "type %q has a release rule, so it is added to types, the allowed commit types", typ)
	}
}

// parseRule reads a rule that only matches on type. The level is empty for a
// rule that stops the type releasing; reason is set when the rule cannot be
// expressed.
func parseRule(rule object) (typ, level, reason string) {
	raw := string(rule["release"])
	delete(rule, "release")
	if raw != "false" && raw != "null" {
		if json.Unmarshal([]byte(raw), &level) != nil || bumpPrecedences[level] == 0 {
			return "", "", fmt.Sprintf("release %s is not major, minor, patch or false", orMissing(raw))
		}
	}
	if _, err := rule.decode("type", &typ); err != nil || typ == "" {
		return "", "", "only rules that match on a type are supported"
	}
	if len(rule) > 0 {
		return "", "", fmt.Sprintf("matching on %s is not supported", strings.Join(slices.Sorted(maps.Keys(rule)), ", "))
	}
	if strings.ContainsAny(typ, "*?[]{}()|!+@") {
		return "", "", fmt.Sprintf("glob type %q is not supported", typ)
	}
	return typ, level, ""
}

func orMissing(raw string) string {
	if raw == "" {
		return "(missing)"
	}
	return raw
}

// presetTypes are the sections the conventionalcommits preset shows when no
// types are configured.
const presetTypes = `[{"type":"feat","section":"Features"},{"type":"feature","section":"Features"},` +
	`{"type":"fix","section":"Bug Fixes"},{"type":"perf","section":"Performance Improvements"},` +
	`{"type":"revert","section":"Reverts"}]`

func (r *reader) notes(opts object) error {
	r.inherit(opts, "preset", "presetConfig")
	// releaseRules only concerns the analyzer.
	opts.take("releaseRules")
	if err := r.preset(pluginNotes, opts); err != nil {
		return err
	}
	presetConfig := object{}
	if _, err := opts.decode("presetConfig", &presetConfig); err != nil {
		return err
	}
	types, ok := presetConfig.take("types")
	if !ok {
		types = json.RawMessage(presetTypes)
	}
	if err := r.sections(types); err != nil {
		return err
	}
	r.leftovers(pluginNotes+".presetConfig.", presetConfig, "unsupported option")
	r.leftovers(pluginNotes+".", opts, "unsupported option")
	return nil
}

// sections maps presetConfig.types. Hidden types are simply not listed.
func (r *reader) sections(raw json.RawMessage) error {
	var types []object
	if err := json.Unmarshal(raw, &types); err != nil {
		return fmt.Errorf("presetConfig.types: %w", err)
	}
	seen := map[string]bool{}
	for i, t := range types {
		setting := fmt.Sprintf("%s.presetConfig.types[%d]", pluginNotes, i)
		var s Section
		var hidden bool
		for key, v := range map[string]any{"type": &s.Type, "section": &s.Heading, "hidden": &hidden} {
			if _, err := t.decode(key, v); err != nil {
				return fmt.Errorf("presetConfig.types[%d].%w", i, err)
			}
		}
		if len(t) > 0 {
			r.report(setting, "entry for %q left out: %s is not supported", s.Type, strings.Join(slices.Sorted(maps.Keys(t)), ", "))
			continue
		}
		// The preset uses the first entry that matches a type.
		first := !seen[s.Type]
		seen[s.Type] = true
		if !first || hidden {
			continue
		}
		if s.Type == "" || s.Heading == "" {
			r.report(setting, "entry left out: it needs both a type and a section")
			continue
		}
		r.cfg.Sections = append(r.cfg.Sections, s)
	}
	return nil
}
