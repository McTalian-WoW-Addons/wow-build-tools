package upload

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/McTalian/wow-build-tools/internal/changelog"
	"github.com/McTalian/wow-build-tools/internal/logger"
	"github.com/McTalian/wow-build-tools/internal/pkg"
	"github.com/McTalian/wow-build-tools/internal/toc"
)

const manifestSchema = 1

// Distro names a distribution platform an upload manifest can be sent to.
type Distro string

const (
	CurseDistro Distro = "curse"
	WowiDistro  Distro = "wowi"
	WagoDistro  Distro = "wago"
)

// Manifest is what `build` knows about a package that an upload to CurseForge,
// WoWInterface or Wago needs, so that a later job can upload the same zip the
// way `build` itself would have.
type Manifest struct {
	Schema int `json:"schema"`
	// Zip is the main package, next to the manifest.
	Zip            string `json:"zip"`
	Label          string `json:"label"`
	ProjectVersion string `json:"projectVersion"`
	ReleaseType    string `json:"releaseType"`
	// GameVersions keeps repeats, as the uploads of `build` do.
	GameVersions []string             `json:"gameVersions"`
	Changelog    string               `json:"changelog"`
	MarkupType   changelog.MarkupType `json:"changelogType"`

	// A project ID is empty when the package is not uploaded there.
	CurseId string `json:"curseId"`
	WowiId  string `json:"wowiId"`
	WagoId  string `json:"wagoId"`

	EmbeddedLibraries    []string `json:"embeddedLibraries,omitempty"`
	ToolsUsed            []string `json:"toolsUsed,omitempty"`
	RequiredDependencies []string `json:"requiredDependencies,omitempty"`
	OptionalDependencies []string `json:"optionalDependencies,omitempty"`
}

type ManifestArgs struct {
	ZipPath        string
	Label          string
	ProjectVersion string
	ReleaseType    string
	Changelog      *changelog.Changelog
	PkgMeta        *pkg.PkgMeta
	TocFiles       []*toc.Toc
	// The project ID flags of `build`: empty means the TOC's ID, "0" none.
	CurseId          string
	WowiId           string
	WagoId           string
	OnlyLocalization bool
}

// projectIds resolves the project IDs as the uploads do.
func projectIds(args ManifestArgs) (curseId, wowiId, wagoId string, err error) {
	curseId, curseErr := getCurseId(args.TocFiles, args.CurseId)
	switch {
	case args.OnlyLocalization:
		curseId, curseErr = "", nil
	case errors.Is(curseErr, ErrInvalidCurseId):
		logger.Warn("Skipping CurseForge upload: the Curse project ID must be numeric (got %q)", curseIdValue(args.CurseId, args.TocFiles))
		curseId, curseErr = "", nil
	case errors.Is(curseErr, ErrNoCurseId):
		curseErr = nil
	}

	wowiId, wowiErr := getWowiId(args.TocFiles, args.WowiId)
	if errors.Is(wowiErr, ErrNoWowiId) {
		wowiErr = nil
	}
	if wowiId != "" && !wowiTakes(args.ReleaseType) {
		logger.Info(wowiSkipReason, args.ReleaseType)
		wowiId = ""
	}
	wagoId, wagoErr := getWagoId(args.TocFiles, args.WagoId)
	if errors.Is(wagoErr, ErrNoWagoId) {
		wagoErr = nil
	}

	err = errors.Join(curseErr, wowiErr, wagoErr)
	return
}

