package toc

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/McTalian/wow-build-tools/internal/logger"
)

type TocEntry struct {
	Filepath string
	Entries  []*TocEntry
}

func (e *TocEntry) populateEntries(ignoredFiles []string, l *logger.Logger) error {
	if isXmlFile(e.Filepath) {
		files, err := readFilesFromXmlFile(e.Filepath)
		if err != nil {
			return fmt.Errorf("error parsing XML file '%s': %v", e.Filepath, err)
		}

		for _, f := range files {
			if isIgnored(ignoredFiles, f) {
				if l != nil {
					l.Verbose("Ignoring file in XML: %s", f)
				}
				continue
			}

			var tocEntry TocEntry
			tocEntry.Filepath = f
			err := tocEntry.populateEntries(ignoredFiles, l)
			if err != nil {
				return err
			}

			e.Entries = append(e.Entries, &tocEntry)
		}
	}

	return nil
}

// isIgnored reports whether path, already normalized, matches an ignored value
// written with either separator.
func isIgnored(ignoredFiles []string, path string) bool {
	return slices.ContainsFunc(ignoredFiles, func(ignored string) bool {
		return normalizeSeparators(ignored) == path
	})
}

// isXmlFile reports whether path has an XML extension in any case. The client
// resolves file names case-insensitively, so Libs.XML is followed like Libs.xml.
func isXmlFile(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".xml")
}
