package main

import (
	"os"

	"github.com/StatPan/gira/internal/cli"
	"github.com/StatPan/gira/internal/gira"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "__verified-run-supervisor" {
		os.Exit(gira.RunVerifiedExecutorSupervisor(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "__run-exit-watcher" {
		os.Exit(gira.RunExitWatcher(os.Args[2:]))
	}
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
