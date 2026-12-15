package dotfiles

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// LoadDotfilesCategories returns the category directory names under dots'
// home/base and home/core. Only the first level is considered: nested dirs
// (e.g. home/base/works/devops) are deployment sub-axes, not categories.
func LoadDotfilesCategories(root string) ([]string, error) {
	cats := make(map[string]bool)
	for _, sub := range []string{"home/base", "home/core"} {
		dir := filepath.Join(root, sub)
		entries, err := os.ReadDir(dir)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, fmt.Errorf("read %s: %w", dir, err)
		}
		for _, e := range entries {
			if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
				cats[e.Name()] = true
			}
		}
	}
	result := make([]string, 0, len(cats))
	for c := range cats {
		result = append(result, c)
	}
	return result, nil
}
