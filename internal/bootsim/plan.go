package bootsim

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Session is one simulated client login: the addons that load on one TOC
// flavor, in load order.
type Session struct {
	Variant string // flavor suffix, or "base"
	Targets []Target
	Skipped []Skip
}

// Skip names an addon left out of a session and why.
type Skip struct {
	Addon  string
	Reason string
}

type selected struct {
	addon *Addon
	toc   AddonToc
	// specific is true when toc is the session flavor's own TOC rather than the
	// base fallback.
	specific bool
}

// PlanSessions decides which addons and TOCs load together and in what order.
// There is one session per TOC flavor found (plus one for base TOCs); an addon
// without a TOC for a flavor falls back to its base TOC.
//
// A required dependency that is not among addons is an error. One that is, but
// has no TOC for the session's flavor, is an error for a dependent that
// declares that flavor and skips a dependent only falling back to its base TOC.
// Every TOC must load in at least one session.
func PlanSessions(addons []*Addon) ([]Session, error) {
	byName := map[string]*Addon{}
	variants := map[string]string{} // flavor key -> display name
	for _, addon := range addons {
		byName[strings.ToLower(addon.Name)] = addon
		for flavor, t := range addon.Tocs {
			variants[flavor] = cmp.Or(variants[flavor], t.Suffix, baseFlavor)
		}
	}

	var sessions []Session
	loaded := map[string]bool{}
	for _, flavor := range slices.Sorted(maps.Keys(variants)) {
		session, err := planSession(addons, byName, flavor, variants[flavor])
		if err != nil {
			return nil, err
		}
		for _, target := range session.Targets {
			loaded[target.TocPath] = true
		}
		sessions = append(sessions, session)
	}

	return sessions, checkAllLoaded(addons, loaded)
}

func checkAllLoaded(addons []*Addon, loaded map[string]bool) error {
	for _, addon := range addons {
		for _, flavor := range slices.Sorted(maps.Keys(addon.Tocs)) {
			path := addon.Tocs[flavor].Path
			if !loaded[path] {
				return fmt.Errorf(
					"%s: %s would never load: its required dependencies have no TOC for the same flavor",
					addon.Name, path,
				)
			}
		}
	}
	return nil
}

func planSession(addons []*Addon, byName map[string]*Addon, flavor, variant string) (Session, error) {
	session := Session{Variant: variant}
	present := selectTocs(addons, flavor)

	// Skipping an addon can strand its own dependents, so repeat until stable.
	for changed := true; changed; {
		changed = false
		for _, name := range slices.Sorted(maps.Keys(present)) {
			entry := present[name]
			dep, err := unmetDependency(entry, byName, present)
			if err != nil {
				return session, err
			}
			if dep == "" {
				continue
			}
			if entry.specific {
				return session, fmt.Errorf(
					"%s: %s requires %s, which does not load on %s", entry.addon.Name, entry.toc.Path, dep, variant,
				)
			}
			session.Skipped = append(session.Skipped, Skip{
				Addon:  entry.addon.Name,
				Reason: fmt.Sprintf("required dependency %s does not load on %s", dep, variant),
			})
			delete(present, name)
			changed = true
		}
	}

	ordered, err := loadOrder(present)
	if err != nil {
		return session, err
	}
	for _, entry := range ordered {
		session.Targets = append(session.Targets, Target{Name: entry.addon.Name, TocPath: entry.toc.Path})
	}
	return session, nil
}

// selectTocs picks each addon's TOC for a flavor, keyed by lowercased name.
func selectTocs(addons []*Addon, flavor string) map[string]selected {
	present := map[string]selected{}
	for _, addon := range addons {
		t, specific := addon.Tocs[flavor]
		ok := specific
		if !specific {
			t, ok = addon.Tocs[baseFlavor]
		}
		if ok {
			present[strings.ToLower(addon.Name)] = selected{
				addon: addon, toc: t, specific: specific && flavor != baseFlavor,
			}
		}
	}
	return present
}

// isBuiltIn reports whether a dependency ships with the client.
func isBuiltIn(name string) bool {
	return strings.HasPrefix(strings.ToLower(name), "blizzard_")
}

// unmetDependency returns the first required dependency that was passed in but
// is not loading in this session. One that was never passed in is an error.
func unmetDependency(entry selected, byName map[string]*Addon, present map[string]selected) (string, error) {
	for _, dep := range entry.toc.Required {
		if isBuiltIn(dep) {
			continue
		}
		key := strings.ToLower(dep)
		if byName[key] == nil {
			return "", fmt.Errorf(
				"%s: missing required dependency %s (declared in %s); pass its directory with --topDir",
				entry.addon.Name, dep, entry.toc.Path,
			)
		}
		if _, ok := present[key]; !ok {
			return dep, nil
		}
	}
	return "", nil
}

// loadOrder sorts addons so dependencies load first, otherwise alphabetically.
// Optional dependencies only influence order, so they give way when they would
// close a cycle.
func loadOrder(present map[string]selected) ([]selected, error) {
	pending := slices.Sorted(maps.Keys(present))
	done := map[string]bool{}
	var ordered []selected

	waiting := func(deps []string) bool {
		return slices.ContainsFunc(deps, func(dep string) bool {
			key := strings.ToLower(dep)
			_, loads := present[key]
			return loads && !done[key]
		})
	}
	requiredMet := func(name string) bool { return !waiting(present[name].toc.Required) }
	allMet := func(name string) bool { return requiredMet(name) && !waiting(present[name].toc.Optional) }

	for len(pending) > 0 {
		next := slices.IndexFunc(pending, allMet)
		if next < 0 {
			next = slices.IndexFunc(pending, requiredMet)
		}
		if next < 0 {
			return nil, cycleError(present, done, pending[0])
		}
		name := pending[next]
		pending = slices.Delete(pending, next, next+1)
		done[name] = true
		ordered = append(ordered, present[name])
	}
	return ordered, nil
}

// cycleError follows unmet required dependencies from start until a name
// repeats. Every unloaded addon has one, so the walk always closes a cycle.
func cycleError(present map[string]selected, done map[string]bool, start string) error {
	var path []string
	seen := map[string]int{}
	for name := start; ; {
		if i, ok := seen[name]; ok {
			cycle := append(path[i:], present[name].addon.Name)
			return fmt.Errorf("dependency cycle: %s", strings.Join(cycle, " -> "))
		}
		seen[name] = len(path)
		path = append(path, present[name].addon.Name)
		for _, dep := range present[name].toc.Required {
			key := strings.ToLower(dep)
			if _, loads := present[key]; loads && !done[key] {
				name = key
				break
			}
		}
	}
}
