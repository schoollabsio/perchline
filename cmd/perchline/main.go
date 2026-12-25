// Command perchline is Agent Traffic Control: it manages, schedules, and
// executes AI operators by orchestrating pi (the CLI coding agent) as a
// sidecar, which in turn runs sandboxed Deno code.
//
// Subcommands:
//
//	perchline serve      Start the control tower (workers + API + scheduler)
//	perchline run        One-shot: load config, invoke an operator, print output
//	perchline validate   Parse YAML; check cron, paths, libraries (for CI)
//	perchline list       Print operators from YAML in a table
//	perchline version    Print versions
package main

import (
	"fmt"
	"os"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "serve":
		if err := cmdServe(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "perchline: "+err.Error())
			os.Exit(1)
		}
	case "run":
		if err := cmdRun(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "perchline: "+err.Error())
			os.Exit(1)
		}
	case "validate":
		if err := cmdValidate(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "perchline: "+err.Error())
			os.Exit(1)
		}
	case "list":
		if err := cmdList(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "perchline: "+err.Error())
			os.Exit(1)
		}
	case "version":
		cmdVersion()
	case "-h", "--help", "help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "perchline: unknown command %q\n\n", os.Args[1])
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `perchline — Agent Traffic Control

usage:
  perchline serve      [--config path] [--port 8080] [--max-conc 4] [--data-dir dir]
  perchline run  <id>  [input] [--config path] [--data-dir dir] [--pi bin] [--deno bin]
  perchline validate   [--config path]
  perchline list       [--config path]
  perchline version`)
}
