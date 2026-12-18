package main

import (
	"log"

	"github.com/spf13/cobra"

	"github.com/AliHzSec/rawlink/cmd/dump"
	"github.com/AliHzSec/rawlink/cmd/optimize"
	"github.com/AliHzSec/rawlink/cmd/ping"
	"github.com/AliHzSec/rawlink/cmd/run"
	"github.com/AliHzSec/rawlink/cmd/secret"
	"github.com/AliHzSec/rawlink/cmd/version"
)

var rootCmd = &cobra.Command{
	Use:   "rawlink",
	Short: "rawlink - a high-performance packet-based tunnel",
	Long:  "rawlink is a high-performance packet-based tunneling implementation written in Go.\nRaw packets. Reliable transport.",
}

func main() {
	rootCmd.AddCommand(run.Cmd)
	rootCmd.AddCommand(dump.Cmd)
	rootCmd.AddCommand(optimize.Cmd)
	rootCmd.AddCommand(ping.Cmd)
	rootCmd.AddCommand(secret.Cmd)
	rootCmd.AddCommand(version.Cmd)

	if err := rootCmd.Execute(); err != nil {
		log.Fatalf("%v", err)
	}
}
