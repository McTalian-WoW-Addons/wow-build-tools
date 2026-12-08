/*
Copyright © 2025 Rob "McTalian" Anderson

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in
all copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN
THE SOFTWARE.
*/
package cmd

import (
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/McTalian/wow-build-tools/internal/build"
)

// buildCmd represents the build command
var buildCmd = &cobra.Command{
	Use:   "build",
	Short: "Builds a World of Warcraft addon",
	Long:  `This command packages the addon as specified via a pkgmeta file.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		return build.Build(build.BuildParams)
	},
}

func init() {
	rootCmd.AddCommand(buildCmd)

	buildCmd.PersistentPreRunE = func(cmd *cobra.Command, args []string) error {
		err := rootCmd.PersistentPreRunE(cmd, args)
		if err != nil {
			return err
		}
		if cmd.Flags().Changed("topDir") && !cmd.Flags().Changed("releaseDir") {
			build.BuildParams.ReleaseDir = filepath.Join(build.BuildParams.TopDir, ".release")
		}
		return nil
	}

	buildCmd.Flags().SortFlags = false

	buildCmd.PersistentFlags().StringVarP(&build.BuildParams.TopDir, "topDir", "t", ".", "The top level directory of the addon")
	buildCmd.PersistentFlags().StringVarP(&build.BuildParams.ReleaseDir, "releaseDir", "r", build.BuildParams.TopDir+string(os.PathSeparator)+".release", "The directory to output the release files.")
	buildCmd.Flags().StringVarP(&build.BuildParams.PkgmetaFile, "pkgmetaFile", "m", "", "Set the pkgmeta file to use. (Defaults to {topDir}/pkgmeta.yml, {topDir}/pkgmeta.yaml, or {topDir}/.pkgmeta if one exists.)")
	buildCmd.Flags().BoolVarP(&build.BuildParams.KeepPackageDir, "keepPackageDir", "o", false, "Keep existing package directory, overwriting its contents.")
	buildCmd.Flags().BoolVarP(&build.BuildParams.CreateNoLib, "createNoLib", "s", false, "Create a stripped-down \"nolib\" package.")
	buildCmd.Flags().StringVarP(&build.BuildParams.CurseId, "curseId", "p", "", "Set the CurseForge project ID for uploading and the license-output download. (Defaults to the TOC value; use 0 to unset it)")
	buildCmd.Flags().StringVarP(&build.BuildParams.WowiId, "wowiId", "w", "", "Set the WoWInterface project ID for uploading. (Use 0 to unset the TOC value)")
	buildCmd.Flags().StringVarP(&build.BuildParams.WagoId, "wagoId", "a", "", "Set the Wago project ID for uploading. (Use 0 to unset the TOC value)")
	buildCmd.Flags().BoolVarP(&build.BuildParams.SkipCopy, "skipCopy", "c", false, "Skip copying the files to the output directory.")
	buildCmd.Flags().BoolVar(&build.BuildParams.SkipChangelog, "skipChangelog", false, "Skip changelog generation.")
	buildCmd.Flags().BoolVarP(&build.BuildParams.SkipExternals, "skipExternals", "e", false, "Skip fetching externals.")
	buildCmd.Flags().BoolVarP(&build.BuildParams.ForceExternals, "forceExternals", "E", false, "Force fetching externals, bypassing the cache.")
	buildCmd.Flags().DurationVar(&build.BuildParams.ExternalsCacheTTL, "externalsCacheTTL", 24*time.Hour, "How long a cached svn/git external checkout is considered fresh before an update is attempted (e.g. 24h, 168h). Ignored if --forceExternals is set.")
	buildCmd.Flags().BoolVarP(&build.BuildParams.SkipZip, "skipZip", "z", false, "Skip zipping the package (and uploading).")
	buildCmd.Flags().BoolVarP(&build.BuildParams.SkipUpload, "skipUpload", "d", false, "Skip uploading.")
	buildCmd.Flags().StringVar(&build.BuildParams.UploadManifest, "uploadManifest", "", "Write what `upload --manifest` needs to this file, next to the zip, and leave the CurseForge, WoWInterface and Wago uploads to it.")
	buildCmd.PersistentFlags().BoolVar(&build.BuildParams.ForceAlpha, "force-alpha", false, "Force alpha build type and bypass git/tag auto-detection.")
	buildCmd.PersistentFlags().BoolVar(&build.BuildParams.ForceBeta, "force-beta", false, "Force beta build type and bypass git/tag auto-detection.")
	buildCmd.PersistentFlags().BoolVar(&build.BuildParams.ForceRelease, "force-release", false, "Force release build type (all build-type tokens off) and bypass git/tag auto-detection. Meant for verifying the release package; combine with --skipUpload.")
	buildCmd.PersistentFlags().BoolVar(&build.BuildParams.ForceDev, "force-dev", false, "Force dev build type (enables @debug@ tokens) and bypass git/tag auto-detection.")
	buildCmd.Flags().StringVarP(&build.BuildParams.NameTemplate, "nameTemplate", "n", "", "Set the name template to use for the release file. Use \"-n help\" for more info.")
	buildCmd.Flags().BoolVarP(&build.BuildParams.SkipLocalization, "skipLocalization", "l", false, "Has no effect: build does no @localization@ keyword replacement to skip.")
	buildCmd.Flags().BoolVarP(&build.BuildParams.OnlyLocalization, "onlyLocalization", "L", false, "Skip the upload to CurseForge. The other uploads still run. build does not do @localization@ keyword replacement.")
	buildCmd.Flags().BoolVarP(&build.BuildParams.SplitToc, "splitToc", "S", false, "Create a package supporting multiple game types from a single TOC file.")
	buildCmd.Flags().BoolVarP(&build.BuildParams.UnixLineEndings, "unixLineEndings", "u", false, "Use Unix line endings in TOC and XML files.")
	buildCmd.Flags().StringVarP(&build.BuildParams.GameVersion, "gameVersion", "g", "", "Set the game version to use for uploading.")

	buildCmd.MarkFlagsMutuallyExclusive("force-alpha", "force-beta", "force-dev", "force-release")
}
