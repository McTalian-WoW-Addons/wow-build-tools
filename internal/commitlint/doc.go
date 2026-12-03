// Package commitlint parses conventional commit messages and lints them with
// the rule set WBT applies to pull request titles and commits.
//
// It reproduces what .github/scripts/release-validate.mjs gets from commitlint
// with this repo's commitlint.config.js, including quirks of the underlying
// parser, with one deliberate change: the "!" breaking marker is accepted.
// testdata/node_results.json records the Node results the tests compare
// against.
package commitlint
