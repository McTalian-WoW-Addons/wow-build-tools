package pkg

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"go.yaml.in/yaml/v4"

	"github.com/McTalian/wow-build-tools/internal/external"
	"github.com/McTalian/wow-build-tools/internal/logger"
)

type PkgMetaManualChangelog struct {
	Filename   string `yaml:"filename"`
	MarkupType string `yaml:"markup-type"`
}

// PkgMeta represents the structure of the .pkgmeta file
type PkgMeta struct {
	PackageAs            string                             `yaml:"package-as"`
	Externals            map[string]*external.ExternalEntry `yaml:"externals"`
	MoveFolders          MoveFolders                        `yaml:"move-folders"`
	Ignore               []string                           `yaml:"ignore"`
	IgnoreUnless         map[string][]string                `yaml:"ignore-unless"`
	RequiredDependencies []string                           `yaml:"required-dependencies"`
	EmbeddedLibraries    []string                           `yaml:"embedded-libraries"`
	OptionalDependencies []string                           `yaml:"optional-dependencies"`
	ToolsUsed            []string                           `yaml:"tools-used"`
	ManualChangelog      PkgMetaManualChangelog             `yaml:"manual-changelog"`
	ChangelogTitle       string                             `yaml:"changelog-title"`
	License              string                             `yaml:"license-output"`
	ChangelogFromGitHub  bool                               `yaml:"github-release-as-changelog"`
	EnableNoLibCreation  bool                               `yaml:"enable-nolib-creation"`
	EnableTocCreation    bool                               `yaml:"enable-toc-creation"`
	WowiCreateChangelog  bool                               `yaml:"wowi-create-changelog"`
	WowiConvertChangelog bool                               `yaml:"wowi-convert-changelog"`
	WowiArchivePrevious  bool                               `yaml:"wowi-archive-previous"`
}

type PkgMetaFileNotFound struct{}

func (e PkgMetaFileNotFound) Error() string {
	return "no .pkgmeta or pkgmeta.yml file found"
}

func StringList(s []string, spaces int) string {
	indent := strings.Repeat(" ", spaces)
	str := ""
	for _, item := range s {
		str += fmt.Sprintf("\n%s- %s", indent, item)
	}
	return str
}

func (i *PkgMeta) RequiredDependenciesString(spaces int) string {
	return StringList(i.RequiredDependencies, spaces)
}

func (i *PkgMeta) IgnoreString(spaces int) string {
	return StringList(i.Ignore, spaces)
}

func (p *PkgMeta) String() string {
	str := fmt.Sprintf("Package-As: %s\n", p.PackageAs)
	str += fmt.Sprintf("Enable No Lib Creation: %t\n", p.EnableNoLibCreation)
	str += fmt.Sprintf("Required Dependencies: %v\n", p.RequiredDependenciesString(4))
	str += "Move Folders:\n"
	for _, move := range p.MoveFolders {
		str += fmt.Sprintf("%s- %s -> %s\n", strings.Repeat(" ", 4), move.Source, move.Target)
	}
	str += fmt.Sprintf("Ignore: %s\n", p.IgnoreString(4))
	str += "Externals:\n"
	for path, entry := range p.Externals {
		str += fmt.Sprintf("- %s: %s\n", path, entry.String(4))
	}
	return str
}

