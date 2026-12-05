// Package commitlint parses conventional commit messages and lints them with
// the rule set WBT applies to pull request titles and commits.
//
// The rules are WBT's own, inspired by Angular and Conventional Commits. They
// are checked against what commitlint, as the Node validator in v1 ran it,
// reported for this repository's history and a set of edge cases
// (testdata/node_results.json, a frozen recording), but they are not a
// byte-for-byte copy of it.
// The tests list every case where the two differ.
package commitlint
