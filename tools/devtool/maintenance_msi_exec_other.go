//go:build !windows

// Copyright 2026 git-next contributors. MIT license.
package main

import (
	"context"
	"fmt"
)

// runMSI exists only so the Windows MSI lifecycle keeps compiling everywhere.
// On POSIX there is no Windows Installer, and msi-lifecycle refuses to run.
func runMSI(_ context.Context, _ string, _ []string, _ []string) (result, error) {
	return result{}, fmt.Errorf("the MSI lifecycle requires Windows Installer")
}
