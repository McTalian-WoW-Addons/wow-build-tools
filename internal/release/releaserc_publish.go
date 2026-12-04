package release

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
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
	if err := r.announcements(gh, opts); err != nil {
		return err
	}
	r.cfg.GitHub = gh
	r.leftovers(pluginGitHub+".", opts, "unsupported option")
	return nil
}

// defaultReleasedLabelTemplate is the releasedLabels default of
// @semantic-release/github, which is "released" outside channels.
const defaultReleasedLabelTemplate = "released<%= nextRelease.channel ? ` on @${nextRelease.channel}` : \"\" %>"

// announcements maps what @semantic-release/github does after a release.
func (r *reader) announcements(gh *GitHubConfig, opts object) error {
	off, err := r.successComment(gh, opts)
	if err != nil {
		return err
	}
	if err := r.releasedLabels(gh, opts); err != nil {
		return err
	}
	if off != "" {
		gh.SuccessComment = &SuccessComment{Disabled: true}
		gh.ReleasedLabels = &[]string{}
		r.report(pluginGitHub+"."+off, "false also stops the plugin labelling, so releasedLabels is [] too")
	}
	return nil
}

// successComment maps the successComment template. It returns the name of the
// option that turns commenting off, if one does.
func (r *reader) successComment(gh *GitHubConfig, opts object) (string, error) {
	if string(opts["successCommentCondition"]) == "false" {
		opts.take("successCommentCondition")
		opts.take("successComment")
		return "successCommentCondition", nil
	}
	raw, ok := opts.take("successComment")
	if !ok {
		return "", nil
	}
	if string(raw) == "false" {
		return "successComment", nil
	}
	var template string
	if err := json.Unmarshal(raw, &template); err != nil {
		return "", fmt.Errorf("successComment: %w", err)
	}
	// As in the plugin, an empty template means the default comment.
	if strings.TrimSpace(template) == "" {
		return "", nil
	}
	if err := checkSuccessComment(template); err != nil {
		r.report(pluginGitHub+".successComment", "not mapped, so the default comment is used: %v", err)
		return "", nil
	}
	gh.SuccessComment = &SuccessComment{Template: template}
	return "", nil
}

func (r *reader) releasedLabels(gh *GitHubConfig, opts object) error {
	raw, ok := opts.take("releasedLabels")
	if !ok {
		return nil
	}
	labels := []string{}
	items := castArray(raw)
	if string(raw) == "false" {
		items = nil
	}
	for i, item := range items {
		var name string
		if err := json.Unmarshal(item, &name); err != nil {
			return fmt.Errorf("releasedLabels[%d]: %w", i, err)
		}
		if name == defaultReleasedLabelTemplate {
			name = defaultReleasedLabel
		}
		if err := checkLabel(name); err != nil {
			r.report(fmt.Sprintf("%s.releasedLabels[%d]", pluginGitHub, i), "label left out: %v", err)
			continue
		}
		labels = append(labels, name)
	}
	if !slices.Equal(labels, []string{defaultReleasedLabel}) {
		gh.ReleasedLabels = &labels
	}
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
