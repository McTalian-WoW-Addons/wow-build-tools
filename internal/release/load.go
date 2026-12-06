package release

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/McTalian/wow-build-tools/internal/commitlint"
	"go.yaml.in/yaml/v4"
)

// ConfigFileName is the release config file at the top of a repository.
const ConfigFileName = ".wbt-release.yaml"

// RepoTop returns the top level of the git work tree containing dir, and
// reports false when dir does not exist or is not inside one. An empty dir
// means the current directory.
//
// It looks for the .git entry itself rather than asking git, whose failure to
// answer (not installed, or a repository owned by another user) must not pass
// for a repository without a release config.
func RepoTop(dir string) (string, bool, error) {
	// Abs of "" is the current directory.
	path, err := filepath.Abs(dir)
	if err == nil {
		path, err = filepath.EvalSymlinks(path)
	}
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("resolving %s: %w", dir, err)
	}
	for {
		_, err := os.Lstat(filepath.Join(path, ".git"))
		if err == nil {
			return path, true, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", false, fmt.Errorf("looking for the repository containing %s: %w", dir, err)
		}
		parent := filepath.Dir(path)
		if parent == path {
			return "", false, nil
		}
		path = parent
	}
}

// LoadConfig returns the release config of the repository containing dir: the
// ConfigFileName file at its top level, or DefaultConfig when there is none.
// The file replaces the default as a whole; only types has a default of its
// own.
func LoadConfig(dir string) (Config, error) {
	top, ok, err := RepoTop(dir)
	if err != nil {
		return Config{}, err
	}
	if !ok {
		return DefaultConfig(), nil
	}
	path := filepath.Join(top, ConfigFileName)
	// Lstat, so that a dangling symlink is an error rather than an absent file.
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return DefaultConfig(), nil
	}
	return LoadConfigFile(path)
}

// LoadConfigFile reads the release config in path, which must exist.
func LoadConfigFile(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("reading release config: %w", err)
	}
	cfg, err := parseConfig(data)
	if err != nil {
		return Config{}, fmt.Errorf("invalid release config %s: %w", path, err)
	}
	return cfg, nil
}

// parseConfig reads a release config strictly: unknown keys, repeated keys and
// further documents are errors.
func parseConfig(data []byte) (Config, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var cfg Config
	if err := dec.Decode(&cfg); errors.Is(err, io.EOF) {
		return Config{}, errors.New("the file is empty")
	} else if err != nil {
		return Config{}, err
	}
	if err := dec.Decode(&yaml.Node{}); !errors.Is(err, io.EOF) {
		return Config{}, errors.New("only one YAML document is allowed")
	}
	if len(cfg.Types) == 0 {
		cfg.Types = commitlint.DefaultTypes()
	}
	if cfg.Preset == "" {
		cfg.Preset = PresetConventionalCommits
	}
	return cfg, cfg.validate()
}

func (c Config) validate() error {
	if c.Source != SourceCommits {
		return fmt.Errorf("source: %q is not supported; use %q", c.Source, SourceCommits)
	}
	if c.Preset != PresetConventionalCommits {
		return fmt.Errorf("preset: %q is not supported; use %q", c.Preset, PresetConventionalCommits)
	}
	// Without this, a file that leaves the rules out would quietly stop every
	// release but those of breaking changes and reverts.
	if c.Rules == nil {
		return errors.New("rules: required (use {} for no rules)")
	}
	for _, typ := range slices.Sorted(maps.Keys(c.Rules)) {
		if bumpPrecedences[c.Rules[typ]] == 0 {
			return fmt.Errorf("rules.%s: %q is not major, minor or patch", typ, c.Rules[typ])
		}
		// Such a type would release, yet no pull request could use it.
		if !slices.Contains(c.Types, typ) {
			return fmt.Errorf("rules.%s: type is not in types", typ)
		}
	}
	if c.GitHub != nil {
		return c.GitHub.validate()
	}
	return nil
}
