package adr

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/xbpk3t/docs-alfred/pkg/gitutil"
)

// MapRelPath is the dots-side location of the L1 adr map.
const MapRelPath = ".github/workspace/adr-map.yml"

// ResolveDocsRoot resolves the docs repo root.
// Priority: flag > DOCS_ROOT > cwd (if it looks like docs) > dotsRoot/../docs
// > ~/Desktop/docs.
func ResolveDocsRoot(flag, dotsRoot string) (string, error) {
	if v := strings.TrimSpace(flag); v != "" {
		return validateDocsRoot(v, "--docs-root")
	}
	if v := strings.TrimSpace(os.Getenv("DOCS_ROOT")); v != "" {
		return validateDocsRoot(v, "DOCS_ROOT")
	}
	if cwd, err := os.Getwd(); err == nil && isDocsRoot(cwd) {
		return filepath.Abs(cwd)
	}
	if strings.TrimSpace(dotsRoot) != "" {
		candidate := filepath.Join(dotsRoot, "..", "docs")
		if isDocsRoot(candidate) {
			return filepath.Abs(candidate)
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		candidate := filepath.Join(home, "Desktop", "docs")
		if isDocsRoot(candidate) {
			return filepath.Abs(candidate)
		}
	}

	return "", fmt.Errorf("docs repo not found (set --docs-root or DOCS_ROOT, or run inside the docs repo)")
}

// ResolveDotsRoot resolves the dots repo root.
// Priority: flag > DOTS_ROOT > git root of cwd.
func ResolveDotsRoot(flag string) (string, error) {
	if v := strings.TrimSpace(flag); v != "" {
		return validateDotsRoot(v, "--dots-root")
	}
	if v := strings.TrimSpace(os.Getenv("DOTS_ROOT")); v != "" {
		return validateDotsRoot(v, "DOTS_ROOT")
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	root, err := gitutil.FindRepoRoot(cwd)
	if err != nil {
		return "", fmt.Errorf("not inside a git repo (set --dots-root or DOTS_ROOT): %w", err)
	}
	return validateDotsRoot(root, "cwd git root")
}

// MapPath returns the map path for a dots root.
func MapPath(dotsRoot string) string {
	return filepath.Join(dotsRoot, filepath.FromSlash(MapRelPath))
}

func validateDocsRoot(path, source string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if !isDocsRoot(abs) {
		return "", fmt.Errorf("%s: %s is not a docs repo (missing data/gh)", source, abs)
	}

	return abs, nil
}

func validateDotsRoot(path, source string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if !isDotsRoot(abs) {
		return "", fmt.Errorf("%s: %s is not the dots repo (missing flake.nix or hosts/lib)", source, abs)
	}

	return abs, nil
}

func isDocsRoot(path string) bool {
	// #nosec G703 -- path comes from --docs-root/DOCS_ROOT/cwd and is only
	// stat'ed to probe for the repo layout; nothing is read or written.
	info, err := os.Stat(filepath.Join(path, "data", "gh"))

	return err == nil && info.IsDir()
}

func isDotsRoot(path string) bool {
	if _, err := os.Stat(filepath.Join(path, "flake.nix")); err != nil { // #nosec G703 -- layout probe on the resolved dots root
		return false
	}
	for _, sub := range []string{"hosts", "lib", "modules", "topology.nix"} {
		if _, err := os.Stat(filepath.Join(path, sub)); err == nil { // #nosec G703 -- see above
			return true
		}
	}

	return false
}
