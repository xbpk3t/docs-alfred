package adr

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// RecordOutput is one record in the JSON/text result.
type RecordOutput struct {
	Score *int   `json:"score,omitempty"`
	Date  string `json:"date"`
	Tpc   string `json:"tpc,omitempty"`
	Des   string `json:"des,omitempty"`
	URL   string `json:"url,omitempty"`
}

// TopicOutput is one topic with its records.
type TopicOutput struct {
	Tag     string         `json:"tag"`
	Type    string         `json:"type"`
	Topic   string         `json:"topic"`
	Records []RecordOutput `json:"records"`
}

// PathMatch records how one dots path resolved.
type PathMatch struct {
	Path     string   `json:"path"`
	Topics   []string `json:"topics,omitempty"`
	Excluded bool     `json:"excluded,omitempty"`
}

// Result is the output of a topic/package/path lookup.
type Result struct {
	DocsRoot string        `json:"docsRoot,omitempty"`
	Topics   []TopicOutput `json:"topics"`
	Matches  []PathMatch   `json:"matches,omitempty"`
}

// ListEntry is one row of `dots adr --list`.
type ListEntry struct {
	Tag     string `json:"tag"`
	Type    string `json:"type"`
	Topic   string `json:"topic"`
	Latest  string `json:"latest,omitempty"`
	Records int    `json:"records"`
}

// ListResult is the output of `dots adr --list`.
type ListResult struct {
	Topics []ListEntry `json:"topics"`
}

// BuildResult builds the output for keys, preserving key order.
func BuildResult(keys []TopicKey, cat *Catalog, docsRoot string) *Result {
	res := &Result{DocsRoot: docsRoot, Topics: make([]TopicOutput, 0, len(keys))}
	for _, k := range keys {
		t, ok := cat.Lookup(k)
		if !ok {
			continue
		}
		records := make([]RecordOutput, 0, len(t.Records))
		for _, r := range t.Records {
			records = append(records, RecordOutput(r))
		}
		sort.SliceStable(records, func(i, j int) bool { return records[i].Date > records[j].Date })
		res.Topics = append(res.Topics, TopicOutput{
			Tag:     k.Tag,
			Type:    k.Type,
			Topic:   k.Topic,
			Records: records,
		})
	}

	return res
}

// resolveInputPath turns a --from-path argument into an absolute path.
//
// Relative paths are resolved against the dots root first, so
// `dots adr --from-path lib/mihomo/client-config.nix` works from any CWD.
// If the path does not exist under the dots root, it falls back to the
// current working directory (useful for `--from-path .` from elsewhere).
func resolveInputPath(dotsRoot, p string) (string, error) {
	if filepath.IsAbs(p) {
		return filepath.Clean(p), nil
	}

	underRoot := filepath.Join(dotsRoot, p)
	if _, err := os.Stat(underRoot); err == nil {
		return underRoot, nil
	}

	return filepath.Abs(p)
}

// ResolvePaths resolves dots paths/directories to L1 topics.
func ResolvePaths(dotsRoot string, paths []string, m *Map, cat *Catalog) (*Result, error) {
	if len(paths) == 0 {
		return nil, fmt.Errorf("--from-path needs at least one path")
	}

	r := &pathResolver{
		dotsRoot: dotsRoot,
		m:        m,
		cat:      cat,
		res:      &Result{Topics: []TopicOutput{}},
		seen:     make(map[TopicKey]bool),
	}

	for _, p := range paths {
		abs, rel, err := r.locate(p)
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(abs)
		if err != nil {
			return nil, err
		}

		if info.IsDir() {
			err = walkUnder(dotsRoot, abs, func(relPath string) error {
				return r.handle(relPath, true)
			})
		} else {
			err = r.handle(rel, false)
		}
		if err != nil {
			return nil, err
		}
	}

	if len(r.keys) == 0 {
		if len(r.res.Matches) == 0 {
			return nil, fmt.Errorf("no ADR topics matched %s", strings.Join(paths, ", "))
		}
		// Only excluded files matched: a valid "no ADR expected" result.
		return r.res, nil
	}
	sort.Slice(r.keys, func(i, j int) bool { return r.keys[i].String() < r.keys[j].String() })
	r.res.Topics = BuildResult(r.keys, r.cat, "").Topics

	return r.res, nil
}

