package skx

import (
	"path/filepath"
	"sort"
	"strings"
)

// PromptSummary is one catalog row emitted by `skx list`.
type PromptSummary struct {
	Name     string
	Path     string
	Role     string
	Desc     string
	Pipeline []string
	Internal bool
}

// ListPrompts returns every prompt under dir, including internal (dot-prefixed)
// prompts, sorted by name. Parsing errors are returned rather than skipped so
// the catalog never silently omits a file.
func ListPrompts(dir string) ([]PromptSummary, error) {
	files, err := CollectMarkdown(dir)
	if err != nil {
		return nil, err
	}
	out := make([]PromptSummary, 0, len(files))
	for _, f := range files {
		p, err := LoadPrompt(f)
		if err != nil {
			return nil, err
		}
		name := strings.TrimSuffix(filepath.Base(f), filepath.Ext(f))
		out = append(out, PromptSummary{
			Name:     name,
			Path:     f,
			Role:     p.Role,
			Desc:     p.Desc,
			Internal: p.Internal,
			Pipeline: p.Pipeline,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].Path < out[j].Path
	})
	return out, nil
}
