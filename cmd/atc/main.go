// Command atc is Agent Traffic Control: it manages, schedules, and
// executes AI agents by orchestrating pi (the CLI coding agent) as a
// sidecar, which in turn runs sandboxed Deno code.
//
// Subcommands:
//
//	atc serve      Start the control tower (workers + API + scheduler)
//	atc run        One-shot: load config, invoke an agent, print output
//	atc validate   Parse YAML; check cron, paths, libraries (for CI)
//	atc list       Print agents from YAML in a table
//	atc version    Print versions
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
			fmt.Fprintln(os.Stderr, "atc: "+err.Error())
			os.Exit(1)
		}
	case "run":
		if err := cmdRun(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "atc: "+err.Error())
			os.Exit(1)
		}
	case "validate":
		if err := cmdValidate(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "atc: "+err.Error())
			os.Exit(1)
		}
	case "list":
		if err := cmdList(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "atc: "+err.Error())
			os.Exit(1)
		}
	case "version":
		cmdVersion()
	case "-h", "--help", "help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "atc: unknown command %q\n\n", os.Args[1])
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `atc — Agent Traffic Control

usage:
  atc serve      [--config path] [--port 8080] [--max-conc 4] [--data-dir dir]
  atc run  <id>  [input] [--config path] [--data-dir dir] [--pi bin] [--deno bin]
  atc validate   [--config path]
  atc list       [--config path]
  atc version`)
}
