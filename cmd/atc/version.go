package main

import (
	"fmt"
	"os/exec"
	"runtime"
	"strings"
)

// atcVersion is overridable at build time via -ldflags.
var atcVersion = "dev"

func cmdVersion() {
	fmt.Printf("atc      %s (go %s)\n", atcVersion, runtime.Version())
	fmt.Printf("pi       %s\n", binVersion(envOr("ATC_PI_BINARY", "pi")))
	fmt.Printf("deno     %s\n", binVersion(envOr("ATC_DENO_BINARY", "deno")))
}

func binVersion(name string) string {
	cmd := exec.Command(name, "--version")
	out, err := cmd.Output()
	if err != nil {
		return "unknown (not on PATH)"
	}
	return strings.TrimSpace(string(out))
}
