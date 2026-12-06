// Copyright 2026 git-next contributors. MIT license.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

func acceptCheck(ok bool, format string, args ...any) {
	if !ok {
		panic(fmt.Errorf(format, args...))
	}
}
func acceptMust(e error) {
	if e != nil {
		panic(e)
	}
}
func acceptBytes(p string) []byte           { b, e := os.ReadFile(p); acceptMust(e); return b }
func acceptHash(p string) string            { v, e := digest(p); acceptMust(e); return v }
func acceptWrite(p string, b []byte)        { acceptMust(write(p, b, 0644)) }
func acceptJSON(b []byte) record            { var v record; acceptMust(json.Unmarshal(b, &v)); return v }
func acceptEqual(a, b []byte, label string) { acceptCheck(bytes.Equal(a, b), "%s differs", label) }

var fixtureCredentialText = regexp.MustCompile(`(?i)(Basic|Bearer)\s+[A-Za-z0-9+/=_-]+|(?:password|token|authorization|secret)\s*[=:]\s*[^\r\n]+`)

func acceptCommandDescription(args []string) string {
	for len(args) >= 2 && args[0] == "-c" {
		args = args[2:]
	}
	return strings.Join(args[:min(len(args), 2)], " ")
}
func acceptRun(cwd string, env []string, input []byte, ok bool, exe string, args ...string) []byte {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	value, e := runProcess(ctx, cwd, env, input, exe, args...)
	acceptMust(e)
	acceptCheck((value.code == 0) == ok, "command [%s] exited %d: %.700s", acceptCommandDescription(args), value.code, fixtureCredentialText.ReplaceAllString(string(value.stderr), "<redacted>"))
	if !ok {
		acceptCheck(value.code == 1 || value.code == 2 || value.code == 128 || value.code == 129, "command [%s] abnormal exit %d", acceptCommandDescription(args), value.code)
	}
	return value.stdout
}
func acceptCapture(name string, fn func()) (r record) {
	r = record{"case": name, "status": "pass"}
	defer func() {
		if e := recover(); e != nil {
			r["status"] = "fail"
			r["error"] = fmt.Sprint(e)
		}
	}()
	fn()
	return
}
func acceptReport(a *app, o options, r record) error {
	if o.get("output") != "" {
		if e := writeNewJSON(o.get("output"), r); e != nil {
			return e
		}
	}
	if e := a.json(r); e != nil {
		return e
	}
	if r["status"] != "pass" && r["status"] != "passed" {
		return fmt.Errorf("acceptance failed; inspect result cases")
	}
	return nil
}
func acceptStatus(results []record) string {
	for _, r := range results {
		if r["status"] != "pass" {
			return "fail"
		}
	}
	return "pass"
}
func acceptEnv(home string) []string {
	env := []string{}
	for _, v := range cleanEnvironment(home) {
		key, _, _ := strings.Cut(v, "=")
		upper := strings.ToUpper(key)
		if strings.HasPrefix(upper, "GCM_") || strings.HasPrefix(upper, "SSH_") || strings.HasPrefix(upper, "GNUPG") {
			continue
		}
		env = append(env, v)
	}
	return fixtureEnv(env, map[string]string{"PROGRAMDATA": filepath.Join(home, "programdata"), "APPDATA": filepath.Join(home, "appdata"), "LOCALAPPDATA": filepath.Join(home, "local"), "GIT_NEXT_CONFIG_HOME": filepath.Join(home, "git-next"), "GIT_NEXT_COMPONENT_HOME": filepath.Join(home, "components"), "GNUPGHOME": filepath.Join(home, "gnupg"), "GIT_AUTHOR_NAME": "Fixture", "GIT_COMMITTER_NAME": "Fixture", "GIT_AUTHOR_EMAIL": "fixture@example.invalid", "GIT_COMMITTER_EMAIL": "fixture@example.invalid", "GIT_AUTHOR_DATE": "2001-02-03T04:05:06Z", "GIT_COMMITTER_DATE": "2001-02-03T04:05:06Z", "GIT_EDITOR": "true", "GIT_SEQUENCE_EDITOR": "true", "LANG": "C", "LC_ALL": "C"})
}
func acceptBinary(o options) (string, error) {
	if len(o.args) != 1 {
		return "", fmt.Errorf("one binary positional argument is required")
	}
	p, e := filepath.Abs(o.args[0])
	if e != nil {
		return "", e
	}
	if !exists(p) {
		return "", fmt.Errorf("binary does not exist: %s", p)
	}
	return p, nil
}
func acceptReference(o options) (string, error) {
	value := o.get("reference")
	if value == "" {
		return exec.LookPath("git")
	}
	return filepath.Abs(value)
}

