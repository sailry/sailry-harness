//go:build !sailry_no_computer

// Package computerlaunch isolates helper entry points shared by desktop,
// host and plugin MCP startup.
package computerlaunch

import "github.com/sailry/sailry-harness/internal/node/computer"

const Token = computer.Token

func Trampoline()                         { computer.Trampoline() }
func Executable() (string, error)         { return computer.Executable() }
func Session(env map[string]string)       { computer.Session(env) }
func PrepareHome(data, home string) error { return computer.PrepareHome(data, home) }
