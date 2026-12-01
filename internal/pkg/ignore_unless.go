package pkg

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// IgnoreUnlessBuildTypes are the build types an `ignore-unless` entry may
// name. They match the build-type tokens (@alpha@, @beta@, @debug@).
var IgnoreUnlessBuildTypes = []string{"alpha", "beta", "debug"}

// IgnoreUnlessResult reports what ApplyIgnoreUnless removed.
type IgnoreUnlessResult struct {
	BuildType    string
	Files        int
	Bytes        int64
	UpdatedFiles []string // .toc/.xml files whose references were removed
}

func (r IgnoreUnlessResult) String() string {
	return fmt.Sprintf("ignore-unless %s: removed %d files (%.1f KB), updated references in %d files",
		r.BuildType, r.Files, float64(r.Bytes)/1024, len(r.UpdatedFiles))
}

// ApplyIgnoreUnless removes, from packageDir, every path listed under a build
// type that is not active, then drops .toc lines and XML <Script>/<Include>
// elements that reference a removed path. Paths are relative to packageDir and
// may use filepath.Match globs. It errors on an unknown build type or a path
// that escapes packageDir, before removing anything.
func ApplyIgnoreUnless(packageDir string, rules map[string][]string, active map[string]bool) ([]IgnoreUnlessResult, error) {
	types := make([]string, 0, len(rules))
	for t, paths := range rules {
		if !isIgnoreUnlessType(t) {
			return nil, fmt.Errorf("ignore-unless: unknown build type %q (valid: %s)", t, strings.Join(IgnoreUnlessBuildTypes, ", "))
		}
		for _, p := range paths {
			if _, err := cleanRelPath(p); err != nil {
				return nil, fmt.Errorf("ignore-unless %s: %w", t, err)
			}
		}
		types = append(types, t)
	}
	sort.Strings(types)

	var results []IgnoreUnlessResult
	var removed []string // slash-separated, lower-cased, relative to packageDir
	for _, t := range types {
		if active[t] {
			continue
		}
		res := IgnoreUnlessResult{BuildType: t}
		for _, p := range rules[t] {
			rel, _ := cleanRelPath(p)
			matches, err := filepath.Glob(filepath.Join(packageDir, filepath.FromSlash(rel)))
			if err != nil {
				return nil, fmt.Errorf("ignore-unless %s: bad pattern %q: %w", t, p, err)
			}
			for _, m := range matches {
				files, bytes, err := treeSize(m)
				if err != nil {
					return nil, err
				}
				if err := os.RemoveAll(m); err != nil {
					return nil, err
				}
				res.Files += files
				res.Bytes += bytes
				r, _ := filepath.Rel(packageDir, m)
				removed = append(removed, strings.ToLower(filepath.ToSlash(r)))
			}
		}
		results = append(results, res)
	}
	if len(removed) == 0 {
		return results, nil
	}

	updated, err := removeReferences(packageDir, removed)
	if err != nil {
		return nil, err
	}
	if len(results) > 0 {
		results[len(results)-1].UpdatedFiles = updated
	}
	return results, nil
}

func isIgnoreUnlessType(t string) bool {
	for _, v := range IgnoreUnlessBuildTypes {
		if v == t {
			return true
		}
	}
	return false
}

// cleanRelPath normalizes a pkgmeta path and rejects ones outside the package.
func cleanRelPath(p string) (string, error) {
	c := path.Clean(strings.ReplaceAll(strings.TrimSpace(p), "\\", "/"))
	if c == "." || c == "" || path.IsAbs(c) || c == ".." || strings.HasPrefix(c, "../") {
		return "", fmt.Errorf("path %q must be inside the package", p)
	}
	return c, nil
}

func treeSize(root string) (int, int64, error) {
	var files int
	var bytes int64
	err := filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		files++
		bytes += info.Size()
		return nil
	})
	return files, bytes, err
}

// isRemoved reports whether rel (slash-separated, relative to packageDir) is a
// removed path or inside one. WoW resolves paths case-insensitively.
func isRemoved(rel string, removed []string) bool {
	rel = strings.ToLower(rel)
	for _, r := range removed {
		if rel == r || strings.HasPrefix(rel, r+"/") {
			return true
		}
	}
	return false
}

// resolveRef turns a path written in a .toc/.xml file (relative to that
// file's directory, either slash) into a slash path relative to packageDir.
func resolveRef(packageDir, fileDir, ref string) string {
	abs := filepath.Join(fileDir, filepath.FromSlash(strings.ReplaceAll(strings.TrimSpace(ref), "\\", "/")))
	r, err := filepath.Rel(packageDir, abs)
	if err != nil {
		return ""
	}
	return filepath.ToSlash(r)
}

var xmlRefRe = regexp.MustCompile(`(?is)<(Script|Include)\b[^>]*?\bfile\s*=\s*"([^"]*)"[^>]*?/>`)

func removeReferences(packageDir string, removed []string) ([]string, error) {
	var updated []string
	err := filepath.WalkDir(packageDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		ext := strings.ToLower(filepath.Ext(p))
		if ext != ".toc" && ext != ".xml" {
			return nil
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		var out string
		if ext == ".toc" {
			out = filterTocRefs(string(raw), packageDir, filepath.Dir(p), removed)
		} else {
			out = filterXMLRefs(string(raw), packageDir, filepath.Dir(p), removed)
		}
		if out == string(raw) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if err := os.WriteFile(p, []byte(out), info.Mode()); err != nil {
			return err
		}
		r, _ := filepath.Rel(packageDir, p)
		updated = append(updated, filepath.ToSlash(r))
		return nil
	})
	return updated, err
}

func filterTocRefs(content, packageDir, dir string, removed []string) string {
	lines := strings.SplitAfter(content, "\n")
	kept := lines[:0]
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if t != "" && !strings.HasPrefix(t, "#") && isRemoved(resolveRef(packageDir, dir, t), removed) {
			continue
		}
		kept = append(kept, l)
	}
	return strings.Join(kept, "")
}

func filterXMLRefs(content, packageDir, dir string, removed []string) string {
	lines := strings.SplitAfter(content, "\n")
	kept := lines[:0]
	for _, l := range lines {
		nl := xmlRefRe.ReplaceAllStringFunc(l, func(el string) string {
			m := xmlRefRe.FindStringSubmatch(el)
			if isRemoved(resolveRef(packageDir, dir, m[2]), removed) {
				return ""
			}
			return el
		})
		if nl != l && strings.TrimSpace(nl) == "" {
			continue // the line held only removed references
		}
		kept = append(kept, nl)
	}
	return strings.Join(kept, "")
}
