// Package tools holds Perchline's pi extensions. The extension source is
// embedded here so the core can ship it without a runtime filesystem
// dependency.
package tools

import (
	"embed"
)

// DenoRunFS holds the embedded extension files.
// DelegateFS holds the embedded delegate.ts extension file.
//
//go:embed delegate.ts
var DelegateFS embed.FS

//
//go:embed deno_run.ts
var DenoRunFS embed.FS

// DenoRunTS returns the embedded deno_run.ts extension source.
func DenoRunTS() string {
	b, err := DenoRunFS.ReadFile("deno_run.ts")
	if err != nil {
		panic("tools: embed: " + err.Error())
	}
	return string(b)
}

// DelegateTS returns the embedded delegate.ts extension source.
func DelegateTS() string {
	b, err := DelegateFS.ReadFile("delegate.ts")
	if err != nil {
		panic("tools: embed: " + err.Error())
	}
	return string(b)
}
