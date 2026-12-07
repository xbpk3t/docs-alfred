// Package adr implements `dots adr`: resolving dots architecture paths to
// data/gh topics and printing their topic-level records.
package adr

import (
	"fmt"
	"os"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
	yaml "github.com/goccy/go-yaml"
)

// Map is the dots-side L1 ADR map (.github/workspace/adr-map.yml).
type Map struct {
	Defaults Defaults `yaml:"defaults"`
	Scope    []string `yaml:"scope"`
	Rules    []Rule   `yaml:"rules"`
	Exclude  []string `yaml:"exclude"`
	Version  int      `yaml:"version"`
}

// Defaults supplies tag/type for bare topic names in rules.
type Defaults struct {
	Tag  string `yaml:"tag"`
	Type string `yaml:"type"`
}

// Rule maps one or more dots path globs to one or more data/gh topics.
type Rule struct {
	Paths  []string `yaml:"paths"`
	Topics []string `yaml:"topics"`
}

// LoadMap reads and validates a map file.
func LoadMap(path string) (*Map, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read adr map %s: %w", path, err)
	}

	var m Map
	if err := yaml.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("parse adr map %s: %w", path, err)
	}
	if err := m.Validate(); err != nil {
		return nil, fmt.Errorf("invalid adr map %s: %w", path, err)
	}

	return &m, nil
}

// Validate checks the map's shape. It deliberately does not consult data/gh;
// topic existence is checked by Check or when resolving.
func (m *Map) Validate() error {
	if m == nil {
		return fmt.Errorf("map is nil")
	}
	if m.Version != 1 {
		return fmt.Errorf("unsupported version %d (want 1)", m.Version)
	}
	if strings.TrimSpace(m.Defaults.Tag) == "" || strings.TrimSpace(m.Defaults.Type) == "" {
		return fmt.Errorf("defaults.tag and defaults.type are required")
	}
	if len(m.Scope) == 0 {
		return fmt.Errorf("scope is empty")
	}
	if err := validateGlobs(m.Scope); err != nil {
		return fmt.Errorf("scope %w", err)
	}
	if len(m.Rules) == 0 {
		return fmt.Errorf("rules is empty")
	}
	for i, r := range m.Rules {
		if err := validateRule(r, m.Defaults); err != nil {
			return fmt.Errorf("rules[%d]: %w", i, err)
		}
	}
	for _, g := range m.Exclude {
		if err := validateGlob(g); err != nil {
			return fmt.Errorf("exclude %q: %w", g, err)
		}
	}

	return nil
}

func validateGlobs(globs []string) error {
	for _, g := range globs {
		if err := validateGlob(g); err != nil {
			return fmt.Errorf("%q: %w", g, err)
		}
	}

	return nil
}

func validateRule(r Rule, d Defaults) error {
	if len(r.Paths) == 0 {
		return fmt.Errorf("paths is empty")
	}
	if len(r.Topics) == 0 {
		return fmt.Errorf("topics is empty")
	}
	if err := validateGlobs(r.Paths); err != nil {
		return fmt.Errorf("paths %w", err)
	}
	for _, t := range r.Topics {
		if _, err := ResolveTopic(t, d); err != nil {
			return fmt.Errorf("topics: %w", err)
		}
	}

	return nil
}

func validateGlob(g string) error {
	g = strings.TrimSpace(g)
	if g == "" {
		return fmt.Errorf("empty pattern")
	}
	if strings.HasPrefix(g, "/") || g == ".." || strings.HasPrefix(g, "../") || strings.Contains(g, "/../") {
		return fmt.Errorf("pattern must be relative to the dots root")
	}
	if !doublestar.ValidatePattern(g) {
		return fmt.Errorf("invalid pattern")
	}

	return nil
}

type globScore struct {
	literal  int
	segments int
}

func scoreGlob(g string) globScore {
	literal := 0
	for _, r := range g {
		switch r {
		case '*', '?', '[', ']', '{', '}':
		default:
			literal++
		}
	}

	return globScore{literal: literal, segments: strings.Count(g, "/")}
}

// better reports -1/0/1 for a vs b.
func better(a, b globScore) int {
	switch {
	case a.literal > b.literal:
		return -1
	case a.literal < b.literal:
		return 1
	}
	switch {
	case a.segments > b.segments:
		return -1
	case a.segments < b.segments:
		return 1
	}

	return 0
}

// MatchRule returns the rule index and topics for rel, using
// "most specific glob wins". Ties between different rules are errors.
// Excludes are handled by the caller.
func (m *Map) MatchRule(rel string) (int, []string, error) {
	bestRule := -1
	var bestScore globScore
	var bestTopics []string
	tie := false

	for i, r := range m.Rules {
		for _, g := range r.Paths {
			ok, err := doublestar.Match(g, rel)
			if err != nil {
				return -1, nil, fmt.Errorf("match %q: %w", g, err)
			}
			if !ok {
				continue
			}
			sc := scoreGlob(g)
			switch {
			case bestRule == -1 || better(sc, bestScore) < 0:
				bestRule = i
				bestScore = sc
				bestTopics = r.Topics
				tie = false
			case better(sc, bestScore) == 0 && i != bestRule:
				tie = true
			}
		}
	}
	if tie {
		return -1, nil, fmt.Errorf("ambiguous rules for %s (same specificity)", rel)
	}
	if bestRule == -1 {
		return -1, nil, nil
	}

	return bestRule, bestTopics, nil
}

// IsScope reports whether rel is inside the map's L1 scope.
func (m *Map) IsScope(rel string) bool {
	for _, g := range m.Scope {
		ok, _ := doublestar.Match(g, rel)
		if ok {
			return true
		}
	}

	return false
}

// IsExcluded reports whether rel matches an exclude glob.
func (m *Map) IsExcluded(rel string) bool {
	for _, g := range m.Exclude {
		ok, _ := doublestar.Match(g, rel)
		if ok {
			return true
		}
	}

	return false
}
