package adr

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	ghindex "github.com/xbpk3t/docs-alfred/internal/gh/index"
)

// TopicKey is the stable data/gh topic identity.
type TopicKey struct {
	Tag   string `json:"tag"`
	Type  string `json:"type"`
	Topic string `json:"topic"`
}

func (k TopicKey) String() string {
	return k.Tag + "/" + k.Type + "/" + k.Topic
}

// Record is the subset of a data/gh topic-level record that dots adr prints.
type Record struct {
	Score *int   `json:"score,omitempty"`
	Date  string `json:"date"`
	Tpc   string `json:"tpc,omitempty"`
	Des   string `json:"des,omitempty"`
	URL   string `json:"url,omitempty"`
}

// Topic is a data/gh topic plus the nix short names its repo entries expose.
type Topic struct {
	Key      TopicKey
	Records  []Record
	NixNames []string
}

// Catalog is an index over data/gh topics.
type Catalog struct {
	Topics map[TopicKey]*Topic
	Nix    map[string][]TopicKey
}

// LoadCatalog loads all data/gh topics below ghDir.
func LoadCatalog(ghDir string) (*Catalog, error) {
	repos, err := ghindex.LoadConfigReposFromDir(ghDir)
	if err != nil {
		return nil, fmt.Errorf("load data/gh: %w", err)
	}

	return LoadCatalogFromRepos(repos), nil
}

// LoadRemoteCatalog loads the catalog from the published gh.yml artifact.
// The cache keeps its 24h TTL semantics from ghindex.Manager, so the
// 1.6MB download happens at most once a day.
func LoadRemoteCatalog(url, cachePath string) (*Catalog, error) {
	m := ghindex.NewManager(cachePath, url)
	if err := m.LoadWithCacheTTL(); err != nil {
		return nil, fmt.Errorf("load gh.yml %s: %w", url, err)
	}

	return LoadCatalogFromRepos(m.ConfigRepos()), nil
}

// LoadCatalogFromRepos indexes already-loaded gh config sections. It is the
// single catalog builder shared by the local and remote loaders.
func LoadCatalogFromRepos(repos ghindex.ConfigRepos) *Catalog {
	c := &Catalog{
		Topics: make(map[TopicKey]*Topic),
		Nix:    make(map[string][]TopicKey),
	}

	for _, cfg := range repos {
		if cfg == nil {
			continue
		}
		for i := range cfg.Topics {
			t := &cfg.Topics[i]
			key := TopicKey{Tag: cfg.Tag, Type: cfg.Type, Topic: t.Topic}

			topic := c.Topics[key]
			if topic == nil {
				topic = &Topic{Key: key}
				c.Topics[key] = topic
			}

			for _, r := range t.Record {
				topic.Records = append(topic.Records, Record{
					Date:  r.Date,
					Tpc:   deref(r.Tpc),
					Des:   deref(r.Des),
					URL:   deref(r.URL),
					Score: r.Score,
				})
			}

			for _, rp := range t.Repo {
				if rp.Nix == nil {
					continue
				}
				short := NixShort(*rp.Nix)
				if short == "" || containsString(topic.NixNames, short) {
					continue
				}
				topic.NixNames = append(topic.NixNames, short)
				c.Nix[short] = appendKey(c.Nix[short], key)
			}
		}
	}

	return c
}

// Lookup returns a topic by key.
func (c *Catalog) Lookup(k TopicKey) (*Topic, bool) {
	t, ok := c.Topics[k]

	return t, ok
}

// ResolveTopic resolves a selector ("topic" or "tag/type/topic") to a key.
func ResolveTopic(s string, d Defaults) (TopicKey, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return TopicKey{}, fmt.Errorf("empty topic")
	}

	parts := strings.Split(s, "/")
	switch len(parts) {
	case 1:
		return TopicKey{Tag: d.Tag, Type: d.Type, Topic: parts[0]}, nil
	case 3:
		if strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" || strings.TrimSpace(parts[2]) == "" {
			return TopicKey{}, fmt.Errorf("topic %q has an empty segment", s)
		}

		return TopicKey{Tag: parts[0], Type: parts[1], Topic: parts[2]}, nil
	default:
		return TopicKey{}, fmt.Errorf("topic %q must be <topic> or <tag>/<type>/<topic>", s)
	}
}

