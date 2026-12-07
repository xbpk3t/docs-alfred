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
	Date  string `json:"date"`
	Tpc   string `json:"tpc,omitempty"`
	Des   string `json:"des,omitempty"`
	URL   string `json:"url,omitempty"`
	Score *int   `json:"score,omitempty"`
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
	Records int    `json:"records"`
	Latest  string `json:"latest,omitempty"`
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
			records = append(records, RecordOutput{
				Date:  r.Date,
				Tpc:   r.Tpc,
				Des:   r.Des,
				URL:   r.URL,
				Score: r.Score,
			})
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

	keys := make([]TopicKey, 0)
	seen := make(map[TopicKey]bool)
	res := &Result{Topics: []TopicOutput{}}

	addTopics := func(topics []string, defaults Defaults) error {
		for _, raw := range topics {
			k, err := ResolveTopic(raw, defaults)
			if err != nil {
				return err
			}
			if !seen[k] {
				seen[k] = true
				keys = append(keys, k)
			}
		}

		return nil
	}

	for _, p := range paths {
		abs, err := resolveInputPath(dotsRoot, p)
		if err != nil {
			return nil, err
		}
		rel, err := filepath.Rel(dotsRoot, abs)
		if err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
			return nil, fmt.Errorf("%s is outside dots root %s", p, dotsRoot)
		}
		rel = filepath.ToSlash(rel)

		info, err := os.Stat(abs)
		if err != nil {
			return nil, err
		}

		if info.IsDir() {
			err := walkUnder(dotsRoot, abs, func(relPath string) error {
				if !m.IsScope(relPath) {
					return nil
				}
				if m.IsExcluded(relPath) {
					res.Matches = append(res.Matches, PathMatch{Path: relPath, Excluded: true})
					return nil
				}
				_, topics, err := m.MatchRule(relPath)
				if err != nil {
					return err
				}
				if len(topics) == 0 {
					return fmt.Errorf("%s is in L1 scope but has no rule", relPath)
				}
				res.Matches = append(res.Matches, PathMatch{Path: relPath, Topics: topics})
				return addTopics(topics, m.Defaults)
			})
			if err != nil {
				return nil, err
			}
			continue
		}

		if !m.IsScope(rel) {
			return nil, fmt.Errorf("%s is outside L1 scope (L2 is deferred; use dots adr --pkg <name> or dots adr <topic>)", rel)
		}
		if m.IsExcluded(rel) {
			res.Matches = append(res.Matches, PathMatch{Path: rel, Excluded: true})
			continue
		}
		_, topics, err := m.MatchRule(rel)
		if err != nil {
			return nil, err
		}
		if len(topics) == 0 {
			return nil, fmt.Errorf("%s is in L1 scope but has no rule", rel)
		}
		res.Matches = append(res.Matches, PathMatch{Path: rel, Topics: topics})
		if err := addTopics(topics, m.Defaults); err != nil {
			return nil, err
		}
	}

	if len(keys) == 0 {
		if len(res.Matches) == 0 {
			return nil, fmt.Errorf("no ADR topics matched %s", strings.Join(paths, ", "))
		}
		// Only excluded files matched: a valid "no ADR expected" result.
		return res, nil
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].String() < keys[j].String() })
	res.Topics = BuildResult(keys, cat, "").Topics

	return res, nil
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
