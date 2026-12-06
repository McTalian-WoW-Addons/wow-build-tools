package toc

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/McTalian/wow-build-tools/internal/logger"
)

func TocFileToGameFlavor(noExt string) (flavor GameFlavor, suffix string) {
	// The flavor suffix follows the last separator of either kind, since the
	// addon name itself may contain the other one (Name-Module_Mainline).
	if i := strings.LastIndexAny(noExt, "-_"); i >= 0 {
		suffix = noExt[i+1:]
	}

	normalSuffix := strings.ToLower(suffix)

	switch normalSuffix {
	case "vanilla":
		flavor = ClassicEra
	case "classic":
		flavor = CurrentClassic // Classic progression server (currently Mists)
	case "tbc", "bcc":
		flavor = TbcClassic
	case "wrath", "wotlk", "wotlkc":
		flavor = WotlkClassic
	case "cata":
		flavor = CataClassic
	case "mists":
		flavor = MistsClassic
	case "wod":
		flavor = WodClassic
	case "legion":
		flavor = LegionClassic
	case "bfa":
		flavor = BfaClassic
	case "sl":
		flavor = SlClassic
	case "df":
		flavor = DfClassic
	case "camelot", "forever":
		// Camelot is the suffix the packagers actually use for Forever (it is the
		// internal codename); Wago lists both, so accept either.
		flavor = Forever
	case "titan":
		flavor = TitanClassic
	case "", "mainline":
		flavor = Retail
	default:
		flavor = Unknown
	}

	return
}

func FindTocFiles(path string) ([]string, error) {
	tocFiles := []string{}
	matches, err := filepath.Glob(path + string(os.PathSeparator) + "*.toc")
	if err != nil {
		return tocFiles, fmt.Errorf("error finding TOC file in %s: %v", path, err)
	}

	if len(matches) == 0 {
		return tocFiles, fmt.Errorf("no TOC file found in %s", path)
	}

	tocFiles = append(tocFiles, matches...)

	slices.Sort(tocFiles)

	return tocFiles, nil
}

// DetermineProjectName derives the addon name from its TOC file paths.
//
// A plain or flavor-suffixed TOC wins. Failing that, the "-" and "_" in the
// file names are part of the addon name, as in Name_Module.toc.
//
// Limitation: a trailing flavor name is always read as a flavor suffix, so a
// module named after a flavor (Name_Classic/Name_Classic.toc) resolves to Name.
func DetermineProjectName(tocFiles []string) string {
	if projectName, found := nameFromPlainOrFlavorToc(tocFiles); found {
		return projectName
	}

	return nameFromSeparatedToc(tocFiles)
}

// nameFromPlainOrFlavorToc returns the name given by the first TOC that either
// has no separator or ends in a known flavor suffix.
func nameFromPlainOrFlavorToc(tocFiles []string) (string, bool) {
	for _, tocFile := range tocFiles {
		noExt := tocBaseName(tocFile)
		if !strings.ContainsAny(noExt, "-_") {
			return noExt, true
		}

		if flavor, suffix := TocFileToGameFlavor(noExt); flavor != Unknown {
			// Cut only the trailing separator and suffix; the same text may
			// also appear inside the addon name.
			return noExt[:len(noExt)-len(suffix)-1], true
		}
	}

	return "", false
}

// nameFromSeparatedToc returns a whole TOC base name, preferring the one that
// matches its folder name over the first in the list.
func nameFromSeparatedToc(tocFiles []string) string {
	for _, tocFile := range tocFiles {
		if noExt := tocBaseName(tocFile); noExt == parentDirName(tocFile) {
			return noExt
		}
	}

	if len(tocFiles) == 0 {
		return ""
	}

	return tocBaseName(tocFiles[0])
}

func tocBaseName(tocFile string) string {
	base := filepath.Base(tocFile)

	return strings.TrimSuffix(base, filepath.Ext(base))
}

// parentDirName returns the name of the folder holding path, resolving relative
// paths such as "./Name.toc". It is empty if that cannot be determined.
func parentDirName(path string) string {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return ""
	}

	return filepath.Base(filepath.Dir(absPath))
}

