package dotfiles

import (
	"fmt"
	"os"
	"strings"
)

// LoadGHCategories returns the tag directory names under data/gh.
func LoadGHCategories(ghDir string) ([]string, error) {
	entries, err := os.ReadDir(ghDir)
	if err != nil {
		return nil, fmt.Errorf("read gh dir %s: %w", ghDir, err)
	}
	var cats []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			cats = append(cats, e.Name())
		}
	}
	return cats, nil
}
