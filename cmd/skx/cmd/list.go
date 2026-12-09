package cmd

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/xbpk3t/docs-alfred/cmd/skx/internal/skx"
)

func newListCmd(flags *rootFlags) *cobra.Command {
	return &cobra.Command{
		Use:   "list [dir]",
		Short: "List the prompt catalog (name, role, internal, desc, pipeline)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := targetOrDir(flags, args)
			if err := validateReferencesDir(dir); err != nil {
				return err
			}
			rows, err := skx.ListPrompts(dir)
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			for _, r := range rows {
				internal := ""
				if r.Internal {
					internal = "internal"
				}
				if _, err := fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", r.Name, r.Role, internal, r.Desc, strings.Join(r.Pipeline, ",")); err != nil {
					return err
				}
			}
			return nil
		},
	}
}
