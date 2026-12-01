package cmd

import "github.com/spf13/cobra"

var (
	Version = "dev"
	Commit  = ""
)

func NewVersionCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the zqstack version",
		Run: func(cmd *cobra.Command, _ []string) {
			if Commit == "" {
				cmd.Println("zqstack", Version)
				return
			}
			cmd.Println("zqstack", Version+" ("+Commit+")")
		},
	}
}
