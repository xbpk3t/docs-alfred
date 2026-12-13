package cmd

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"
	df "github.com/xbpk3t/docs-alfred/internal/docs/dotfiles"
	"github.com/xbpk3t/docs-alfred/pkg/checkutil"
	"github.com/xbpk3t/docs-alfred/pkg/output"
)

const cmdDotfiles = "dotfiles"

type dotfilesFlags struct {
	path    string
	dataDir string
}

func newDotfilesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   cmdDotfiles,
		Short: "Dotfiles consistency commands",
	}

	cmd.AddCommand(newDotfilesCheckCmd())

	return cmd
}

// ---------------------------------------
// dotfiles check — category-directory alignment
// ---------------------------------------

func newDotfilesCheckCmd() *cobra.Command {
	var flags dotfilesFlags

	cmd := &cobra.Command{
		Use:   cmdCheck,
		Short: "Check dots category directories against data/gh tags (directory names only)",
		Long: `Check dots category directories against data/gh tags.

Only the first-level directories under dots' home/base and home/core are
compared with the tag directories under data/gh. Package names, nixpkgs
attributes and installation facts are out of scope: the deployment axis and
the knowledge axis do not share that granularity.

Direction: data/gh is the knowledge superset. A dots category without a
data/gh tag is an error; a data/gh tag without a dots category is normal.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runDotfilesCheck(flags.path, flags.dataDir, output.GetFormat(cmd))
		},
	}
	cmd.Flags().StringVar(&flags.path, "path", cmdDotfiles, "dotfiles path")
	cmd.Flags().StringVar(&flags.dataDir, "data-dir", "data/gh", "data/gh path")

	return cmd
}

func runDotfilesCheck(dotfilesPath, dataDir, format string) error {
	format, err := output.NormalizeFormat(format, output.FormatText, output.FormatText, output.FormatJSON)
	if err != nil {
		return err
	}

	dfCats, err := df.LoadDotfilesCategories(dotfilesPath)
	if err != nil {
		return err
	}
	if len(dfCats) == 0 {
		return fmt.Errorf("no category dirs under %s/home/{base,core}", dotfilesPath)
	}

	ghCats, err := df.LoadGHCategories(dataDir)
	if err != nil {
		return err
	}
	if len(ghCats) == 0 {
		return fmt.Errorf("no tag dirs under %s", dataDir)
	}

	catDiff := df.DiffCategories(ghCats, dfCats)
	result := df.NewResult(&catDiff)

	if err := df.WriteOutput(format, result); err != nil {
		return err
	}

	if checkutil.HasErrors(result.Issues) {
		return errors.New("dotfiles check failed")
	}

	return nil
}
