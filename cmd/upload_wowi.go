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
	"errors"
	"fmt"
	"slices"

	"github.com/McTalian/wow-build-tools/internal/upload"
	"github.com/spf13/cobra"
)

// wowiCmd represents the wowi command
var wowiCmd = &cobra.Command{
	Use:   "wowi",
	Short: "Upload the specified file to WoWInterface",
	Long: `Upload the input zip file to WoWInterface.
	
	Input, label, and WoWInterface project ID are required.
	The WOWI_API_TOKEN environment variable must also be set.

	WoWInterface has no alpha or beta channel, so nothing is uploaded unless the
	release type is "release". Without --manifest, --release-type is required: alpha
	and beta are skipped.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		if uploadManifest != "" {
			return upload.RunUploadManifest(uploadManifest, upload.WowiDistro)
		}
		// The default, alpha, would skip the upload and still succeed.
		if !cmd.Flags().Changed("release-type") {
			return errors.New("--release-type is required: only a full release is uploaded to WoWInterface, so pass --release-type release (alpha and beta are skipped)")
		}
		// So would a typo.
		if !slices.Contains([]string{"release", "alpha", "beta"}, upload.UploadParams.ReleaseType) {
			return fmt.Errorf("unknown --release-type %q: use release, alpha or beta", upload.UploadParams.ReleaseType)
		}
		return upload.RunUploadWowi()
	},
}

func init() {
	uploadCmd.AddCommand(wowiCmd)

	// Here you will define your flags and configuration settings.

	// Cobra supports Persistent Flags which will work for this command
	// and all subcommands, e.g.:
	// wowiCmd.PersistentFlags().String("foo", "", "A help for foo")

	// Cobra supports local flags which will only run when this command
	// is called directly, e.g.:
	// wowiCmd.Flags().BoolP("toggle", "t", false, "Help message for toggle")
	wowiCmd.Flags().StringVarP(&upload.UploadWowiParams.WowiId, "wowiId", "w", "", "Set the WoW Interface project ID for uploading. (Use 0 to unset the TOC value)")
	wowiCmd.Flags().StringVar(&upload.UploadWowiParams.ProjectVersion, "project-version", "", "Set the project version for uploading")
	requireFlagsOrManifest(wowiCmd, "wowiId", "project-version")
}
