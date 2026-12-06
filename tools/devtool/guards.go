// Copyright 2026 git-next contributors. MIT license.
package main

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	cgoImportLine    = regexp.MustCompile(`^\s*(?:import\s+)?"C"\s*$`)
	cgoDirectiveLine = regexp.MustCompile(`^\s*#cgo\b`)
)

func init() {
	register("check-no-cgo", "Refuse cgo imports/directives and require CGO_ENABLED=0", "", checkNoCGO)
	register("check-no-rust", "Refuse Rust sources, Cargo files and rust toolchain calls", "", checkNoRust)
}

// checkNoCGO is the cross-platform form of the Taskfile guard. The shell
// pipeline it replaces needed grep, which does not exist on a stock Windows
// host; this scans the Go sources directly.
func checkNoCGO(a *app, o options) error {
	enabled, err := a.mustRun("go", "env", "CGO_ENABLED")
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(enabled)) != "0" {
		return fmt.Errorf("CGO_ENABLED=%s; the product is CGO-free and requires CGO_ENABLED=0", strings.TrimSpace(string(enabled)))
	}
	var offenders []string
	for _, root := range []string{"cmd", "internal", "tools"} {
		paths, err := files(a.path(root))
		if err != nil {
			return err
		}
		for _, p := range paths {
			if !strings.HasSuffix(p, ".go") {
				continue
			}
			data, err := read(p)
			if err != nil {
				return err
			}
			for i, line := range strings.Split(data, "\n") {
				if !cgoImportLine.MatchString(line) && !cgoDirectiveLine.MatchString(line) {
					continue
				}
				relative, _ := filepath.Rel(a.root, p)
				offenders = append(offenders, fmt.Sprintf("%s:%d", filepath.ToSlash(relative), i+1))
			}
		}
	}
	if len(offenders) != 0 {
		return fmt.Errorf("cgo is not allowed: %s", strings.Join(offenders, ", "))
	}
	return a.json(record{"ok": true, "cgo_enabled": "0", "scanned": "cmd internal tools"})
}

func checkNoRust(a *app, o options) error {
	artifacts := rustImplementationArtifacts(a)
	calls := toolchainInvocations(a)
	if len(artifacts)+len(calls) != 0 {
		return fmt.Errorf("Rust implementation artifacts: %s; toolchain calls: %s",
			strings.Join(artifacts, ", "), strings.Join(calls, ", "))
	}
	return a.json(record{"ok": true, "rust_artifacts": 0, "toolchain_calls": 0})
}