func parse(filePath, tocContents string) (*Toc, error) {
	toc := &Toc{}
	toc.Filepath = filePath
	baseFilename := filepath.Base(filePath)
	toc.Flavor, _ = TocFileToGameFlavor(strings.TrimSuffix(baseFilename, filepath.Ext(baseFilename)))
	lines := strings.Split(tocContents, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "## Interface:") && !strings.Contains(line, "## Interface-") {
			// Parse unsuffixed Interface lines (e.g., "## Interface: 110007" or "## Interface: 11505, 50000, 110007")
			interfaceLine := strings.TrimPrefix(line, "## Interface:")
			interfaceLine = strings.TrimSpace(interfaceLine)
			interfaceValues := strings.Split(interfaceLine, ",")
			for _, interfaceValue := range interfaceValues {
				interfaceValue = strings.TrimSpace(interfaceValue)
				interfaceVersion, err := strconv.Atoi(interfaceValue)
				if err != nil {
					return nil, fmt.Errorf("error parsing Interface version: %v", err)
				}
				toc.Interface = append(toc.Interface, interfaceVersion)
			}
		} else if strings.HasPrefix(line, "## Interface-") {
			// Parse suffixed Interface lines (e.g., "## Interface-Vanilla: 11505" or "## Interface-Vanilla: 11505, 20505")
			parts := strings.SplitN(line, ":", 2)
			if len(parts) == 2 {
				interfaceLine := strings.TrimSpace(parts[1])
				interfaceValues := strings.Split(interfaceLine, ",")
				for _, interfaceValue := range interfaceValues {
					interfaceValue = strings.TrimSpace(interfaceValue)
					interfaceVersion, err := strconv.Atoi(interfaceValue)
					if err != nil {
						return nil, fmt.Errorf("error parsing suffixed Interface version: %v", err)
					}
					toc.Interface = append(toc.Interface, interfaceVersion)
				}
			}
		} else if strings.HasPrefix(line, "## Title:") {
			toc.Title = strings.TrimPrefix(line, "## Title:")
			toc.Title = strings.TrimSpace(toc.Title)
		} else if strings.HasPrefix(line, "## Notes:") {
			toc.Notes = strings.TrimPrefix(line, "## Notes:")
			toc.Notes = strings.TrimSpace(toc.Notes)
		} else if strings.HasPrefix(line, "## Version:") {
			toc.Version = strings.TrimPrefix(line, "## Version:")
			toc.Version = strings.TrimSpace(toc.Version)
		} else if !strings.HasPrefix(line, "#") {
			file := strings.TrimSpace(line)
			if file == "" {
				continue
			}
			toc.Files = append(toc.Files, file)
		} else if strings.HasPrefix(line, "## X-Curse-Project-ID:") {
			toc.CurseId = strings.TrimPrefix(line, "## X-Curse-Project-ID:")
			toc.CurseId = strings.TrimSpace(toc.CurseId)
		} else if strings.HasPrefix(line, "## X-WoWI-ID:") {
			toc.WowiId = strings.TrimPrefix(line, "## X-WoWI-ID:")
			toc.WowiId = strings.TrimSpace(toc.WowiId)
		} else if strings.HasPrefix(line, "## X-Wago-ID:") {
			toc.WagoId = strings.TrimPrefix(line, "## X-Wago-ID:")
			toc.WagoId = strings.TrimSpace(toc.WagoId)
		}
	}

	toc.tocSpecificInterfaces = make(map[GameFlavor][]int)

	toc.addGameVersionsFromToc()

	return toc, nil
}

// normalizeSeparators converts a path written in a TOC or XML file, or given to
// match one, to the OS separator. WoW accepts "\" and "/" alike.
func normalizeSeparators(path string) string {
	return filepath.FromSlash(strings.ReplaceAll(path, "\\", "/"))
}

func GetTocFileTree(path string) ([]string, error) {
	tocFiles, err := FindTocFiles(path)
	if err != nil {
		return nil, fmt.Errorf("error finding TOC files: %v", err)
	}

	var coveredFilesSet = make(map[string]bool)
	for _, tocFile := range tocFiles {
		toc, err := NewToc(tocFile)
		if err != nil {
			return nil, fmt.Errorf("error creating TOC object: %v", err)
		}
		for _, file := range toc.Files {
			coveredFilesSet[filepath.Join(path, normalizeSeparators(file))] = true
		}
	}

	var coveredFiles []string
	for file := range coveredFilesSet {
		coveredFiles = append(coveredFiles, file)
	}

	slices.Sort(coveredFiles)

	return coveredFiles, nil
}

func WalkXmlFile(xmlFile string, l *logger.Logger) ([]string, error) {
	if _, err := os.Stat(xmlFile); os.IsNotExist(err) {
		l.Verbose("Could be an external lib file, skipping: %s", xmlFile)
		return []string{}, nil
	}

	filesReferenced, err := readFilesFromXmlFile(xmlFile)
	if err != nil {
		return nil, fmt.Errorf("error reading XML file: %v", err)
	}

	var entries []string
	for _, includeFile := range filesReferenced {
		entries = append(entries, includeFile)
		if strings.Contains(includeFile, ".xml") {
			recursiveEntries, err := WalkXmlFile(includeFile, l)
			if err != nil {
				return nil, fmt.Errorf("error walking XML file: %v", err)
			}
			entries = append(entries, recursiveEntries...)
		}
	}

	return entries, nil
}

var (
	// An unterminated comment swallows the rest of the file.
	xmlCommentRe = regexp.MustCompile(`(?s)<!--.*?(?:-->|$)`)
	// A file attribute, single or double quoted, preceded by whitespace so that
	// names such as profile= or my_file= do not match.
	xmlFileAttrRe = regexp.MustCompile(`\sfile\s*=\s*(?:"([^"]*)"|'([^']*)')`)
)

// readFilesFromXmlFile returns the files named by file="..." or file='...'
// attributes in document order, joined to the XML file's directory. Comments are
// ignored and several attributes on one line are all read. Malformed input is
// tolerated, never an error or a panic: attributes that are unquoted or
// unterminated are skipped.
func readFilesFromXmlFile(xmlFile string) ([]string, error) {
	contents, err := os.ReadFile(xmlFile)
	if err != nil {
		return nil, fmt.Errorf("error reading XML file: %v", err)
	}

	files := []string{}
	stripped := xmlCommentRe.ReplaceAllString(string(contents), " ")
	for _, m := range xmlFileAttrRe.FindAllStringSubmatch(stripped, -1) {
		includeFile := m[1]
		if includeFile == "" {
			includeFile = m[2]
		}
		if includeFile == "" {
			continue
		}
		files = append(files, filepath.Join(filepath.Dir(xmlFile), normalizeSeparators(includeFile)))
	}
	return files, nil
}
