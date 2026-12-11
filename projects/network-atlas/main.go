package main

import (
	"os"

	basecli "github.com/duplicateguid/base-cli/projects/base-cli"
	"github.com/duplicateguid/network-atlas/projects/network-atlas/cmd"
)

func main() {
	os.Exit(basecli.ExitStatus(cmd.Execute, basecli.ExitUsage))
}