// pathResolver accumulates topics and matches across one ResolvePaths call.
type pathResolver struct {
	m        *Map
	cat      *Catalog
	res      *Result
	seen     map[TopicKey]bool
	dotsRoot string
	keys     []TopicKey
}

// locate resolves a --from-path argument to an absolute path and its
// dots-root-relative form.
func (r *pathResolver) locate(p string) (string, string, error) {
	abs, err := resolveInputPath(r.dotsRoot, p)
	if err != nil {
		return "", "", err
	}
	rel, err := filepath.Rel(r.dotsRoot, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
		return "", "", fmt.Errorf("%s is outside dots root %s", p, r.dotsRoot)
	}

	return abs, filepath.ToSlash(rel), nil
}

// handle records one dots-relative path. Out-of-scope paths are skipped when
// walking a directory and are an error when named explicitly.
func (r *pathResolver) handle(rel string, skipOutOfScope bool) error {
	if !r.m.IsScope(rel) {
		if skipOutOfScope {
			return nil
		}

		return fmt.Errorf("%s is outside L1 scope (L2 is deferred; use dots adr --pkg <name> or dots adr <topic>)", rel)
	}
	if r.m.IsExcluded(rel) {
		r.res.Matches = append(r.res.Matches, PathMatch{Path: rel, Excluded: true})

		return nil
	}
	_, topics, err := r.m.MatchRule(rel)
	if err != nil {
		return err
	}
	if len(topics) == 0 {
		return fmt.Errorf("%s is in L1 scope but has no rule", rel)
	}
	r.res.Matches = append(r.res.Matches, PathMatch{Path: rel, Topics: topics})

	return r.addTopics(topics)
}

func (r *pathResolver) addTopics(topics []string) error {
	for _, raw := range topics {
		k, err := ResolveTopic(raw, r.m.Defaults)
		if err != nil {
			return err
		}
		if !r.seen[k] {
			r.seen[k] = true
			r.keys = append(r.keys, k)
		}
	}

	return nil
}

// BuildList returns the unique topics referenced by the map, with counts.
func BuildList(m *Map, cat *Catalog) (*ListResult, error) {
	keys := make([]TopicKey, 0)
	seen := make(map[TopicKey]bool)
	for _, rule := range m.Rules {
		for _, raw := range rule.Topics {
			k, err := ResolveTopic(raw, m.Defaults)
			if err != nil {
				return nil, err
			}
			if _, ok := cat.Lookup(k); !ok {
				return nil, fmt.Errorf("topic %s not found in data/gh", k)
			}
			if !seen[k] {
				seen[k] = true
				keys = append(keys, k)
			}
		}
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].String() < keys[j].String() })

	res := &ListResult{Topics: make([]ListEntry, 0, len(keys))}
	for _, k := range keys {
		t, _ := cat.Lookup(k)
		res.Topics = append(res.Topics, ListEntry{
			Tag:     k.Tag,
			Type:    k.Type,
			Topic:   k.Topic,
			Records: len(t.Records),
			Latest:  latestDate(t.Records),
		})
	}

	return res, nil
}

func latestDate(records []Record) string {
	latest := ""
	for _, r := range records {
		if r.Date > latest {
			latest = r.Date
		}
	}

	return latest
}

func walkUnder(dotsRoot, base string, fn func(rel string) error) error {
	return filepath.WalkDir(base, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, relErr := filepath.Rel(dotsRoot, path)
		if relErr != nil {
			return relErr
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if shouldSkipDir(d.Name(), rel) {
				return filepath.SkipDir
			}

			return nil
		}

		return fn(rel)
	})
}