// WriteManifest writes the manifest of a package to path, which has to be in
// the directory of the zip. It uses the game versions registered so far.
func WriteManifest(path string, args ManifestArgs) error {
	if filepath.Clean(filepath.Dir(path)) != filepath.Clean(filepath.Dir(args.ZipPath)) {
		return fmt.Errorf("the upload manifest must be next to %s, got %s", args.ZipPath, path)
	}

	curseId, wowiId, wagoId, err := projectIds(args)
	if err != nil {
		return err
	}

	manifest := Manifest{
		Schema:         manifestSchema,
		Zip:            filepath.Base(args.ZipPath),
		Label:          args.Label,
		ProjectVersion: args.ProjectVersion,
		ReleaseType:    args.ReleaseType,
		MarkupType:     args.Changelog.MarkupType,
		CurseId:        curseId,
		WowiId:         wowiId,
		WagoId:         wagoId,

		EmbeddedLibraries:    args.PkgMeta.EmbeddedLibraries,
		ToolsUsed:            args.PkgMeta.ToolsUsed,
		RequiredDependencies: args.PkgMeta.RequiredDependencies,
		OptionalDependencies: args.PkgMeta.OptionalDependencies,
	}
	for _, versions := range toc.GetGameFlavorVersionsMap() {
		manifest.GameVersions = append(manifest.GameVersions, versions...)
	}

	if args.Changelog.PreExistingFilePath != "" {
		contents, err := os.ReadFile(args.Changelog.PreExistingFilePath)
		if err != nil {
			return fmt.Errorf("could not read the changelog: %w", err)
		}
		manifest.Changelog = string(contents)
	}

	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(encoded, '\n'), 0o644)
}

func readManifest(path string) (*Manifest, error) {
	contents, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("could not read the upload manifest: %w", err)
	}
	manifest := &Manifest{}
	if err = json.Unmarshal(contents, manifest); err != nil {
		return nil, fmt.Errorf("could not parse the upload manifest: %w", err)
	}
	if manifest.Schema != manifestSchema {
		return nil, fmt.Errorf("upload manifest schema %d is not supported; package and upload with the same wow-build-tools version", manifest.Schema)
	}
	return manifest, nil
}

func (m *Manifest) projectId(distro Distro) string {
	return map[Distro]string{CurseDistro: m.CurseId, WowiDistro: m.WowiId, WagoDistro: m.WagoId}[distro]
}

func (m *Manifest) upload(distro Distro, zipPath string, cl *changelog.Changelog) error {
	switch distro {
	case CurseDistro:
		return UploadToCurse(UploadCurseArgs{
			CurseId:     m.CurseId,
			ZipPath:     zipPath,
			FileLabel:   m.Label,
			Changelog:   cl,
			ReleaseType: m.ReleaseType,
			PkgMeta: &pkg.PkgMeta{
				EmbeddedLibraries:    m.EmbeddedLibraries,
				ToolsUsed:            m.ToolsUsed,
				RequiredDependencies: m.RequiredDependencies,
				OptionalDependencies: m.OptionalDependencies,
			},
		})
	case WowiDistro:
		return UploadToWowi(UploadWowiArgs{
			WowiId:         m.WowiId,
			ProjectVersion: m.ProjectVersion,
			ZipPath:        zipPath,
			FileLabel:      m.Label,
			Changelog:      cl,
			ReleaseType:    m.ReleaseType,
		})
	case WagoDistro:
		return UploadToWago(UploadWagoArgs{
			WagoId:      m.WagoId,
			ZipPath:     zipPath,
			FileLabel:   m.Label,
			Changelog:   cl,
			ReleaseType: m.ReleaseType,
		})
	}
	return fmt.Errorf("unknown distribution platform %q", distro)
}

// RunUploadManifest uploads the package a manifest describes to one platform.
func RunUploadManifest(path string, distro Distro) (err error) {
	defer func() {
		if err != nil {
			logger.Error("Could not upload to %s: %v", distro, err)
		}
	}()

	manifest, err := readManifest(path)
	if err != nil {
		return err
	}
	if manifest.projectId(distro) == "" {
		logger.Info("The upload manifest has no %s project ID; nothing to upload", distro)
		return nil
	}

	// Registers the game versions, which the uploads read.
	if err = toc.ParseGameVersionFlag(strings.Join(manifest.GameVersions, ",")); err != nil {
		return err
	}

	changelogFile, err := os.CreateTemp("", "wbtChangelog*.md")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(changelogFile.Name()) }()
	_, writeErr := changelogFile.WriteString(manifest.Changelog)
	if err = errors.Join(writeErr, changelogFile.Close()); err != nil {
		return err
	}

	return manifest.upload(distro, filepath.Join(filepath.Dir(path), manifest.Zip), &changelog.Changelog{
		PreExistingFilePath: changelogFile.Name(),
		MarkupType:          manifest.MarkupType,
	})
}