func (p *PkgMeta) FetchExternals(packageDir string, forceExternals bool, cacheTTL time.Duration) error {
	externalLogger := logger.GetSubLog("EXT")
	externalLogger.Info("%sFetching external dependencies", logger.External)

	var checkoutWg sync.WaitGroup
	checkoutErrChan := make(chan error, len(p.Externals))

	numOrigEmbeds := len(p.EmbeddedLibraries)
	missingSlugEncountered := false
	start := time.Now()
	for path, entry := range p.Externals {
		// Capture the current loop variables.
		currentEntry := entry
		currentPath := path

		currentEntry.LogGroup = logger.NewSubLogGroup(fmt.Sprintf("%sExternal %s", logger.External, path))

		var ext external.Vcs
		var err error
		switch currentEntry.EType {
		case external.Git:
			currentEntry.LogGroup.Info("%sProcessing external for %s", logger.Processing, currentPath)
			ext, err = external.NewGitExternal(currentEntry, forceExternals, cacheTTL)
			if err != nil {
				currentEntry.LogGroup.Error("Failed to create git external: %v", err)
				currentEntry.LogGroup.Flush()
				checkoutErrChan <- fmt.Errorf("failed to create git external: %w", err)
				continue
			}
		case external.Svn:
			currentEntry.LogGroup.Info("%sProcessing external for %s", logger.Processing, currentPath)
			ext, err = external.NewSvnExternal(currentEntry, forceExternals, cacheTTL)
			if err != nil {
				currentEntry.LogGroup.Error("Failed to create svn external: %v", err)
				currentEntry.LogGroup.Flush()
				checkoutErrChan <- fmt.Errorf("failed to create svn external: %w", err)
				continue
			}
		case external.Hg:
			externalLogger.Warn("Mercurial externals are not supported yet for %s", currentPath)
			continue
		default:
			externalLogger.Warn("Unknown external type %s for %s", currentEntry.EType.ToString(), currentPath)
			continue
		}
		if ext == nil {
			externalLogger.Warn("Failed to create external for %s", currentPath)
			continue
		}

		// Add exactly once, after every early `continue` above, so a skipped
		// external can never leave the WaitGroup waiting for a Done that
		// never comes.
		checkoutWg.Add(1)
		// Pass the captured copy of currentEntry into the goroutine.
		go func(ext external.Vcs, entry *external.ExternalEntry) {
			defer entry.LogGroup.Flush()
			defer checkoutWg.Done()
			// Held until the copy is done, so no one updates the cache under it.
			// Taken before Checkout, which can change RepoCacheDir.
			unlock, err := entry.LockCache()
			if err != nil {
				checkoutErrChan <- fmt.Errorf("failed to lock external cache: %w", err)
				return
			}
			defer unlock()
			if err := ext.Checkout(); err != nil {
				checkoutErrChan <- fmt.Errorf("failed to checkout external: %w", err)
				return
			}
			if err := copyExternal(entry, packageDir); err != nil {
				checkoutErrChan <- fmt.Errorf("failed to copy external: %w", err)
				return
			}

			if entry.CurseSlug != "" {
				p.EmbeddedLibraries = append(p.EmbeddedLibraries, entry.CurseSlug)
			} else if entry.CurseSlug == "" {
				if numOrigEmbeds == 0 {
					entry.LogGroup.Warn("No CurseSlug found for %s and you have no embedded-libraries specified in your pkgmeta file.", entry.DestPath)
					entry.LogGroup.Warn("Please add the CurseSlug to the external entry or add it to the embedded-libraries list to support the hard work of the author(s).")
				} else {
					entry.LogGroup.Warn("No CurseSlug found for %s", entry.DestPath)
					missingSlugEncountered = true
				}
			}
		}(ext, currentEntry)
	}

	checkoutWg.Wait()
	close(checkoutErrChan)

	// Collect errors
	for err := range checkoutErrChan {
		if err != nil {
			return fmt.Errorf("error fetching externals: %v", err)
		}
	}

	externalLogger.Timing("%s%sFetching external dependencies in %s", logger.Finish, logger.External, time.Since(start))

	if missingSlugEncountered && len(p.EmbeddedLibraries) < len(p.Externals) {
		externalLogger.Warn("CurseSlugs could not be determined for one or more externals above and it may not be specified in your pkgmeta embedded-libraries.")
		externalLogger.Warn("Please ensure all external libraries have a CurseSlug or add them to the embedded-libraries list to support the hard work of the author(s).")
	}

	var uniqueEmbeds = make(map[string]bool)
	for _, embed := range p.EmbeddedLibraries {
		uniqueEmbeds[embed] = true
	}
	p.EmbeddedLibraries = make([]string, 0, len(uniqueEmbeds))
	for embed := range uniqueEmbeds {
		p.EmbeddedLibraries = append(p.EmbeddedLibraries, embed)
	}

	return nil
}

