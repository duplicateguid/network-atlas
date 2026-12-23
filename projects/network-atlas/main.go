package main

import (
	"os"

	basecli "udit.ca/base-cli"
	"udit.ca/network-atlas/cmd"
)

func main() {
	os.Exit(basecli.ExitStatus(cmd.Execute, basecli.ExitUsage))
}
