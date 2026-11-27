// Package search implements an in-memory fuzzy index over docset symbols.
package search

import (
	"runtime"
	"sort"
	"strings"
	"sync"

	"docview/internal/docset"
)

const (
	scoreMatch       = 16
	scoreConsecutive = 12
	scoreBoundary    = 14
	penaltyGap       = 2
	penaltyLead      = 1
	maxLeadPenalty   = 12
	bonusExact       = 1000
	bonusPrefix      = 60
	maxPatternLen    = 48
)

// Result is a ranked search hit.
type Result struct {
	DocsetID string `json:"docsetId"`
	Docset   string `json:"docset"`
	Name     string `json:"name"`
	Type     string `json:"type"`
	Path     string `json:"path"`
	Score    int    `json:"score"`
}

type item struct {
	lower string
	name  string
	ds    int
	entry int
}

// Index holds every entry of the active docsets, lowercased once.
type Index struct {
	docsets []*docset.Docset
	items   []item
	types   []map[string]bool // distinct entry types of each docset, for "type:" filters
}

// NewIndex builds an index over the entries of the given docsets.
func NewIndex(docsets []*docset.Docset) *Index {
	ix := &Index{docsets: docsets, types: make([]map[string]bool, len(docsets))}
	for di, d := range docsets {
		ix.types[di] = map[string]bool{}
		for ei, e := range d.Entries {
			ix.items = append(ix.items, item{lower: strings.ToLower(e.Name), name: e.Name, ds: di, entry: ei})
			ix.types[di][e.Type] = true
		}
	}
	return ix
}

// Len returns the number of indexed symbols.
func (ix *Index) Len() int { return len(ix.items) }

// Search returns up to limit results for query. A leading "prefix:" restricts
// the search to docsets whose keywords start with prefix. A following "type:"
// keeps only symbols of that type, so "py:class:Session" and "class:Session"
// both work. A prefix that names neither a docset nor a type is searched
// literally, which keeps queries like "std::vec" working.
func (ix *Index) Search(query string, limit int) []Result {
	query = strings.TrimSpace(query)
	var scope map[int]bool
	if prefix, rest, ok := strings.Cut(query, ":"); ok && !strings.ContainsAny(prefix, " .") {
		scope = map[int]bool{}
		for i, d := range ix.docsets {
			if d.Matches(prefix) {
				scope[i] = true
			}
		}
		if len(scope) > 0 {
			query = strings.TrimSpace(rest)
		} else {
			scope = nil
		}
	}

	var types map[string]bool
	if name, rest, ok := strings.Cut(query, ":"); ok && name != "" && !strings.ContainsAny(name, " .") {
		if found := ix.typesNamed(name, scope); len(found) > 0 {
			types = found
			query = strings.TrimSpace(rest)
		}
	}

	pattern := strings.ToLower(strings.ReplaceAll(query, " ", ""))
	if pattern == "" {
		return nil
	}
	if len(pattern) > maxPatternLen {
		pattern = pattern[:maxPatternLen]
	}

	top := ix.rank(pattern, scope, types, limit)

	out := make([]Result, 0, len(top))
	for _, t := range top {
		it := ix.items[t.idx]
		d := ix.docsets[it.ds]
		e := d.Entries[it.entry]
		out = append(out, Result{DocsetID: d.ID, Docset: d.Title, Name: e.Name, Type: e.Type, Path: e.Path, Score: t.score})
	}
	return out
}

// typesNamed returns the entry types, within the scoped docsets (all when scope
// is nil), that a "type:" filter called name selects. Aliases such as "func"
// match "Function"; the comparison ignores case.
func (ix *Index) typesNamed(name string, scope map[int]bool) map[string]bool {
	want := docset.NormalizeType(name)
	found := map[string]bool{}
	for di, set := range ix.types {
		if scope != nil && !scope[di] {
			continue
		}
		for typ := range set {
			if strings.EqualFold(typ, want) {
				found[typ] = true
			}
		}
	}
	return found
}

type scored struct {
	idx   int
	score int
}

// minParallel is the index size below which sharding costs more than it saves.
const minParallel = 20000

