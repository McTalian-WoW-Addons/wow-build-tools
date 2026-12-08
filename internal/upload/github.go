package upload

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/McTalian/wow-build-tools/internal/changelog"
	"github.com/McTalian/wow-build-tools/internal/github"
	"github.com/McTalian/wow-build-tools/internal/logger"
	wbtrelease "github.com/McTalian/wow-build-tools/internal/release"
	"github.com/McTalian/wow-build-tools/internal/repo"
	"github.com/McTalian/wow-build-tools/internal/toc"
)

// Default client used for production code
var defaultGitHubClient = github.NewDefaultClient()

func shouldSkip(repo repo.VcsRepo, client github.Client, logGroup *logger.LogGroup) bool {
	if !repo.IsGitHubHosted() {
		logGroup.Verbose("Repository is not hosted on GitHub, skipping")
		return true
	}

	if repo.GetCurrentTag() == "" {
		logGroup.Verbose("No current tag found, skipping")
		return true
	}

	if repo.GetGitHubSlug() == "" {
		logGroup.Verbose("No GitHub slug found, skipping")
		return true
	}

	if !client.IsTokenSet() {
		logGroup.Verbose("GITHUB_OAUTH not set, skipping")
		return true
	}

	return false
}

// draftReleases reports whether the release config in dir asks for draft
// releases. An unreadable config counts as yes, which keeps an existing draft
// from being passed over for a second, published release.
func draftReleases(dir string, logGroup *logger.LogGroup) bool {
	cfg, err := wbtrelease.LoadConfig(dir)
	if err != nil {
		logGroup.Warn("An existing draft release stays a draft, as the release config is unreadable: %v", err)
		return true
	}
	return cfg.DraftReleases()
}

// publishedWithAssets reports whether the release of the current tag is already
// published with release.json and every zip. With draft releases those were
// attached before publishing, so a build of the published release leaves it
// alone.
func publishedWithAssets(repo repo.VcsRepo, client github.Client, zipPaths []string) bool {
	if !wbtrelease.DraftsOptedIn(repo.GetRepoRoot()) {
		return false
	}
	// This lookup leaves drafts out. A failure is left to GetOrCreateRelease.
	release, err := client.GetRelease(repo.GetGitHubSlug(), repo.GetCurrentTag())
	if err != nil || release == nil {
		return false
	}
	attached := map[string]bool{}
	for _, a := range release.Assets {
		attached[a.Name] = a.State == "uploaded"
	}
	for _, path := range zipPaths {
		if !attached[filepath.Base(path)] {
			return false
		}
	}
	return attached["release.json"]
}

// GetOrCreateRelease updates the release of the current tag, or publishes one
// when there is none. With drafts, a draft release is found as well and stays a
// draft.
func GetOrCreateRelease(repo repo.VcsRepo, client github.Client, drafts, prerelease bool, changelogContents string, logGroup *logger.LogGroup) (release *github.GitHubRelease, err error) {
	lookUp := client.GetRelease
	if drafts {
		lookUp = client.FindRelease
	}
	release, err = lookUp(repo.GetGitHubSlug(), repo.GetCurrentTag())
	if err != nil && err != github.ErrReleaseNotFound {
		logGroup.Error("Could not get the release: %v", err)
		return
	}
	if err == github.ErrReleaseNotFound {
		payload := &github.GitHubReleasePayload{
			TagName:    repo.GetCurrentTag(),
			Name:       repo.GetCurrentTag(),
			Prerelease: prerelease,
			Body:       string(changelogContents),
			Draft:      false,
		}
		release, err = client.CreateRelease(repo.GetGitHubSlug(), *payload)
		if err != nil {
			logGroup.Error("Could not create the release: %v", err)
			return
		}
	} else {
		payload := github.GitHubReleasePayload{
			TagName:    repo.GetCurrentTag(),
			Name:       repo.GetCurrentTag(),
			Prerelease: prerelease,
			Body:       string(changelogContents),
			Draft:      drafts && release.Draft,
		}
		// A draft already has the release notes, which publishing shows.
		if payload.Draft && release.Body != "" {
			payload.Body = release.Body
		}
		err = release.UpdateRelease(payload)
		if err != nil {
			logGroup.Error("Could not update the release: %v", err)
			return
		}
	}

	return release, nil
}

