package release

import (
	"errors"
	"fmt"
	"strings"

	"go.yaml.in/yaml/v3"
)

// defaultReleasedLabel marks released pull requests and issues, as
// @semantic-release/github does.
const defaultReleasedLabel = "released"

// defaultSuccessComment is the comment of @semantic-release/github, whose
// wording differs between pull requests and issues.
const defaultSuccessComment = ":tada: This %s in version ${nextRelease.version} :tada:\n\n" +
	"The release is available on [GitHub release](${release.url})"

// SuccessComment is the github.successComment setting: false for no comment,
// true for the default one, or a template.
type SuccessComment struct {
	Disabled bool
	// Template is empty for the default comment.
	Template string
}

// UnmarshalYAML implements yaml.Unmarshaler.
func (c *SuccessComment) UnmarshalYAML(node *yaml.Node) error {
	switch node.ShortTag() {
	case "!!bool":
		var on bool
		err := node.Decode(&on)
		*c = SuccessComment{Disabled: !on}
		return err
	case "!!str":
		if strings.TrimSpace(node.Value) == "" {
			return errors.New("github.successComment: the template is empty; use false for no comment")
		}
		*c = SuccessComment{Template: node.Value}
		return nil
	}
	return fmt.Errorf("line %d: github.successComment: want true, false or a template", node.Line)
}

// MarshalYAML implements yaml.Marshaler.
func (c SuccessComment) MarshalYAML() (any, error) {
	if c.Disabled || c.Template == "" {
		return !c.Disabled, nil
	}
	return c.Template, nil
}

// commentValues are the successComment placeholders that can be filled in.
type commentValues struct {
	version, tag, previousTag, branch, url string
	number                                 int
}

func (v commentValues) placeholders() map[string]string {
	return map[string]string{
		versionPlaceholder:       v.version,
		"${nextRelease.gitTag}":  v.tag,
		"${lastRelease.version}": strings.TrimPrefix(v.previousTag, "v"),
		"${lastRelease.gitTag}":  v.previousTag,
		"${branch}":              v.branch,
		"${release.url}":         v.url,
		"${issue.number}":        fmt.Sprint(v.number),
	}
}

// checkTemplate rejects a template that could not be filled in as written.
func checkTemplate(setting, template string, known map[string]string) error {
	if strings.Contains(template, "<%") {
		return fmt.Errorf("%s: only ${...} placeholders are supported", setting)
	}
	for _, ph := range placeholderRe.FindAllString(template, -1) {
		if _, ok := known[ph]; !ok {
			return fmt.Errorf("%s: unsupported placeholder %s", setting, ph)
		}
	}
	return nil
}

func checkSuccessComment(template string) error {
	return checkTemplate("github.successComment", template, commentValues{}.placeholders())
}

// checkLabel rejects a label name that is empty or looks like a template.
func checkLabel(name string) error {
	if strings.TrimSpace(name) == "" {
		return errors.New("github.releasedLabels: a label is empty")
	}
	if strings.Contains(name, "<%") || strings.Contains(name, "${") {
		return fmt.Errorf("github.releasedLabels: templates are not supported: %q", name)
	}
	return nil
}

func (g GitHubConfig) validate() error {
	if c := g.SuccessComment; c != nil {
		if err := checkSuccessComment(c.Template); err != nil {
			return err
		}
	}
	for _, l := range g.releasedLabels() {
		if err := checkLabel(l); err != nil {
			return err
		}
	}
	return nil
}

func (g GitHubConfig) commentsOn() bool {
	return g.SuccessComment == nil || !g.SuccessComment.Disabled
}

// releasedLabels returns the labels for released items; unset means the default
// one, and an empty list none.
func (g GitHubConfig) releasedLabels() []string {
	if g.ReleasedLabels == nil {
		return []string{defaultReleasedLabel}
	}
	return *g.ReleasedLabels
}

// successComment renders the comment on an item.
func (g GitHubConfig) successComment(pr bool, v commentValues) string {
	template := ""
	if g.SuccessComment != nil {
		template = g.SuccessComment.Template
	}
	if template == "" {
		what := "issue has been resolved"
		if pr {
			what = "PR is included"
		}
		template = fmt.Sprintf(defaultSuccessComment, what)
	}
	return renderMessage(template, v.placeholders())
}
