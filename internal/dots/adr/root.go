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
