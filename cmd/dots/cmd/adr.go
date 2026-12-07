package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"github.com/xbpk3t/docs-alfred/internal/docs/adr"
	"github.com/xbpk3t/docs-alfred/pkg/output"
)

type adrFlags struct {
	docsRoot string
	dotsRoot string
	mapPath  string
	fromPath []string
	pkgs     []string
	list     bool
	check    bool
}

func newAdrCmd() *cobra.Command {
	flags := &adrFlags{}

	cmd := &cobra.Command{
		Use:   "adr [TOPIC...]",
		Short: "Read dots architecture decision records from docs data/gh",
		Long: `Read dots architecture decision records from docs data/gh topics.

Modes (exactly one, unless --list is omitted with no selector):

  dots adr <topic>...                 explicit topic (bare names default to infra/nixos)
  dots adr --from-path <path|dir>...  resolve L1 paths via the dots adr map
  dots adr --pkg <nixpkgs name>...    reverse-lookup a package/option to its topic
  dots adr --list                     list the map's L1 topics
  dots adr --check                    validate the map against the dots repo and data/gh

L2 (home/services) is deliberately deferred: use --pkg or an explicit topic.`,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAdr(cmd, args, flags)
		},
	}

	cmd.Flags().StringVar(&flags.docsRoot, "docs-root", "", "docs repo root (default: $DOCS_ROOT, cwd, ../docs, ~/Desktop/docs)")
	cmd.Flags().StringVar(&flags.dotsRoot, "dots-root", "", "dots repo root (default: $DOTS_ROOT, cwd git root)")
	cmd.Flags().StringVar(&flags.mapPath, "map", "", "adr map path (default: <dots-root>/.github/workspace/adr-map.yml)")
	cmd.Flags().StringSliceVar(&flags.fromPath, "from-path", nil, "resolve L1 path(s) or directory via the map")
	cmd.Flags().StringSliceVar(&flags.pkgs, "pkg", nil, "reverse-lookup nix package/option name(s)")
	cmd.Flags().BoolVar(&flags.list, "list", false, "list the map's L1 topics")
	cmd.Flags().BoolVar(&flags.check, "check", false, "validate the map and L1 coverage")

	return cmd
}

func runAdr(cmd *cobra.Command, args []string, flags *adrFlags) error {
	format, err := output.NormalizeFormat(output.GetFormat(cmd), output.FormatText, output.FormatText, output.FormatJSON)
	if err != nil {
		return err
	}

	if modeErr := checkAdrModes(flags, args); modeErr != nil {
		return modeErr
	}

	requireDots := flags.check || len(flags.fromPath) > 0 || (flags.list && flags.mapPath == "")
	dotsRoot, dotsErr := adr.ResolveDotsRoot(flags.dotsRoot)
	if dotsErr != nil {
		if requireDots {
			return dotsErr
		}
		dotsRoot = ""
	}

	docsRoot, err := adr.ResolveDocsRoot(flags.docsRoot, dotsRoot)
	if err != nil {
		return err
	}
	cat, err := adr.LoadCatalog(adr.DocsGHPath(docsRoot))
	if err != nil {
		return err
	}

	switch {
	case flags.check:
		return runAdrCheck(flags, format, dotsRoot, cat)
	case flags.list:
		return runAdrList(flags, format, dotsRoot, cat)
	case len(flags.fromPath) > 0:
		return runAdrFromPath(flags, format, dotsRoot, docsRoot, cat)
	case len(flags.pkgs) > 0:
		return runAdrPkgs(flags, format, docsRoot, cat)
	default:
		keys, err := cat.ResolveTopics(args, adr.Defaults{Tag: "infra", Type: "nixos"})
		if err != nil {
			return err
		}
		res := adr.BuildResult(keys, cat, docsRoot)
		return writeResult(format, res)
	}
}

func checkAdrModes(flags *adrFlags, args []string) error {
	modes := 0
	for _, set := range []bool{flags.list, flags.check, len(flags.fromPath) > 0, len(flags.pkgs) > 0, len(args) > 0} {
		if set {
			modes++
		}
	}
	if modes > 1 {
		return fmt.Errorf("choose exactly one of: TOPIC..., --from-path, --pkg, --list, --check")
	}
	if modes == 0 {
		flags.list = true
	}

	return nil
}

func runAdrList(flags *adrFlags, format, dotsRoot string, cat *adr.Catalog) error {
	m, err := loadMap(flags, dotsRoot)
	if err != nil {
		return err
	}
	res, err := adr.BuildList(m, cat)
	if err != nil {
		return err
	}
	return writeList(format, res)
}

func runAdrCheck(flags *adrFlags, format, dotsRoot string, cat *adr.Catalog) error {
	m, err := loadMap(flags, dotsRoot)
	if err != nil {
		return err
	}
	res, err := adr.Check(dotsRoot, m, cat)
	if err != nil {
		return err
	}
	if err := writeCheck(format, res); err != nil {
		return err
	}
	if !res.OK {
		return fmt.Errorf("adr check failed: %d error(s)", len(res.Errors))
	}
	return nil
}

func runAdrFromPath(flags *adrFlags, format, dotsRoot, docsRoot string, cat *adr.Catalog) error {
	m, err := loadMap(flags, dotsRoot)
	if err != nil {
		return err
	}
	res, err := adr.ResolvePaths(dotsRoot, flags.fromPath, m, cat)
	if err != nil {
		return err
	}
	res.DocsRoot = docsRoot
	return writeResult(format, res)
}

func runAdrPkgs(flags *adrFlags, format, docsRoot string, cat *adr.Catalog) error {
	keys := make([]adr.TopicKey, 0)
	seen := make(map[adr.TopicKey]bool)
	for _, name := range flags.pkgs {
		ks, err := cat.ResolvePkg(name)
		if err != nil {
			return err
		}
		for _, k := range ks {
			if !seen[k] {
				seen[k] = true
				keys = append(keys, k)
			}
		}
	}
	res := adr.BuildResult(keys, cat, docsRoot)
	return writeResult(format, res)
}

func loadMap(flags *adrFlags, dotsRoot string) (*adr.Map, error) {
	path := flags.mapPath
	if path == "" {
		if dotsRoot == "" {
			return nil, fmt.Errorf("--map or --dots-root is required for %s", "adr map")
		}
		path = adr.MapPath(dotsRoot)
	}

	return adr.LoadMap(path)
}

func writeResult(format string, res *adr.Result) error {
	if format == output.FormatJSON {
		return adr.WriteResultJSON(os.Stdout, res)
	}

	return adr.WriteResultText(os.Stdout, res)
}

func writeList(format string, res *adr.ListResult) error {
	if format == output.FormatJSON {
		return adr.WriteListJSON(os.Stdout, res)
	}

	return adr.WriteListText(os.Stdout, res)
}

func writeCheck(format string, res *adr.CheckResult) error {
	if format == output.FormatJSON {
		return adr.WriteCheckJSON(os.Stdout, res)
	}

	return adr.WriteCheckText(os.Stdout, res)
}
