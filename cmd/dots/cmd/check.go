package cmd

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/xbpk3t/docs-alfred/internal/dots/adr"
	"github.com/xbpk3t/docs-alfred/internal/dots/dotfiles"
	"github.com/xbpk3t/docs-alfred/pkg/checkutil"
	"github.com/xbpk3t/docs-alfred/pkg/output"
)

type checkFlags struct {
	dotsRoot string
	mapPath  string
}

func newCheckCmd() *cobra.Command {
	flags := &checkFlags{}

	cmd := &cobra.Command{
		Use:   "check",
		Short: "Validate the dots repo against the published gh.yml catalog",
		Long: `Validate the dots repo against the published gh.yml catalog.

Two invariants, both one-directional (dots is the subset, gh.yml the superset):

  adr         every in-scope file is covered by the adr map, and every topic
              the map references exists in gh.yml
  categories  every home/{base,core} category dir has a matching gh.yml tag

Exits non-zero if either section fails.`,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCheck(cmd, flags)
		},
	}

	cmd.Flags().StringVar(&flags.dotsRoot, "dots-root", "", "dots repo root (default: $DOTS_ROOT, cwd git root)")
	cmd.Flags().StringVar(&flags.mapPath, "map", "", "adr map path (default: <dots-root>/.github/workspace/adr-map.yml)")

	return cmd
}

func runCheck(cmd *cobra.Command, flags *checkFlags) error {
	format, err := output.NormalizeFormat(output.GetFormat(cmd), output.FormatText, output.FormatText, output.FormatJSON)
	if err != nil {
		return err
	}

	dotsRoot, err := adr.ResolveDotsRoot(flags.dotsRoot)
	if err != nil {
		return err
	}

	cat, err := adr.LoadRemoteCatalog(adrCatalogURL, adrCatalogCache)
	if err != nil {
		return err
	}

	adrRes, err := checkAdrSection(dotsRoot, flags.mapPath, cat)
	if err != nil {
		return err
	}

	dfRes, err := checkCategorySection(dotsRoot, cat)
	if err != nil {
		return err
	}

	ok := adrRes.OK && !checkutil.HasErrors(dfRes.Issues)
	if format == output.FormatJSON {
		if err := output.WriteJSON(map[string]any{
			"ok":         ok,
			"adr":        adrRes,
			"categories": dotfiles.FormatJSON(dfRes),
		}); err != nil {
			return err
		}
	} else if _, err := fmt.Fprint(os.Stdout, formatSections(adrRes, dfRes)); err != nil {
		return err
	}

	if !ok {
		return errors.New("dots check failed")
	}

	return nil
}

func checkAdrSection(dotsRoot, mapPath string, cat *adr.Catalog) (*adr.CheckResult, error) {
	if mapPath == "" {
		mapPath = adr.MapPath(dotsRoot)
	}
	m, err := adr.LoadMap(mapPath)
	if err != nil {
		return nil, err
	}

	return adr.Check(dotsRoot, m, cat)
}

func formatSections(adrRes *adr.CheckResult, dfRes *dotfiles.DiffResult) string {
	var b strings.Builder
	b.WriteString("== adr ==\n")
	_ = adr.WriteCheckText(&b, adrRes)
	b.WriteString("== categories ==\n")
	b.WriteString(dotfiles.FormatText(dfRes))

	return b.String()
}

func checkCategorySection(dotsRoot string, cat *adr.Catalog) (*dotfiles.DiffResult, error) {
	dfCats, err := dotfiles.LoadDotfilesCategories(dotsRoot)
	if err != nil {
		return nil, err
	}
	if len(dfCats) == 0 {
		return nil, fmt.Errorf("no category dirs under %s/home/{base,core}", dotsRoot)
	}

	ghCats := cat.Tags()
	if len(ghCats) == 0 {
		return nil, errors.New("no tags in gh.yml")
	}

	catDiff := dotfiles.DiffCategories(ghCats, dfCats)

	return dotfiles.NewResult(&catDiff), nil
}
