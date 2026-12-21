package state

import "slices"

// Skip is the operator's hold on a queue item: it stays out of the queue until Unskip. GitHub never sees it.
type Skip struct {
	Repo    string   `json:"repo"`
	Kind    string   `json:"kind"`    // "spec" or "issues"
	Numbers []int    `json:"numbers"` // the spec, or the group's issues
	Titles  []string `json:"titles"`  // as they were when skipped, for the page
}

func (k Skip) same(repo, kind string, numbers []int) bool {
	return k.Repo == repo && k.Kind == kind && slices.Equal(k.Numbers, numbers)
}

// Skips is every skip, oldest first (a copy).
func (s *Store) Skips() []Skip {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Skip, len(s.f.Skips))
	for i, k := range s.f.Skips {
		k.Numbers, k.Titles = slices.Clone(k.Numbers), slices.Clone(k.Titles)
		out[i] = k
	}
	return out
}

// Skipped is every number skipped in repo, specs and issues alike.
func (s *Store) Skipped(repo string) []int {
	var ns []int
	for _, k := range s.Skips() {
		if k.Repo == repo {
			ns = append(ns, k.Numbers...)
		}
	}
	return ns
}

// AddSkip keeps k (once) and saves the file.
func (s *Store) AddSkip(k Skip) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if slices.ContainsFunc(s.f.Skips, func(x Skip) bool { return x.same(k.Repo, k.Kind, k.Numbers) }) {
		return nil
	}
	s.f.Skips = append(s.f.Skips, k)
	return s.save()
}

// RemoveSkip takes the skip off and saves the file; false when there was none.
func (s *Store) RemoveSkip(repo, kind string, numbers []int) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.f.Skips, func(x Skip) bool { return x.same(repo, kind, numbers) })
	if i < 0 {
		return false, nil
	}
	s.f.Skips = slices.Delete(s.f.Skips, i, i+1)
	return true, s.save()
}
