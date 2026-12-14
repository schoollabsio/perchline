package main

import (
	"fmt"
	"os/exec"
	"runtime"
	"strings"
)

// perchlineVersion is overridable at build time via -ldflags.
var perchlineVersion = "dev"

func cmdVersion() {
	fmt.Printf("perchline      %s (go %s)\n", perchlineVersion, runtime.Version())
	fmt.Printf("pi       %s\n", binVersion(envOr("PERCHLINE_PI_BINARY", "pi")))
	fmt.Printf("deno     %s\n", binVersion(envOr("PERCHLINE_DENO_BINARY", "deno")))
}

func binVersion(name string) string {
	cmd := exec.Command(name, "--version")
	out, err := cmd.Output()
	if err != nil {
		return "unknown (not on PATH)"
	}
	return strings.TrimSpace(string(out))
}
