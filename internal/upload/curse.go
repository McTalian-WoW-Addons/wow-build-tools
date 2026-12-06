package upload

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/McTalian/wow-build-tools/internal/httpclient"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/McTalian/wow-build-tools/internal/changelog"
	"github.com/McTalian/wow-build-tools/internal/logger"
	"github.com/McTalian/wow-build-tools/internal/pkg"
	"github.com/McTalian/wow-build-tools/internal/toc"
)

var ErrNoCurseId = fmt.Errorf("no Curse ID provided")
var ErrMultipleCurseIds = fmt.Errorf("multiple Curse IDs found")
var ErrInvalidCurseId = fmt.Errorf("curse ID is not numeric")
var ErrNoCurseUpload = fmt.Errorf("CurseForge upload is disabled")
var ErrNoCurseApiKey = fmt.Errorf("CF_API_KEY not set")

var curseApiUrl = "https://wow.curseforge.com/api/"
var curseGameVersionsUrl = fmt.Sprintf("%sgame/wow/versions", curseApiUrl)

// type curseGameVersionTypeId int

// const (
// 	classic curseGameVersionTypeId = 67408
// 	bcc     curseGameVersionTypeId = 73246
// 	wrath   curseGameVersionTypeId = 73713
// 	cata    curseGameVersionTypeId = 77522
// 	retail  curseGameVersionTypeId = 517
// )

type curseReleaseType string

const (
	AlphaRelease curseReleaseType = "alpha"
	BetaRelease  curseReleaseType = "beta"
	Release      curseReleaseType = "release"
)

type curseRelationshipType string

const (
	Incompatible       curseRelationshipType = "incompatible"
	EmbeddedLibrary    curseRelationshipType = "embeddedLibrary"
	OptionalDependency curseRelationshipType = "optionalDependency"
	RequiredDependency curseRelationshipType = "requiredDependency"
	Tool               curseRelationshipType = "tool"
)

type curseProjectRelationship struct {
	Slug string                `json:"slug"`
	Type curseRelationshipType `json:"type"`
}

type curseRelations struct {
	Projects []curseProjectRelationship `json:"projects"`
}

type cursePayload struct {
	Changelog     string               `json:"changelog"`
	ChangelogType changelog.MarkupType `json:"changelogType"`
	DisplayName   string               `json:"displayName"`
	ReleaseType   curseReleaseType     `json:"releaseType"`
	GameVersions  []int                `json:"gameVersions"`
	Relations     curseRelations       `json:"relations"`
}

func (c *cursePayload) MarshalJSON() ([]byte, error) {
	type Alias cursePayload
	alias := &struct {
		*Alias
	}{
		Alias: (*Alias)(c),
	}

	data, err := json.Marshal(alias)
	if err != nil {
		return nil, err
	}

	var result map[string]interface{}
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, err
	}

	if len(c.Relations.Projects) > 0 {
		result["relations"] = c.Relations
	} else {
		delete(result, "relations")
	}

	return json.Marshal(result)
}

type curseUpload struct {
	projectId    string
	token        string
	metadataPart string
	uploadUrl    string
	zipFile      string
	displayName  string
	gameVersions []int
	releaseType  curseReleaseType
	changelog    *changelog.Changelog
	logGroup     *logger.LogGroup
}

type curseGameVersion struct {
	ID                int    `json:"id"`
	Name              string `json:"name"`
	Slug              string `json:"slug"`
	GameVersionTypeID int    `json:"gameVersionTypeId"`
}

type curseGameVersionResponse []curseGameVersion

var curseIdPattern = regexp.MustCompile(`^[0-9]+$`)

func locateCurseId(tocFiles []*toc.Toc) (curseId string, err error) {
	var foundCurseId string
	for _, tocFile := range tocFiles {
		if tocFile.CurseId != "" {
			if foundCurseId != "" && foundCurseId != tocFile.CurseId {
				err = ErrMultipleCurseIds
				return
			}
			foundCurseId = tocFile.CurseId
		}
	}

	if foundCurseId == "" {
		err = ErrNoCurseId
		return
	}

	curseId = foundCurseId
	return
}

func (c *curseUpload) lookupCurseToken() (err error) {
	token, found := os.LookupEnv("CF_API_KEY")
	if !found {
		err = ErrNoCurseApiKey
		return
	}

	c.token = token

	return
}

