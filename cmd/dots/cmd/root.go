// Package cmd wires the dots CLI.
package cmd

import (
	"github.com/spf13/cobra"
	"github.com/xbpk3t/docs-alfred/pkg/output"
)

// Execute runs the dots root command.
func Execute() error {
	return newRootCmd().Execute()
}

func newRootCmd() *cobra.Command {
	var format string

	rootCmd := &cobra.Command{
		Use:           "dots",
		Short:         "Dots repo context commands",
		SilenceUsage:  true,
		SilenceErrors: true,
	}

	output.FormatFlag(rootCmd, &format, output.FormatText, []string{output.FormatText, output.FormatJSON}, "Output format: text or json")

	rootCmd.AddCommand(newAdrCmd())
	rootCmd.AddCommand(newCheckCmd())
	rootCmd.SetHelpCommand(&cobra.Command{Hidden: true})

	return rootCmd
}