func (p *PkgMeta) GetNoLibDirs(pkgDir string) []string {
	noLibDirs := make([]string, 0)
	for path := range p.Externals {
		noLibDirs = append(noLibDirs, fmt.Sprintf("%s%s%s", pkgDir, string(os.PathSeparator), path))
	}
	return noLibDirs
}

func defaultPkgMeta() *PkgMeta {
	return &PkgMeta{
		ManualChangelog: PkgMetaManualChangelog{
			MarkupType: "text",
		},
		WowiArchivePrevious:  true,
		WowiConvertChangelog: true,
		WowiCreateChangelog:  true,
	}
}

// setExternalDestPaths records where each external goes, and rejects the ones
// without a URL. BigWigs' release.sh skips those, but that would ship a package
// with a library missing.
func setExternalDestPaths(externals map[string]*external.ExternalEntry) error {
	var errs []error
	for _, path := range slices.Sorted(maps.Keys(externals)) {
		entry := externals[path]
		if entry == nil || entry.URL == "" {
			errs = append(errs, fmt.Errorf("external %q has no URL: write it as `%s: <url>` or add a `url:` key under it", path, path))
			continue
		}
		entry.DestPath = path
	}
	return errors.Join(errs...)
}

// ParsePkgMeta reads and parses the .pkgmeta or pkgmeta.yml file
func parsePkgMeta(filename string) (*PkgMeta, error) {
	data, err := os.ReadFile(filename)
	if err != nil {
		return nil, err
	}

	pkgMeta := defaultPkgMeta()
	err = yaml.Unmarshal(data, pkgMeta)
	if err != nil {
		return nil, err
	}

	if err := setExternalDestPaths(pkgMeta.Externals); err != nil {
		return nil, err
	}

	if !slices.Contains(pkgMeta.ToolsUsed, "wow-build-tools") {
		pkgMeta.ToolsUsed = append(pkgMeta.ToolsUsed, "wow-build-tools")
	}

	return pkgMeta, nil
}

type ParseArgs struct {
	PkgmetaFile string
	PkgDir      string
	LogGroup    *logger.LogGroup
}

func Parse(args *ParseArgs) (*PkgMeta, error) {
	var pkgDir string
	if args.PkgDir != "" {
		pkgDir = args.PkgDir
	} else {
		pkgDir, _ = os.Getwd()
	}
	var pkgmetaFile string
	if args.PkgmetaFile != "" {
		pkgmetaFile = args.PkgmetaFile
		if !strings.Contains(pkgmetaFile, pkgDir) {
			pkgmetaFile = filepath.Join(pkgDir, pkgmetaFile)
		}
		if args.LogGroup != nil {
			args.LogGroup.Verbose("Using pkgmeta file: %s", pkgmetaFile)
		} else {
			logger.Verbose("Using pkgmeta file: %s", pkgmetaFile)
		}
	} else {
		ymlFile := filepath.Join(pkgDir, "pkgmeta.yml")
		yamlFile := filepath.Join(pkgDir, "pkgmeta.yaml")
		pkgFile := filepath.Join(pkgDir, ".pkgmeta")
		subPath := strings.Split(pkgDir, string(os.PathSeparator))[len(strings.Split(pkgDir, string(os.PathSeparator)))-1]
		if args.LogGroup != nil {
			args.LogGroup.Verbose("Looking for pkgmeta files in %s", subPath)
		} else {
			logger.Verbose("Looking for pkgmeta files in %s", subPath)
		}
		if _, err := os.Stat(ymlFile); err == nil {
			pkgmetaFile = ymlFile
		} else if _, err := os.Stat(yamlFile); err == nil {
			pkgmetaFile = yamlFile
		} else if _, err := os.Stat(pkgFile); err == nil {
			pkgmetaFile = pkgFile
		} else {
			return nil, &PkgMetaFileNotFound{}
		}
	}

	return parsePkgMeta(pkgmetaFile)
}