func (c *curseUpload) preparePayload(pkgMeta *pkg.PkgMeta) (err error) {
	projects := make([]curseProjectRelationship, 0)
	for _, embed := range pkgMeta.EmbeddedLibraries {
		projects = append(projects, curseProjectRelationship{
			Slug: embed,
			Type: EmbeddedLibrary,
		})
	}

	for _, tool := range pkgMeta.ToolsUsed {
		projects = append(projects, curseProjectRelationship{
			Slug: tool,
			Type: Tool,
		})
	}

	for _, reqDep := range pkgMeta.RequiredDependencies {
		projects = append(projects, curseProjectRelationship{
			Slug: reqDep,
			Type: RequiredDependency,
		})
	}

	for _, optDep := range pkgMeta.OptionalDependencies {
		projects = append(projects, curseProjectRelationship{
			Slug: optDep,
			Type: OptionalDependency,
		})
	}

	// TODO: Currently not possible to specify incompatible relationships

	changelogPath := c.changelog.PreExistingFilePath

	changelogContents, err := os.ReadFile(changelogPath)
	if err != nil {
		return
	}

	payload := cursePayload{
		Changelog:     string(changelogContents),
		ChangelogType: c.changelog.MarkupType,
		DisplayName:   c.displayName,
		ReleaseType:   c.releaseType,
		GameVersions:  c.gameVersions,
		Relations: curseRelations{
			Projects: projects,
		},
	}

	jsonPayload, err := json.Marshal(&payload)
	if err != nil {
		return
	}

	c.metadataPart = string(jsonPayload)

	return
}

func (c *curseUpload) validateGameVersions(gameVersions []string) (err error) {
	req, err := http.NewRequest("GET", curseGameVersionsUrl, nil)
	if err != nil {
		c.logGroup.Error("Could not fetch game versions: %v", err)
		return
	}

	req.Header.Set("Accept", "application/json")
	req.Header.Set("x-api-token", c.token)

	resp, err := httpclient.NewLookup().Do(req)
	if err != nil {
		c.logGroup.Error("Could not fetch game versions: %v", err)
		return
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		c.logGroup.Error("Could not fetch game versions: %v", resp.Status)
		return fmt.Errorf("could not fetch game versions: %v", resp.Status)
	}

	var versions curseGameVersionResponse
	err = json.NewDecoder(resp.Body).Decode(&versions)
	if err != nil {
		c.logGroup.Error("Could not decode game versions: %v", err)
		return
	}

	// c.logGroup.Info("Game versions: %v", versions)

	var missingVersions = make(map[string]bool)
	for _, version := range gameVersions {
		missingVersions[version] = true
	}

	for _, version := range versions {
		if slices.Contains(gameVersions, version.Name) {
			c.gameVersions = append(c.gameVersions, version.ID)
			missingVersions[version.Name] = false
		}
	}

	if len(c.gameVersions) == 0 {
		c.logGroup.Error("Could not find any game versions from interface version(s) in toc file(s)")
		return fmt.Errorf("no game versions found")
	}

	if len(c.gameVersions) != len(gameVersions) {
		var missingVersionsList []string
		for version, missing := range missingVersions {
			if missing {
				missingVersionsList = append(missingVersionsList, version)
			}
		}
		c.logGroup.Warn("Could not find all game versions from interface versions. Missing: %v", missingVersionsList)
	}

	return
}

func (c *curseUpload) upload() (err error) {
	c.logGroup.Info("Uploading to CurseForge")

	// Open the zip file to upload
	file, err := os.Open(c.zipFile)
	if err != nil {
		return fmt.Errorf("failed to open zip file: %w", err)
	}
	defer func() { _ = file.Close() }()

	// Create a buffer and multipart writer for the request body
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)

	c.logGroup.Verbose("metadata: %s", c.metadataPart)

	// Add metadata part as a form field
	if err = writer.WriteField("metadata", c.metadataPart); err != nil {
		return fmt.Errorf("failed to write metadata field: %w", err)
	}

	// Add the file part
	part, err := writer.CreateFormFile("file", filepath.Base(c.zipFile))
	if err != nil {
		return fmt.Errorf("failed to create form file: %w", err)
	}
	if _, err = io.Copy(part, file); err != nil {
		return fmt.Errorf("failed to copy file content: %w", err)
	}

	// Close the writer to finalize the multipart form
	if err = writer.Close(); err != nil {
		return fmt.Errorf("failed to close multipart writer: %w", err)
	}

	payload := body.Bytes()
	contentType := writer.FormDataContentType()

	return uploadWithRetry(c.logGroup, "Successfully uploaded to CurseForge!", func() (*http.Request, error) {
		req, err := http.NewRequest("POST", c.uploadUrl, bytes.NewReader(payload))
		if err != nil {
			return nil, fmt.Errorf("failed to create request: %w", err)
		}
		req.Header.Set("Content-Type", contentType)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("x-api-token", c.token) // Adjust this header key if needed
		return req, nil
	})
}

