package release

// Entry is one change that release notes may list.
type Entry struct {
	// Type and Scope are empty when the change has no conventional header.
	Type        string
	Scope       string
	Description string
	Breaking    bool
	// Hash is the commit that introduced the change.
	Hash string
	// Message is the full commit message, including body and footers.
	Message string
}

// Plan is what a Strategy found for the pending release.
type Plan struct {
	// Bump is major, minor or patch, or "" when nothing triggers a release.
	Bump string
	// Entries holds every conventional or breaking change, including those
	// that trigger no release; choosing which to list is up to the release
	// notes. Commits that have no conventional header or breaking footer and
	// are not reverts are dropped, as is a revert together with the commit it
	// reverts when both are in the range.
	Entries []Entry
	// commits counts the commits examined, including dropped ones.
	commits int
}

// Strategy determines the pending release from the changes between baseRef and
// HEAD in the repository containing dir.
type Strategy interface {
	Plan(dir, baseRef string) (Plan, error)
}
