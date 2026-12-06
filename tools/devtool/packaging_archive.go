// Copyright 2026 git-next contributors. MIT license.
package main

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
)

func init() {
	register("package-archives", "Cross-compile the CGO-free CLI and pack deterministic bin/git tar.gz release archives", "output?", packageArchives)
}

// archiveTargets are the pure-Go release targets; every one is cross-compiled
// with CGO_ENABLED=0, so no platform SDK or interpreter ever touches the build.
var archiveTargets = []struct{ goos, goarch, platform string }{
	{"linux", "amd64", "linux-x64"},
	{"linux", "arm64", "linux-arm64"},
	{"darwin", "arm64", "macos-arm64"},
	{"darwin", "amd64", "macos-x64"},
}

var versionConst = regexp.MustCompile(`const Version = "([^"]+)"`)

func sourceVersion(root string) (string, error) {
	data, e := read(filepath.Join(root, "internal", "gitx", "context.go"))
	if e != nil {
		return "", e
	}
	m := versionConst.FindStringSubmatch(data)
	if m == nil {
		return "", fmt.Errorf("internal/gitx/context.go no longer carries the single version constant")
	}
	return m[1], nil
}

func writeReleaseTarball(path string, files map[string]string, modes map[string]int64) error {
	out, e := os.Create(path)
	if e != nil {
		return e
	}
	defer out.Close()
	gz, e := gzip.NewWriterLevel(out, gzip.BestCompression)
	if e != nil {
		return e
	}
	gz.ModTime = time.Unix(0, 0)
	tw := tar.NewWriter(gz)
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		data, e := os.ReadFile(files[name])
		if e != nil {
			return e
		}
		header := &tar.Header{Name: name, Mode: modes[name], Size: int64(len(data)), ModTime: time.Unix(0, 0), Format: tar.FormatPAX}
		if e = tw.WriteHeader(header); e != nil {
			return e
		}
		if _, e = tw.Write(data); e != nil {
			return e
		}
	}
	if e = tw.Close(); e != nil {
		return e
	}
	return gz.Close()
}

func packageArchives(a *app, o options) error {
	outDir := o.value("output", "target/release-assets")
	if e := os.MkdirAll(a.path(outDir), 0755); e != nil {
		return e
	}
	version, e := sourceVersion(a.root)
	if e != nil {
		return e
	}
	// The constant already ends in "-go" (0.2.0-go); the archive suffix must not
	// repeat it, so the public name stays git-next-0.2.0-go-<platform>.tar.gz.
	label := strings.TrimSuffix(version, "-go")
	work, e := os.MkdirTemp("", "gn-archives-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(work)
	for _, target := range archiveTargets {
		binDir := filepath.Join(work, target.platform, "bin")
		if e = os.MkdirAll(binDir, 0755); e != nil {
			return e
		}
		binary := filepath.Join(binDir, "git")
		if runtime.GOOS == "windows" {
			binary += ".exe"
		}
		command := exec.Command("go", "build", "-mod=mod", "-trimpath", "-ldflags", "-s -w", "-o", binary, "./cmd/git-next")
		command.Dir = a.root
		command.Env = append(os.Environ(), "CGO_ENABLED=0", "GOTOOLCHAIN=go1.27.3", "GOOS="+target.goos, "GOARCH="+target.goarch)
		output, buildError := command.CombinedOutput()
		if buildError != nil {
			return fmt.Errorf("%s build failed: %s: %s", target.platform, buildError, strings.TrimSpace(string(output)))
		}
		staged := filepath.Join(work, target.platform)
		files := map[string]string{"bin/git": binary}
		modes := map[string]int64{"bin/git": 0755}
		for _, doc := range []string{"README.md", "README.zh-CN.md", "LICENSE"} {
			in, readError := os.ReadFile(a.path(doc))
			if readError != nil {
				return readError
			}
			docPath := filepath.Join(staged, doc)
			if e = os.WriteFile(docPath, in, 0644); e != nil {
				return e
			}
			files[doc] = docPath
			modes[doc] = 0644
		}
		name := fmt.Sprintf("git-next-%s-go-%s.tar.gz", label, target.platform)
		archive := a.path(outDir, name)
		if e = writeReleaseTarball(archive, files, modes); e != nil {
			return e
		}
		hash, e := digest(archive)
		if e != nil {
			return e
		}
		fmt.Fprintf(a.out, "%s %s\n", hash, filepath.Base(archive))
	}
	return nil
}
