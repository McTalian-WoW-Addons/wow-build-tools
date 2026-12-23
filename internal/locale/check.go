package locale

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

// CheckToken reports, per file, keys outside the token region that the newest
// release tag does not have. Such a key is new, and new keys belong under the
// token region, where packaging fills in the version. Region names are not
// judged otherwise, so unprefixed ("1.42.2") and v-prefixed ("v1.42.8")
// regions both stay valid. Keys that the tag has may sit anywhere, including
// under the token (a release whose write-back has not landed yet).
//
// The newest tag is the newest MAJOR.MINOR.PATCH tag reachable from HEAD. With
// no tag, every key outside the token region is new. ignoreDeleted lists
// deleted enUS.lua paths, from the repository root, that are other files.
func CheckToken(localeDir string, ignoreDeleted ...string) ([]string, error) {
	paths, err := filepath.Glob(filepath.Join(localeDir, "*.lua"))
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("no .lua locale files found in %s", localeDir)
	}
	sort.Strings(paths)
	tags, err := releaseTags(localeDir)
	if err != nil {
		return nil, err
	}
	released := map[string]string{}
	if len(tags) > 0 {
		contentAt, err := referenceAt(localeDir, ignoreDeleted)
		if err != nil {
			return nil, err
		}
		// The current enUS keys let the lost-reference guard fire when the
		// tag has no matching reference file.
		open := map[string]bool{}
		if raw, err := os.ReadFile(filepath.Join(localeDir, referenceFile)); err == nil {
			for k := range keyRegions(string(raw)) {
				open[k] = true
			}
		}
		content, found, err := contentAt(tags[0], open)
		if err != nil {
			return nil, err
		}
		if found {
			released = keyRegions(content)
		}
	}
	var problems []string
	for _, p := range paths {
		raw, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		// The write-back fails a release on a line it cannot parse, so fail
		// here first.
		if _, err := tokenKeys(string(raw)); err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(p), err)
		}
		keys := keyRegions(string(raw))
		names := make([]string, 0, len(keys))
		for k := range keys {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, k := range names {
			if _, ok := released[k]; ok || keys[k] == TokenRegion {
				continue
			}
			where := "outside any region"
			if keys[k] != "" {
				where = fmt.Sprintf("in region %q", keys[k])
			}
			problems = append(problems, fmt.Sprintf("%s: new key %q is %s, not under --#region %s", filepath.Base(p), k, where, TokenRegion))
		}
	}
	return problems, nil
}