// ResolveTopics resolves selectors, preserving order and dropping duplicates.
// A bare selector first resolves under defaults; if that misses, a unique
// topic name elsewhere is accepted. Ambiguous names require tag/type/topic.
func (c *Catalog) ResolveTopics(selectors []string, d Defaults) ([]TopicKey, error) {
	var out []TopicKey
	seen := make(map[TopicKey]bool)
	for _, sel := range selectors {
		k, err := ResolveTopic(sel, d)
		if err != nil {
			return nil, err
		}
		if _, ok := c.Lookup(k); !ok {
			if strings.Contains(sel, "/") {
				return nil, fmt.Errorf("topic %s not found in gh.yml", k)
			}
			matches := c.findByTopic(sel)
			switch len(matches) {
			case 0:
				return nil, fmt.Errorf("topic %s not found in gh.yml", k)
			case 1:
				k = matches[0]
			default:
				names := make([]string, 0, len(matches))
				for _, m := range matches {
					names = append(names, m.String())
				}
				return nil, fmt.Errorf("topic %q is ambiguous: %s (use tag/type/topic)", sel, strings.Join(names, ", "))
			}
		}
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, k)
	}

	return out, nil
}

func (c *Catalog) findByTopic(topic string) []TopicKey {
	var out []TopicKey
	for k := range c.Topics {
		if k.Topic == topic {
			out = append(out, k)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })

	return out
}

// ResolvePkg resolves a nix package/option name to record-bearing topics.
func (c *Catalog) ResolvePkg(name string) ([]TopicKey, error) {
	short := NormalizePkg(name)
	if short == "" {
		return nil, fmt.Errorf("empty package name")
	}

	keys := c.Nix[short]
	if len(keys) == 0 {
		return nil, fmt.Errorf("no gh.yml topic lists nix package %q", short)
	}

	var out []TopicKey
	seen := make(map[TopicKey]bool)
	for _, k := range keys {
		if seen[k] {
			continue
		}
		t, ok := c.Lookup(k)
		if !ok || len(t.Records) == 0 {
			continue
		}
		seen[k] = true
		out = append(out, k)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("nix package %q maps to topics without records", short)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })

	return out, nil
}

// NormalizePkg normalizes package/option names the same way data/gh nix URLs
// are shortened (last path segment, last dotted component, lower-case).
func NormalizePkg(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	for _, prefix := range []string{"pkgs.", "services.", "programs.", "inputs."} {
		s = strings.TrimPrefix(s, prefix)
	}
	if i := strings.LastIndex(s, "."); i >= 0 {
		s = s[i+1:]
	}

	return strings.TrimSpace(s)
}

// NixShort mirrors ghdata.extractNixShort without importing the data-cli-only
// helper: last path segment, then last dotted component, lower-case.
func NixShort(nixURL string) string {
	s := strings.TrimSpace(nixURL)
	if i := strings.LastIndex(s, "/"); i >= 0 {
		s = s[i+1:]
	}
	if i := strings.LastIndex(s, "."); i >= 0 {
		s = s[i+1:]
	}

	return strings.ToLower(strings.TrimSpace(s))
}

// Tags returns the distinct tag names present in the catalog, sorted.
// A tag exists in gh.yml only if at least one of its topics has content, so
// this is the knowledge-side superset that dots category dirs are checked
// against.
func (c *Catalog) Tags() []string {
	seen := make(map[string]bool, len(c.Topics))
	for k := range c.Topics {
		seen[k.Tag] = true
	}
	out := make([]string, 0, len(seen))
	for tag := range seen {
		out = append(out, tag)
	}
	sort.Strings(out)

	return out
}

// SortedTopics returns the catalog's topics sorted by key.
func (c *Catalog) SortedTopics() []*Topic {
	out := make([]*Topic, 0, len(c.Topics))
	for _, t := range c.Topics {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key.String() < out[j].Key.String() })

	return out
}

// DocsGHPath returns <docsRoot>/data/gh.
func DocsGHPath(docsRoot string) string {
	return filepath.Join(docsRoot, "data", "gh")
}

func deref[T ~*string](p T) string {
	if p == nil {
		return ""
	}

	return *p
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}

	return false
}

func appendKey(list []TopicKey, k TopicKey) []TopicKey {
	for _, v := range list {
		if v == k {
			return list
		}
	}

	return append(list, k)
}