type cliFixture struct {
	root, repo, binary, reference, base string
	env                                 []string
	commands                            int
	stable                              bool
}

func newCLIFixture(root, binary, reference, format string, stable bool) *cliFixture {
	home := filepath.Join(root, "home")
	acceptMust(os.MkdirAll(home, 0700))
	f := &cliFixture{root: root, repo: filepath.Join(root, "中文 repo"), binary: binary, reference: reference, env: acceptEnv(home), stable: stable}
	f.At(root, "init", "-q", "-b", "main", "--object-format="+format, f.repo)
	f.Write("source.txt", []byte("base\n"))
	f.Write("中文 目录/asset.unity", []byte("%YAML 1.1\nvalue: base\n"))
	f.Commit("base")
	f.base = strings.TrimSpace(string(f.G("rev-parse", "HEAD")))
	return f
}
func (f *cliFixture) run(where string, reference, ok bool, input []byte, extra map[string]string, args ...string) []byte {
	exe := f.binary
	env := f.env
	if reference {
		exe = f.reference
	} else if f.stable {
		prefix := filepath.Dir(filepath.Dir(f.binary))
		path := strings.Join([]string{filepath.Dir(f.binary), filepath.Join(prefix, "runtime", "bin"), "/usr/bin", "/bin"}, string(os.PathListSeparator))
		if runtime.GOOS == "windows" {
			path = strings.Join([]string{filepath.Dir(f.binary), filepath.Join(prefix, "runtime", "usr", "bin"), filepath.Join(os.Getenv("SystemRoot"), "System32")}, string(os.PathListSeparator))
		}
		env = fixtureEnv(env, map[string]string{"PATH": path})
	}
	if f.stable {
		flags := []string{}
		for _, v := range []string{"core.fscache=false", "core.fsmonitor=false", "core.preloadIndex=false", "index.threads=1", "grep.threads=1"} {
			flags = append(flags, "-c", v)
		}
		args = append(flags, args...)
	}
	env = fixtureEnv(env, extra)
	f.commands++
	return acceptRun(where, env, input, ok, exe, args...)
}
func (f *cliFixture) G(args ...string) []byte { return f.run(f.repo, false, true, nil, nil, args...) }
func (f *cliFixture) Bad(args ...string) []byte {
	return f.run(f.repo, false, false, nil, nil, args...)
}
func (f *cliFixture) At(where string, args ...string) []byte {
	return f.run(where, false, true, nil, nil, args...)
}
func (f *cliFixture) Compare(args ...string) []byte {
	value := f.G(args...)
	acceptEqual(value, f.run(f.repo, true, true, nil, nil, args...), fmt.Sprint(args))
	return value
}
func (f *cliFixture) Write(name string, data []byte) string {
	p := filepath.Join(f.repo, filepath.FromSlash(name))
	acceptWrite(p, data)
	return p
}
func (f *cliFixture) Commit(msg string) { f.G("add", "."); f.G("commit", "-qm", msg) }
func (f *cliFixture) CommitAt(where, msg string) {
	f.At(where, "add", ".")
	f.At(where, "commit", "-qm", msg)
}
func (f *cliFixture) Clean() { acceptEqual(f.Compare("status", "--porcelain"), nil, "clean status") }
func (f *cliFixture) Verify() {
	f.Compare("ls-files", "--stage", "-z")
	f.Compare("log", "--format=%H", "-10")
	f.G("fsck", "--full")
	f.run(f.repo, true, true, nil, nil, "fsck", "--full")
}
