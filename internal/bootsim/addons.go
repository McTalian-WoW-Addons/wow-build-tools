package bootsim

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/McTalian/wow-build-tools/internal/toc"
)

// baseFlavor keys an addon's unsuffixed <Folder>.toc, which every client
// without a more specific TOC loads.
const baseFlavor = "base"

// Addon is one addon folder with the TOC files the client would consider.
type Addon struct {
	Name string // folder name, which is the addon name to the client
	Dir  string
	// Tocs holds one TOC per flavor, keyed by baseFlavor or a flavor id.
	Tocs map[string]AddonToc
}

// AddonToc is one TOC file and the dependencies it declares.
type AddonToc struct {
	Path     string
	Suffix   string // flavor suffix as spelled in the file name, "" for base
	Required []string
	Optional []string
}

// DiscoverAddons turns --topDir values into addons. A directory holding .toc
// files is an addon; otherwise it is a release directory whose subfolders are
// searched for addons.
func DiscoverAddons(topDirs []string) ([]*Addon, error) {
	var addons []*Addon
	seen := map[string]string{}
	for _, topDir := range topDirs {
		found, err := addonsIn(topDir)
		if err != nil {
			return nil, err
		}
		for _, addon := range found {
			key := strings.ToLower(addon.Name)
			if other, dup := seen[key]; dup {
				return nil, fmt.Errorf("addon %s given twice: %s and %s", addon.Name, other, addon.Dir)
			}
			seen[key] = addon.Dir
			addons = append(addons, addon)
		}
	}
	return addons, nil
}

func addonsIn(topDir string) ([]*Addon, error) {
	tocFiles, findErr := toc.FindTocFiles(topDir)
	if findErr != nil {
		return releaseDirAddons(topDir, findErr)
	}

	addon, err := loadAddonDir(topDir, tocFiles)
	if err != nil {
		return nil, err
	}
	if addon == nil {
		return nil, fmt.Errorf("no TOC file in %s is named after its folder", topDir)
	}
	return []*Addon{addon}, nil
}

// releaseDirAddons returns the addons among topDir's subfolders, or notFound
// when there are none. Subfolders without a matching TOC are ignored.
func releaseDirAddons(topDir string, notFound error) ([]*Addon, error) {
	entries, err := os.ReadDir(topDir)
	if err != nil {
		return nil, notFound
	}

	var addons []*Addon
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dir := filepath.Join(topDir, entry.Name())
		tocFiles, err := toc.FindTocFiles(dir)
		if err != nil {
			continue
		}
		addon, err := loadAddonDir(dir, tocFiles)
		if err != nil {
			return nil, err
		}
		if addon != nil {
			addons = append(addons, addon)
		}
	}

	if len(addons) == 0 {
		return nil, notFound
	}
	return addons, nil
}

// loadAddonDir builds the Addon for dir, or nil if no TOC is named for it.
func loadAddonDir(dir string, tocFiles []string) (*Addon, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("resolving %s: %w", dir, err)
	}
	addon := &Addon{Name: filepath.Base(abs), Dir: dir, Tocs: map[string]AddonToc{}}

	for _, path := range tocFiles {
		flavor, suffix, ok := tocFlavor(addon.Name, path)
		if _, taken := addon.Tocs[flavor]; !ok || taken {
			continue
		}
		entry, err := readAddonToc(path)
		if err != nil {
			return nil, err
		}
		entry.Suffix = suffix
		addon.Tocs[flavor] = entry
	}

	if len(addon.Tocs) == 0 {
		return nil, nil
	}
	return addon, nil
}

// tocFlavor classifies a TOC file against its addon's folder name:
// <Name>.toc is the base TOC and <Name>_<Flavor>.toc or <Name>-<Flavor>.toc a
// flavor one. Anything else is a file the client would not load.
func tocFlavor(addonName, path string) (flavor, suffix string, ok bool) {
	stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if strings.EqualFold(stem, addonName) {
		return baseFlavor, "", true
	}

	n := len(addonName)
	if len(stem) <= n+1 || !strings.EqualFold(stem[:n], addonName) || !strings.ContainsRune("_-", rune(stem[n])) {
		return "", "", false
	}

	suffix = stem[n+1:]
	gameFlavor, _ := toc.TocFileToGameFlavor("Addon_" + suffix)
	if gameFlavor == toc.Unknown {
		return "", "", false
	}
	// "Classic" names whichever progression server is current.
	if gameFlavor == toc.MistsClassic {
		gameFlavor = toc.CurrentClassic
	}
	return fmt.Sprintf("flavor-%d", gameFlavor), suffix, true
}

func readAddonToc(path string) (AddonToc, error) {
	contents, err := os.ReadFile(path)
	if err != nil {
		return AddonToc{}, fmt.Errorf("reading %s: %w", path, err)
	}

	entry := AddonToc{Path: path}
	for _, line := range strings.Split(strings.TrimPrefix(string(contents), "\xef\xbb\xbf"), "\n") {
		directive, isDirective := strings.CutPrefix(strings.TrimSpace(line), "##")
		key, value, hasValue := strings.Cut(directive, ":")
		if !isDirective || !hasValue {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "dependencies", "requireddeps":
			entry.Required = append(entry.Required, splitList(value)...)
		case "optionaldeps":
			entry.Optional = append(entry.Optional, splitList(value)...)
		}
	}
	return entry, nil
}

func splitList(value string) []string {
	var items []string
	for _, item := range strings.Split(value, ",") {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
	}
	return items
}