type UploadGitHubArgs struct {
	ProjectName    string
	ProjectVersion string
	Repo           repo.VcsRepo
	ZipPaths       []string
	Changelog      *changelog.Changelog
	ReleaseType    string
}

func UploadToGitHub(args UploadGitHubArgs) error {
	logGroup := logger.NewLogGroup(fmt.Sprintf("%sUploading to GitHub", logger.GitHub))
	defer logGroup.Flush(true)
	var err error

	repo := args.Repo

	if shouldSkip(repo, defaultGitHubClient, logGroup) {
		return nil
	}

	if publishedWithAssets(repo, defaultGitHubClient, args.ZipPaths) {
		logGroup.Info("Release %s is published with its assets; leaving it as it is", repo.GetCurrentTag())
		return nil
	}

	var prerelease bool
	switch args.ReleaseType {
	case "release":
		prerelease = false
	case "alpha", "beta":
		prerelease = true
	default:
		logGroup.Warn("Invalid release type: %s, defaulting to prerelease", args.ReleaseType)
		prerelease = true
	}

	changelogPath := args.Changelog.PreExistingFilePath

	changelogContents, err := os.ReadFile(changelogPath)
	if err != nil {
		return err
	}

	drafts := draftReleases(repo.GetRepoRoot(), logGroup)
	release, err := GetOrCreateRelease(repo, defaultGitHubClient, drafts, prerelease, string(changelogContents), logGroup)
	if err != nil {
		logGroup.Error("Could not get or create the release: %v", err)
		return err
	}

	gameInterfaces := toc.GetGameFlavorInterfacesMap()

	releaseFileContents, err := defaultGitHubClient.GetReleaseMetadataContents(
		args.ProjectName,
		args.ProjectVersion,
		gameInterfaces,
		args.ZipPaths...,
	)
	if err != nil {
		logGroup.Error("Could not get the release metadata contents: %v", err)
		return err
	}

	tmpDir := os.TempDir()
	releaseFile, err := os.CreateTemp(tmpDir, "release-metadata-*.json")
	if err != nil {
		logGroup.Error("Could not create the release metadata file: %v", err)
		return err
	}
	defer func() {
		_ = releaseFile.Close()
		_ = os.Remove(releaseFile.Name())
	}()

	_, err = releaseFile.WriteString(releaseFileContents)
	if err != nil {
		logGroup.Error("Could not write the release metadata to the file: %v", err)
		return err
	}
	if err = releaseFile.Sync(); err != nil {
		logGroup.Error("Could not sync the release metadata file: %v", err)
		return err
	}

	zipNames := make([]string, len(args.ZipPaths))
	for i, zipPath := range args.ZipPaths {
		zipNames[i] = filepath.Base(zipPath)
	}

	type assetToUpload struct {
		FileName string
		FilePath string
	}

	assetsToUpload := []assetToUpload{
		{FileName: "release.json", FilePath: releaseFile.Name()},
	}

	for i, zipPath := range args.ZipPaths {
		assetsToUpload = append(assetsToUpload, assetToUpload{
			FileName: zipNames[i],
			FilePath: zipPath,
		})
	}

	var assetWg sync.WaitGroup
	assetErrChan := make(chan error, len(assetsToUpload))

	for _, asset := range assetsToUpload {
		assetWg.Add(1)
		go func(asset assetToUpload) {
			defer assetWg.Done()
			err := release.UploadAsset(asset.FileName, asset.FilePath, logGroup)
			if err != nil {
				assetErrChan <- fmt.Errorf("could not upload asset %s: %w", asset.FileName, err)
			}
		}(asset)
	}

	assetWg.Wait()
	close(assetErrChan)

	for err := range assetErrChan {
		logGroup.Error("Uploading asset failed: %v", err)
		return err
	}

	return nil
}
