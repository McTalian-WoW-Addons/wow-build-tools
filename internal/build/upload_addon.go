package build

import (
	"fmt"
	"path/filepath"
	"sync"

	"github.com/McTalian/wow-build-tools/internal/changelog"
	"github.com/McTalian/wow-build-tools/internal/pkg"
	"github.com/McTalian/wow-build-tools/internal/repo"
	"github.com/McTalian/wow-build-tools/internal/toc"
	"github.com/McTalian/wow-build-tools/internal/upload"
)

type uploadToDistrosArgs struct {
	zipFilePath string
	fileLabel   string
	tocFiles    []*toc.Toc
	// The project ID flags: empty means the TOC's ID, "0" means no upload.
	curseId string
	wowiId  string
	wagoId  string
	pkgMeta *pkg.PkgMeta
	// Skips the CurseForge upload only, as the BigWigs packager's -L does.
	onlyLocalization bool
	cl               *changelog.Changelog
	releaseDir       string
	releaseType      string
	projectName      string
	projectVersion   string
	vR               repo.VcsRepo
	isNoLib          bool
	noLibFileName    string
	// Leaves CurseForge, WoWInterface and Wago to a later `upload --manifest`.
	leaveDistros bool
}

func writeUploadManifest(args *BuildArgs, u uploadToDistrosArgs) error {
	if args.UploadManifest == "" {
		return nil
	}
	if args.SkipZip {
		return fmt.Errorf("--uploadManifest needs the zip that --skipZip leaves out")
	}
	err := upload.WriteManifest(args.UploadManifest, upload.ManifestArgs{
		ZipPath:          u.zipFilePath,
		Label:            u.fileLabel,
		ProjectVersion:   u.projectVersion,
		ReleaseType:      u.releaseType,
		Changelog:        u.cl,
		PkgMeta:          u.pkgMeta,
		TocFiles:         u.tocFiles,
		CurseId:          u.curseId,
		WowiId:           u.wowiId,
		WagoId:           u.wagoId,
		OnlyLocalization: u.onlyLocalization,
	})
	if err != nil {
		return fmt.Errorf("could not write the upload manifest: %w", err)
	}
	return nil
}

func uploadToDistros(args uploadToDistrosArgs) (err error) {
	defer func() {
		if err != nil {
			l.Error("Error uploading to distributions: %v", err)
		}
	}()

	zipFilePath := args.zipFilePath
	fileLabel := args.fileLabel
	tocFiles := args.tocFiles
	pkgMeta := args.pkgMeta
	cl := args.cl
	releaseDir := args.releaseDir
	releaseType := args.releaseType
	projectName := args.projectName
	projectVersion := args.projectVersion
	vR := args.vR
	isNoLib := args.isNoLib
	noLibFileName := args.noLibFileName

	uploadsToAttempt := 4
	var uploadWGroup sync.WaitGroup
	uploadErrChan := make(chan error, uploadsToAttempt)
	uploadWGroup.Add(uploadsToAttempt)

	go func() {
		defer uploadWGroup.Done()
		curseArgs := upload.UploadCurseArgs{
			ZipPath:          zipFilePath,
			FileLabel:        fileLabel,
			TocFiles:         tocFiles,
			CurseId:          args.curseId,
			PkgMeta:          pkgMeta,
			Changelog:        cl,
			ReleaseType:      releaseType,
			OnlyLocalization: args.onlyLocalization,
			SkipUpload:       args.leaveDistros,
		}
		uploadErrChan <- upload.UploadToCurse(curseArgs)
	}()

	go func() {
		defer uploadWGroup.Done()
		wowiArgs := upload.UploadWowiArgs{
			TocFiles:       tocFiles,
			WowiId:         args.wowiId,
			ProjectVersion: projectVersion,
			ZipPath:        zipFilePath,
			FileLabel:      fileLabel,
			Changelog:      cl,
			ReleaseType:    releaseType,
			SkipUpload:     args.leaveDistros,
		}
		uploadErrChan <- upload.UploadToWowi(wowiArgs)
	}()

	go func() {
		defer uploadWGroup.Done()
		wagoArgs := upload.UploadWagoArgs{
			ZipPath:     zipFilePath,
			FileLabel:   fileLabel,
			TocFiles:    tocFiles,
			WagoId:      args.wagoId,
			Changelog:   cl,
			ReleaseType: releaseType,
			SkipUpload:  args.leaveDistros,
		}
		uploadErrChan <- upload.UploadToWago(wagoArgs)
	}()

	go func() {
		defer uploadWGroup.Done()
		githubArgs := upload.UploadGitHubArgs{
			ZipPaths:       []string{zipFilePath},
			ProjectName:    projectName,
			ProjectVersion: projectVersion,
			Repo:           vR,
			Changelog:      cl,
			ReleaseType:    releaseType,
		}
		if isNoLib {
			githubArgs.ZipPaths = append(githubArgs.ZipPaths, filepath.Join(releaseDir, noLibFileName+".zip"))
		}

		uploadErrChan <- upload.UploadToGitHub(githubArgs)
	}()

	uploadWGroup.Wait()
	close(uploadErrChan)

	// Collect errors
	errsEncountered := 0
	errStr := ""
	for e := range uploadErrChan {
		if e != nil {
			errsEncountered++
			errStr += fmt.Sprintf("\n  - %s", e.Error())
		}
	}

	if errsEncountered > 0 {
		err = fmt.Errorf("encountered %d errors while uploading to distributions:%s", errsEncountered, errStr)
	}

	return
}
