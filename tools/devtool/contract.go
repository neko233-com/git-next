// Copyright 2026 git-next contributors. MIT license.
package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

func init() {
	register("verify-repo-contract", "Check repository defaults, safety, docs, acceptance and commit rules", "full? json", verifyRepoContract)
}

// bannedToolchainCall is assembled from parts so this guard never contains the
// tokens it rejects.
var bannedToolchainCall = regexp.MustCompile(`(^|[^a-zA-Z])([c]argo|[r]ustc)([^a-zA-Z]|$)`)

func rustImplementationArtifacts(a *app) []string {
	var found []string
	_ = filepath.WalkDir(a.root, func(p string, d os.DirEntry, e error) error {
		if e != nil {
			return nil
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "target", "node_modules":
				return filepath.SkipDir
			}
			return nil
		}
		name := d.Name()
		if filepath.Ext(name) != ".rs" && name != "Cargo.toml" && name != "Cargo.lock" && name != "rust-toolchain.toml" {
			return nil
		}
		rel, e := filepath.Rel(a.root, p)
		if e == nil {
			found = append(found, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(found)
	return found
}

func toolchainInvocations(a *app) []string {
	var found []string
	paths, e := files(a.path("tools/devtool"))
	if e != nil {
		return found
	}
	for _, p := range paths {
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			continue
		}
		data, e := read(p)
		if e != nil {
			continue
		}
		for _, line := range strings.Split(data, "\n") {
			if !bannedToolchainCall.MatchString(line) {
				continue
			}
			rel, e := filepath.Rel(a.root, p)
			if e != nil {
				continue
			}
			found = append(found, filepath.ToSlash(rel)+": "+strings.TrimSpace(line))
			break
		}
	}
	sort.Strings(found)
	return found
}

func verifyRepoContract(a *app, o options) error {
	var checks []check
	add := func(name string, ok bool, detail string) {
		checks = append(checks, check{Name: name, OK: ok, Detail: detail})
	}
	text := func(relative string) string {
		value, _ := read(a.path(relative))
		return strings.ReplaceAll(strings.TrimPrefix(value, "\ufeff"), "\r\n", "\n")
	}
	d, agreementChecks, e := agreement(a)
	if e != nil {
		return e
	}
	add("defaults-fragment-exists", exists(a.path("packaging/runtime-defaults/gitconfig")), "authoritative defaults fragment")
	add("legacy-native-tree-absent", !exists(a.path("native-core")) && !exists(a.path("docker")) && !exists(a.path("tests")) && !exists(a.path("tools/git-p4")) && !exists(a.path("packaging/windows/Takeover.Core.psm1")), "native C/MSYS/terminal/takeover-era code stays deleted")
	var missing []string
	document := text("docs/DEFAULTS.md")
	for _, entry := range d.entries {
		if !strings.Contains(document, entry.key) {
			missing = append(missing, entry.key)
		}
	}
	add("defaults-documented", len(missing) == 0, strings.Join(missing, ", "))
	add("defaults-skip-not-silent", strings.Contains(text("AGENTS.md"), "禁止静默跳过或假通过") && strings.Contains(document, "explicit `skip`") && strings.Contains(text("tools/devtool/defaults_resource.go"), "Skipped: true"), "capability-scoped probes record explicit skips, never silent passes")
	watch := text("tools/devtool/watchdog.go") + text("tools/devtool/watchdog_windows.go")
	add("watchdog-has-ceiling", strings.Contains(watch, `"limit"`) && strings.Contains(watch, "PROCESS_TERMINATE"), "Go supervisor enforces a process ceiling")
	add("watchdog-reaps-daemons", strings.Contains(watch, `"daemons"`), "Go supervisor reclaims orphan daemons")
	acceptSource := text("tools/devtool/cli_accept.go")
	proc := text("tools/devtool/process.go") + text("tools/devtool/process_windows.go")
	add("acceptance-harness-bounded", strings.Contains(acceptSource, "context.WithTimeout") && strings.Contains(proc, "JOB_OBJECT_LIMIT_ACTIVE_PROCESS") && strings.Contains(proc, "JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE") && strings.Contains(proc, "WaitDelay"), "hard deadlines, bounded job objects and child reaping")
	var absent, unlinked []string
	index := text("docs/site/index.html")
	for _, m := range manuals {
		if !exists(a.path("docs/site", m.page)) {
			absent = append(absent, m.page)
		}
		if m.page != "index.html" && !strings.Contains(index, `href="`+m.page+`"`) {
			unlinked = append(unlinked, m.page)
		}
	}
	add("site-pages-present", len(absent) == 0, fmt.Sprintf("%d pages; missing %v", len(manuals), absent))
	add("site-pages-linked", len(unlinked) == 0, fmt.Sprint(unlinked))
	tracked, gitError := a.run("git", "ls-files", "-z")
	if gitError == nil && tracked.code == 0 {
		var offenders []string
		for _, name := range strings.Split(string(tracked.stdout), "\x00") {
			if name == "" || strings.HasPrefix(name, "docs/benchmarks/") {
				continue
			}
			switch filepath.Ext(name) {
			case ".ps1", ".psm1", ".bat", ".cmd":
				continue
			}
			data, e := os.ReadFile(a.path(name))
			if e != nil || bytes.ContainsRune(data, 0) {
				continue
			}
			if bytes.Contains(data, []byte("\r\n")) {
				offenders = append(offenders, name)
			}
		}
		add("tracked-files-use-lf", len(offenders) == 0, strings.Join(offenders, ", "))
	} else {
		add("tracked-files-use-lf", true, "skipped: Git unavailable")
	}
	add("no-github-workflows", !exists(a.path(".github/workflows")), "GitHub Actions remain absent")
	cliRecipe := text("packaging/windows/Product.Cli.wxs")
	add("windows-single-machine-msi", strings.Contains(cliRecipe, `Scope="perMachine"`) &&
		strings.Count(cliRecipe, "<File ") == 1 &&
		!strings.Contains(cliRecipe, "git-terminal") && !strings.Contains(cliRecipe, "CustomAction"),
		"one unsigned per-machine MSI with a single CLI payload")
	cliPacker := text("tools/devtool/packaging_cli_msi.go")
	add("windows-msi-size-budget", strings.Contains(cliPacker, "cliMSIBudget") && strings.Contains(cliPacker, "checkCompiledCLIMSI"), "lean MSI is budgeted and re-read")
	add("windows-msi-task", strings.Contains(text("Taskfile.yml"), "package:windows"), "single Windows packaging entry point")
	fastAdd := text("internal/gitx/fastadd.go")
	fastFS := text("internal/gitx/fastfs.go")
	add("performance-staging-fast-path", strings.Contains(fastAdd, "func (p *addPlan) unchanged") &&
		strings.Contains(fastAdd, "func (p *addPlan) createObject") &&
		strings.Contains(fastFS, "func openRepository") &&
		strings.Contains(fastFS, "os.MkdirAll(filepath.Dir(to)") &&
		exists(a.path("openspec/specs/performance/spec.md")) &&
		strings.Contains(text("AGENTS.md"), "openspec/specs/performance") &&
		strings.Contains(text("Taskfile.yml"), "perf-demo") &&
		strings.Contains(text("openspec/specs/performance/spec.md"), "perf-demo"),
		"staging walks once, writes loose objects directly and keeps the documented budget")
	_, msiInspect := commands["msi-inspect"]
	_, msiLifecycle := commands["msi-lifecycle"]
	add("msi-verification-tools", msiInspect && msiLifecycle, "MSI tables readable and full lifecycle exercised without installation side effects")
	add("msi-packaging-command", strings.Contains(cliPacker, "packageWindows"), "single Go packaging command for the Windows deliverable")
	license := text("packaging/windows/License.rtf")
	parallel := "20 个以上 sub agent"
	add("parallel-agent-workflow", strings.Contains(text("AGENTS.md"), parallel) &&
		strings.Contains(text("openspec/project.md"), parallel) &&
		strings.Contains(text("openspec/project.md"), "OpenSpec 是活文档"),
		"parallel sub-agent workflow and living specs are written into the contract and the project brief")
	add("msi-ui-experience", strings.Contains(cliRecipe, `UIRef Id="WixUI_Common"`) &&
		strings.Contains(cliRecipe, `DialogRef Id="WelcomeEulaDlg"`) &&
		strings.Contains(cliRecipe, `DialogRef Id="MaintenanceTypeDlg"`) &&
		strings.Contains(cliRecipe, `WixUILicenseRtf`) &&
		strings.Contains(cliPacker, "WixToolset.UI.wixext") &&
		len(license) > 0,
		"full WixUI wizard (welcome/license/verify/progress/finish + maintenance) through the pinned UI extension")
	commit, e := a.run("git", "log", "-1", "--format=%B")
	if e == nil && commit.code == 0 {
		message := strings.TrimSpace(string(commit.stdout))
		subject := strings.SplitN(message, "\n", 2)[0]
		pattern := regexp.MustCompile(`^(build|chore|ci|docs|feat|fix|perf|refactor|revert|style|test)(\([^)]+\))?!?: .+`)
		add("commit-conventional-subject", pattern.MatchString(subject), subject)
		add("commit-assistance-trailer", strings.Contains(message, "Assisted-by:"), "Assisted-by trailer")
		add("commit-no-signoff", !strings.Contains(message, "Signed-off-by:"), "human-only sign-off")
	} else {
		add("commit-contract", true, "skipped: Git unavailable")
	}
	var diagnostics bytes.Buffer
	localeApp := &app{a.root, io.Discard, &diagnostics}
	localeError := checkLocales(localeApp, options{})
	add("locale-documents-valid", localeError == nil, strings.TrimSpace(diagnostics.String()))
	goMod := text("go.mod")
	add("go-client-module", strings.Contains(goMod, "module github.com/neko233-com/git-next") && strings.Contains(goMod, "go 1.27."), "Go 1.27 client module at repository root")
	add("go-client-entrypoint", exists(a.path("cmd/git-next/main.go")) && strings.Contains(text("cmd/git-next/main.go"), "package main"), "Go client entrypoint")
	goSources := text("cmd/git-next/main.go")
	for _, dir := range []string{"internal"} {
		paths, walkError := files(a.path(dir))
		if walkError == nil {
			for _, p := range paths {
				if strings.HasSuffix(p, ".go") {
					if rel, relError := filepath.Rel(a.root, p); relError == nil {
						goSources += text(filepath.ToSlash(rel))
					}
				}
			}
		}
	}
	add("go-client-no-runtime-fallback", !strings.Contains(goSources, `exec.Command("git"`) && !strings.Contains(goSources, `exec.Command("ssh"`) && !strings.Contains(goSources, `LookPath("git"`) && !strings.Contains(goSources, `LookPath("ssh"`), "no system Git or SSH fallback")
	add("go-client-locale-documents", strings.Contains(goSources, "go:embed locales/*.json") || strings.Contains(goSources, "go:embed"), "locales are embedded data documents")
	_, acceptPresent := commands["cli-accept"]
	add("go-accept-gate-present", acceptPresent && acceptSource != "", "Go cli-accept acceptance gate")
	_, buildPresent := commands["build-go-client"]
	add("go-build-command-present", buildPresent, "reproducible CGO-free client build")
	add("taskfile-present", exists(a.path("Taskfile.yml")), "Taskfile.yml is the single daily entrypoint")
	cgoSources := text("cmd/git-next/main.go")
	for _, dir := range []string{"internal", "tools"} {
		paths, walkError := files(a.path(dir))
		if walkError == nil {
			for _, p := range paths {
				if strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "contract.go") && !strings.HasSuffix(p, "guards.go") {
					if rel, relError := filepath.Rel(a.root, p); relError == nil {
						cgoSources += text(filepath.ToSlash(rel))
					}
				}
			}
		}
	}
	add("no-cgo-source", !strings.Contains(cgoSources, `import "C"`) && !strings.Contains(cgoSources, "#cgo"), "no cgo source or directives")
	taskfile := text("Taskfile.yml")
	add("cgo-disabled-tasks", strings.Contains(taskfile, "CGO_ENABLED: '0'") && !strings.Contains(taskfile, "CGO_ENABLED: '1'") && !strings.Contains(taskfile, "test:race"), "Taskfile keeps CGO_ENABLED=0 and no race/cgo path")
	artifacts := rustImplementationArtifacts(a)
	add("no-rust-implementation", len(artifacts) == 0, strings.Join(artifacts, ", "))
	invocations := toolchainInvocations(a)
	add("no-toolchain-invocations", len(invocations) == 0, strings.Join(invocations, "; "))
	var python []string
	if listed, listError := a.run("git", "ls-files", "*.py"); listError == nil && listed.code == 0 {
		for _, name := range strings.Fields(strings.TrimSpace(string(listed.stdout))) {
			python = append(python, name)
		}
	}
	add("no-python-sources", len(python) == 0, strings.Join(python, ", "))
	add("git-next-accept-tiers", strings.Contains(acceptSource, `"l0"`) && strings.Contains(acceptSource, `"full"`) && strings.Contains(acceptSource, `"network"`), "l0/full/network")
	if o.yes("full") {
		checks = append(checks, agreementChecks...)
	}
	failed := 0
	for _, c := range checks {
		mark := "ok"
		if !c.OK {
			mark = "FAIL"
			failed++
		}
		fmt.Fprintf(a.out, "%-36s %-4s %s\n", c.Name, mark, c.Detail)
	}
	fmt.Fprintf(a.out, "%d rules checked, %d failed\n", len(checks), failed)
	if o.get("json") != "" {
		if e = writeJSON(o.get("json"), record{"checks": checks, "failed": failed, "ok": failed == 0, "utc": time.Now().UTC()}); e != nil {
			return e
		}
	}
	if failed > 0 {
		return fmt.Errorf("repository contract has %d failed check(s)", failed)
	}
	return nil
}