// rank scores every item, sharding the index across CPU cores, and returns the
// best limit candidates.
func (ix *Index) rank(pattern string, scope map[int]bool, types map[string]bool, limit int) []scored {
	workers := runtime.GOMAXPROCS(0)
	if len(ix.items) < minParallel {
		workers = 1
	}
	chunk := (len(ix.items) + workers - 1) / workers

	parts := make([][]scored, workers)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		lo, hi := w*chunk, min((w+1)*chunk, len(ix.items))
		wg.Add(1)
		go func() {
			defer wg.Done()
			buf := newScratch()
			top := make([]scored, 0, limit+1)
			for i := lo; i < hi; i++ {
				it := &ix.items[i]
				if scope != nil && !scope[it.ds] {
					continue
				}
				if types != nil && !types[ix.docsets[it.ds].Entries[it.entry].Type] {
					continue
				}
				if s, ok := buf.score(pattern, it.lower, it.name); ok {
					top = insertTop(top, scored{idx: i, score: s}, limit)
				}
			}
			parts[w] = top
		}()
	}
	wg.Wait()

	var merged []scored
	for _, p := range parts {
		merged = append(merged, p...)
	}
	sort.SliceStable(merged, func(a, b int) bool { return merged[a].score > merged[b].score })
	if len(merged) > limit {
		merged = merged[:limit]
	}
	return merged
}

// insertTop keeps the best limit candidates ordered by descending score.
func insertTop(top []scored, c scored, limit int) []scored {
	if len(top) == limit && c.score <= top[len(top)-1].score {
		return top
	}
	pos := sort.Search(len(top), func(i int) bool { return top[i].score < c.score })
	top = append(top, scored{})
	copy(top[pos+1:], top[pos:])
	top[pos] = c
	if len(top) > limit {
		top = top[:limit]
	}
	return top
}

type scratch struct {
	prev, cur []int
}

func newScratch() *scratch {
	return &scratch{prev: make([]int, 0, 64), cur: make([]int, 0, 64)}
}

const negInf = -1 << 30

// score ranks text against pattern using a Smith-Waterman style DP with word
// boundary and consecutive-match bonuses. ok is false when pattern is not a
// subsequence of text.
func (s *scratch) score(pattern, text, original string) (int, bool) {
	n, m := len(text), len(pattern)
	if m > n {
		return 0, false
	}
	// Cheap subsequence precheck rejects most candidates.
	pi := 0
	for i := 0; i < n && pi < m; i++ {
		if text[i] == pattern[pi] {
			pi++
		}
	}
	if pi < m {
		return 0, false
	}

	if cap(s.prev) < n {
		s.prev = make([]int, n)
		s.cur = make([]int, n)
	}
	prev, cur := s.prev[:n], s.cur[:n]

	for i := 0; i < m; i++ {
		// gap holds max over k <= j-2 of prev[k] minus the gap penalty
		// accumulated between k and j.
		gap := negInf
		for j := 0; j < n; j++ {
			cur[j] = negInf
			if text[j] == pattern[i] {
				bonus := scoreMatch + boundaryBonus(original, j)
				if i == 0 {
					lead := min(j*penaltyLead, maxLeadPenalty)
					cur[j] = bonus - lead
				} else {
					best := gap
					if j > 0 && prev[j-1] > negInf && prev[j-1]+scoreConsecutive > best {
						best = prev[j-1] + scoreConsecutive
					}
					if best > negInf {
						cur[j] = best + bonus
					}
				}
			}
			if i > 0 {
				if gap > negInf {
					gap -= penaltyGap
				}
				if j >= 1 && prev[j-1] > negInf && prev[j-1]-penaltyGap > gap {
					gap = prev[j-1] - penaltyGap
				}
			}
		}
		prev, cur = cur, prev
	}

	best := negInf
	for j := 0; j < n; j++ {
		if prev[j] > best {
			best = prev[j]
		}
	}
	if best == negInf {
		return 0, false
	}
	best -= n / 3 // prefer shorter names among equal matches
	switch {
	case text == pattern:
		best += bonusExact
	case strings.HasPrefix(text, pattern):
		best += bonusPrefix
	}
	return best, true
}

func boundaryBonus(original string, j int) int {
	if j == 0 {
		return scoreBoundary
	}
	prev, c := original[j-1], original[j]
	switch prev {
	case '.', '_', '-', '/', ':', ' ', '(':
		return scoreBoundary
	}
	if prev >= 'a' && prev <= 'z' && c >= 'A' && c <= 'Z' {
		return scoreBoundary
	}
	return 0
}
