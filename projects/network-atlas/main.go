package main

import (
	"os"

	"github.com/duplicateguid/network-atlas/projects/base-cli"
	"github.com/duplicateguid/network-atlas/projects/network-atlas/cmd"
)

func main() {
	os.Exit(basecli.ExitStatus(cmd.Execute, basecli.ExitUsage))
}
