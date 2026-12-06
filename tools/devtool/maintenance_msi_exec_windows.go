//go:build windows

// Copyright 2026 git-next contributors. MIT license.
package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// runMSI executes msiexec with a command line Windows Installer can parse.
// Windows Installer splits the raw line itself: NAME="a b" is accepted while
// "NAME=a b" is rejected with 1639 and, with no console attached, waits forever
// on a modal error box. exec's own escaping cannot express that, so the line is
// built here and handed to the shared runner for job-object/deadline handling.
func runMSI(ctx context.Context, cwd string, environment []string, args []string) (result, error) {
	msiexec := filepath.Join(os.Getenv("SystemRoot"), "System32/msiexec.exe")
	cmd := exec.CommandContext(ctx, msiexec, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: msiCommandLine(msiexec, args)}
	return runCommand(ctx, cwd, environment, nil, cmd)
}

// msiCommandLine quotes an msiexec invocation, leaving arguments that already
// carry their own quotes (NAME="a b") untouched.
func msiCommandLine(program string, args []string) string {
	parts := make([]string, 0, len(args)+1)
	parts = append(parts, quoteArgument(program))
	for _, arg := range args {
		if strings.Contains(arg, `"`) {
			parts = append(parts, arg)
			continue
		}
		parts = append(parts, quoteArgument(arg))
	}
	return strings.Join(parts, " ")
}

func quoteArgument(value string) string {
	if strings.ContainsAny(value, " \t") {
		return `"` + value + `"`
	}
	return value
}
