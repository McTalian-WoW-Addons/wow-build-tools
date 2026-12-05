package repo

import (
	"fmt"
	"strings"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// describeCandidates is how many tagged commits git describe compares.
const describeCandidates = 10

// commitGraph holds every commit reachable from a starting commit.
type commitGraph struct {
	newestFirst []plumbing.Hash
	parents     map[plumbing.Hash][]plumbing.Hash
}

func (gR *GitRepo) headGraph() (commitGraph, error) {
	graph := commitGraph{parents: map[plumbing.Hash][]plumbing.Hash{}}
	commits, err := gR.gitRepo.Log(&git.LogOptions{
		From:  gR.headRef.Hash(),
		Order: git.LogOrderCommitterTime,
	})
	if err != nil {
		return graph, fmt.Errorf("failed to get commit log: %w", err)
	}
	defer commits.Close()

	err = commits.ForEach(func(c *object.Commit) error {
		graph.newestFirst = append(graph.newestFirst, c.Hash)
		graph.parents[c.Hash] = c.ParentHashes
		return nil
	})
	if err != nil {
		return graph, fmt.Errorf("failed to iterate commits: %w", err)
	}
	return graph, nil
}

// countSince counts the commits that are not reachable from base, which must be
// part of the graph.
func (g commitGraph) countSince(base plumbing.Hash) int {
	reached := map[plumbing.Hash]bool{base: true}
	pending := []plumbing.Hash{base}
	for len(pending) > 0 {
		next := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		for _, parent := range g.parents[next] {
			if !reached[parent] {
				reached[parent] = true
				pending = append(pending, parent)
			}
		}
	}
	return len(g.newestFirst) - len(reached)
}

type description struct {
	tag   tagNameHash
	count int
}

// describe finds what "git describe --tags" would: of the tagged commits in the
// graph, the one with the fewest commits since it. Several tags on that commit
// are chosen between as for a tag on HEAD.
func (g commitGraph) describe(tags []tagNameHash) (description, bool) {
	tagged := map[plumbing.Hash][]tagNameHash{}
	for _, tag := range tags {
		tagged[tag.Hash] = append(tagged[tag.Hash], tag)
	}

	var best description
	candidates := 0
	for _, hash := range g.newestFirst {
		onCommit, ok := tagged[hash]
		if !ok {
			continue
		}
		if count := g.countSince(hash); candidates == 0 || count < best.count {
			best = description{tag: tagNameHash{Name: pickHeadTag(onCommit), Hash: hash}, count: count}
		}
		if candidates++; candidates == describeCandidates {
			break
		}
	}
	return best, candidates > 0
}

// describeUntagged versions a HEAD without a tag as the BigWigs packager does:
// from the nearest tag that is not an alpha, which is also the previous version.
// Failing that, from the nearest alpha, or the short hash, with no previous
// version.
func (gR *GitRepo) describeUntagged(tags []tagNameHash) (string, error) {
	graph, err := gR.headGraph()
	if err != nil {
		return "", err
	}
	shortHash := gR.headRef.Hash().String()[:7]
	format := func(d description) string {
		return fmt.Sprintf("%s-%d-g%s", d.tag.Name, d.count, shortHash)
	}

	nonAlpha := filterTags(tags, func(t tagNameHash) bool {
		return !isAlphaTag(strings.ToLower(t.Name))
	})
	if found, ok := graph.describe(nonAlpha); ok {
		gR.PreviousVersion = found.tag.Name
		gR.previousVersionHash = found.tag.Hash.String()
		return format(found), nil
	}
	if found, ok := graph.describe(tags); ok {
		return format(found), nil
	}
	return shortHash, nil
}