// curseIdValue is the value getCurseId rejected, for the warning.
func curseIdValue(flag string, tocFiles []*toc.Toc) string {
	if flag != "" {
		return flag
	}
	id, _ := locateCurseId(tocFiles)
	return id
}

func getCurseId(tocFiles []*toc.Toc, curseIdFlag string) (curseId string, err error) {
	if curseIdFlag != "" {
		if curseIdFlag == "0" {
			curseId = ""
		} else {
			curseId = curseIdFlag
		}
	} else {
		curseId, err = locateCurseId(tocFiles)
		if err == ErrMultipleCurseIds {
			return
		}
	}
	if curseId == "0" {
		curseId = ""
	}
	if curseId == "" {
		err = ErrNoCurseId
		return
	}

	// Like the BigWigs packager, only a numeric project id is uploadable.
	if !curseIdPattern.MatchString(curseId) {
		err = ErrInvalidCurseId
		return
	}

	return
}

type UploadCurseArgs struct {
	TocFiles         []*toc.Toc
	CurseId          string
	ZipPath          string
	FileLabel        string
	PkgMeta          *pkg.PkgMeta
	Changelog        *changelog.Changelog
	ReleaseType      string
	SkipUpload       bool
	OnlyLocalization bool
}

var UploadCurseParams = &UploadCurseArgs{}

func UploadToCurse(args UploadCurseArgs) error {
	logGroup := logger.NewLogGroup(fmt.Sprintf("%sUploading to CurseForge", logger.CurseForge))
	defer logGroup.Flush(true)

	if args.SkipUpload || args.OnlyLocalization {
		logGroup.Verbose("Skipping CurseForge upload")
		return nil
	}

	tocFiles := args.TocFiles
	pkgMeta := args.PkgMeta

	curseId, err := getCurseId(tocFiles, args.CurseId)
	if err != nil {
		if err == ErrNoCurseId || err == ErrNoCurseUpload {
			logGroup.Verbose("Skipping CurseForge upload")
			return nil
		}
		if err == ErrInvalidCurseId {
			logGroup.Warn("Skipping CurseForge upload: the Curse project ID must be numeric (got %q)", curseIdValue(args.CurseId, tocFiles))
			return nil
		}
		return err
	}

	var releaseType curseReleaseType
	switch args.ReleaseType {
	case "alpha":
		releaseType = AlphaRelease
	case "beta":
		releaseType = BetaRelease
	case "release":
		releaseType = Release
	default:
		logGroup.Warn("Invalid release type: %s, defaulting to alpha", args.ReleaseType)
		releaseType = AlphaRelease
	}

	curseUpload := curseUpload{
		projectId:   curseId,
		uploadUrl:   fmt.Sprintf("%sprojects/%s/upload-file", curseApiUrl, curseId),
		zipFile:     args.ZipPath,
		displayName: args.FileLabel,
		changelog:   args.Changelog,
		releaseType: releaseType,
		logGroup:    logGroup,
	}

	if err := curseUpload.lookupCurseToken(); err != nil {
		logGroup.Info("Skipping CurseForge upload: %s", err)
		return nil
	}

	gameVersions := toc.GetGameVersions()

	if err := curseUpload.validateGameVersions(gameVersions); err != nil {
		logGroup.Error("Could not validate game versions: %v", err)
		return err
	}

	if err := curseUpload.preparePayload(pkgMeta); err != nil {
		return err
	}

	if err := curseUpload.upload(); err != nil {
		return err
	}

	return nil
}

func RunUploadCurse() error {
	prepPayload, err := prepareUpload()
	if err != nil {
		return err
	}
	defer prepPayload.cleanup()

	tocFile := prepPayload.toc
	changelog := prepPayload.changelog

	pkgMeta := &pkg.PkgMeta{}

	curseArgs := UploadCurseArgs{
		TocFiles:    []*toc.Toc{tocFile},
		ZipPath:     UploadParams.Input,
		FileLabel:   UploadParams.Label,
		PkgMeta:     pkgMeta,
		Changelog:   changelog,
		ReleaseType: UploadParams.ReleaseType,
		CurseId:     UploadCurseParams.CurseId,
	}

	err = UploadToCurse(curseArgs)
	if err != nil {
		logger.Error("Could not upload to curse: %v", err)
		return err
	}

	return nil
}
