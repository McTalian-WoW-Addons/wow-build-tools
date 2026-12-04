package release

import (
	"encoding/json"
	"fmt"
	"slices"
)

const defaultGitMessage = "chore(release): ${nextRelease.version} [skip ci]\n\n${nextRelease.notes}"

// defaultGitAssets are the files @semantic-release/git commits when assets is
// unset.
var defaultGitAssets = []string{"CHANGELOG.md", "package.json", "package-lock.json", "npm-shrinkwrap.json"}

func (r *reader) git(opts object) error {
	git := &GitConfig{Message: defaultGitMessage}
	if _, err := opts.decode("message", &git.Message); err != nil {
		return err
	}
	raw, ok := opts.take("assets")
	switch {
	case !ok:
		git.Assets = slices.Clone(defaultGitAssets)
	case string(raw) != "false":
		for i, item := range castArray(raw) {
			if a, ok := r.asset(fmt.Sprintf("%s.assets[%d]", pluginGit, i), item); ok {
				git.Assets = append(git.Assets, a.Path)
				if a.Name != "" || a.Label != "" {
					r.report(fmt.Sprintf("%s.assets[%d]", pluginGit, i), "only the path of an asset is used")
				}
			}
		}
	}
	r.cfg.Git = git
	r.leftovers(pluginGit+".", opts, "unsupported option")
	return nil
}

func (r *reader) github(opts object) error {
	gh := &GitHubConfig{}
	if raw, ok := opts.take("assets"); ok && string(raw) != "false" {
		for i, item := range castArray(raw) {
			if a, ok := r.asset(fmt.Sprintf("%s.assets[%d]", pluginGitHub, i), item); ok {
				gh.Assets = append(gh.Assets, a)
			}
		}
	}
	r.cfg.GitHub = gh
	r.leftovers(pluginGitHub+".", opts, "unsupported option")
	return nil
}

// asset reads an asset given as a path or as an object with a path. Other
// forms, such as a list of globs, are reported.
func (r *reader) asset(setting string, raw json.RawMessage) (Asset, bool) {
	var a Asset
	if json.Unmarshal(raw, &a.Path) != nil {
		var o object
		if json.Unmarshal(raw, &o) != nil {
			r.report(setting, "asset left out: only a path or an object with a path is supported")
			return Asset{}, false
		}
		for key, v := range map[string]any{"path": &a.Path, "name": &a.Name, "label": &a.Label} {
			if _, err := o.decode(key, v); err != nil {
				r.report(setting, "asset left out: %s must be a string", key)
				return Asset{}, false
			}
		}
		r.leftovers(setting+".", o, "unsupported option")
	}
	if a.Path == "" {
		r.report(setting, "asset left out: it has no path")
		return Asset{}, false
	}
	return a, true
}
