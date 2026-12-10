// Copyright 2026 git-next contributors. MIT license.
package main

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// perfDemoOptions describes the reproducible game-repository fixture that the
// perf-demo command stages. The mix mirrors a real project: a few large binary
// assets, many medium textures, thousands of small scripts, and LFS pointers.
type perfFixture struct {
	BulkCount     int    `json:"bulkCount"`
	BulkBytes     int    `json:"bulkBytes"`
	MediumCount   int    `json:"mediumCount"`
	MediumBytes   int    `json:"mediumBytes"`
	SmallCount    int    `json:"smallCount"`
	SmallBytes    int    `json:"smallBytes"`
	PointerCount  int    `json:"pointerCount"`
	TotalBytes    int    `json:"totalBytes"`
	TotalFiles    int    `json:"totalFiles"`
	GeneratedTime string `json:"generatedTime"`
}

type perfSample struct {
	Operation string `json:"operation"`
	Tool      string `json:"tool"`
	Millis    int64  `json:"millis"`
	ExitCode  int    `json:"exitCode"`
	Note      string `json:"note,omitempty"`
}

func init() {
	register("perf-demo", "Measure add/commit/status/diff on a generated game repository", "dir size-mb reference?", runPerfDemo)
}

func runPerfDemo(a *app, o options) error {
	dir := o.value("dir", a.path("target", "perf-demo"))
	sizeMB, err := o.integer("size-mb", 24)
	if err != nil {
		return err
	}
	if sizeMB < 4 || sizeMB > 100 {
		return fmt.Errorf("--size-mb must be between 4 and 100")
	}
	if err := buildGoClient(a, options{}); err != nil {
		return err
	}
	suffix := ""
	if runtime.GOOS == "windows" {
		suffix = ".exe"
	}
	gitNext := a.path("target", "release", "git"+suffix)
	fixture, err := writePerfFixture(dir, sizeMB)
	if err != nil {
		return err
	}

	samples := []perfSample{}
	run := func(tool, binary, workdir string, ops [][]string) []perfSample {
		var out []perfSample
		for _, args := range ops {
			start := time.Now()
			cmd := exec.Command(binary, args...)
			cmd.Dir = workdir
			cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
			combined, runErr := cmd.CombinedOutput()
			sample := perfSample{Operation: strings.Join(args, " "), Tool: tool, Millis: time.Since(start).Milliseconds()}
			if runErr != nil {
				if exitErr, ok := runErr.(*exec.ExitError); ok {
					sample.ExitCode = exitErr.ExitCode()
				} else {
					sample.ExitCode = -1
				}
				sample.Note = strings.TrimSpace(firstLine(string(combined)))
			}
			out = append(out, sample)
			_ = os.WriteFile(filepath.Join(filepath.Dir(dir), "perf-"+tool+".log"), combined, 0o644)
		}
		return out
	}

	ops := [][]string{
		{"init", "-q"},
		{"add", "-A"},
		{"commit", "-q", "-m", "import game assets"},
		{"status", "--short"},
		{"diff", "--stat", "HEAD"},
		{"log", "--oneline"},
	}
	repoDir := filepath.Join(dir, "repo")
	if err := os.RemoveAll(repoDir); err != nil {
		return err
	}
	if err := copyTree(filepath.Join(dir, "src"), repoDir); err != nil {
		return err
	}
	samples = append(samples, run("git-next", gitNext, repoDir, ops)...)

	var reference []perfSample
	if o.yes("reference") {
		if git, lookErr := exec.LookPath("git"); lookErr == nil {
			refDir := filepath.Join(dir, "repo-reference")
			if err := os.RemoveAll(refDir); err != nil {
				return err
			}
			if err := copyTree(filepath.Join(dir, "src"), refDir); err != nil {
				return err
			}
			reference = run("git", git, refDir, ops)
		} else {
			fmt.Fprintln(a.err, "reference git not found; skipping comparison")
		}
	}

	fmt.Fprintf(a.out, "fixture: %d files, %.2f MB\n", fixture.TotalFiles, float64(fixture.TotalBytes)/(1024*1024))
	for _, s := range samples {
		fmt.Fprintf(a.out, "  git-next %-28s %7d ms%s\n", s.Operation, s.Millis, noteSuffix(s.Note))
	}
	for _, s := range reference {
		fmt.Fprintf(a.out, "  git      %-28s %7d ms%s\n", s.Operation, s.Millis, noteSuffix(s.Note))
	}
	report := map[string]any{
		"fixture":   fixture,
		"gitNext":   samples,
		"reference": reference,
		"machine":   map[string]string{"os": runtimeOS(), "date": time.Now().Format("2006-01-02")},
	}
	encoded, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	outPath := a.path("target", "perf-demo.json")
	if err := os.WriteFile(outPath, append(encoded, '\n'), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "report: %s\n", outPath)
	return nil
}

func noteSuffix(note string) string {
	if note == "" {
		return ""
	}
	return "  (" + note + ")"
}

func firstLine(s string) string {
	if idx := strings.IndexByte(s, '\n'); idx >= 0 {
		return s[:idx]
	}
	return s
}

func runtimeOS() string {
	return runtime.GOOS + "/" + runtime.GOARCH
}

// writePerfFixture lays out a deterministic game-style tree inside dir/src and
// returns a description of what it generated. Content is pseudo-random but
// seeded, so two runs stage byte-identical blobs.
func writePerfFixture(dir string, sizeMB int) (perfFixture, error) {
	src := filepath.Join(dir, "src")
	if err := os.RemoveAll(src); err != nil {
		return perfFixture{}, err
	}
	total := sizeMB * 1024 * 1024
	bulkBytes := 2 * 1024 * 1024
	bulkCount := total * 60 / 100 / bulkBytes
	if bulkCount < 1 {
		bulkCount = 1
	}
	mediumBytes := 16 * 1024
	mediumCount := total * 25 / 100 / mediumBytes
	smallBytes := 1024
	smallCount := total * 10 / 100 / smallBytes
	pointerCount := total * 5 / 100 / 512
	if pointerCount < 1 {
		pointerCount = 1
	}

	random := rand.New(rand.NewSource(233))
	if err := os.MkdirAll(filepath.Join(src, "assets"), 0o777); err != nil {
		return perfFixture{}, err
	}
	for i := 0; i < bulkCount; i++ {
		path := filepath.Join(src, "assets", fmt.Sprintf("level_%d.bin", i))
		if err := writeRandomFile(path, bulkBytes, random); err != nil {
			return perfFixture{}, err
		}
	}
	if err := os.MkdirAll(filepath.Join(src, "textures"), 0o777); err != nil {
		return perfFixture{}, err
	}
	for i := 0; i < mediumCount; i++ {
		path := filepath.Join(src, "textures", fmt.Sprintf("tex_%d/%02d.dat", i%32, i))
		if err := writeRandomFile(path, mediumBytes, random); err != nil {
			return perfFixture{}, err
		}
	}
	for i := 0; i < smallCount; i++ {
		path := filepath.Join(src, "scripts", fmt.Sprintf("mod_%d", i%64), fmt.Sprintf("f_%d.cs", i))
		body := fmt.Sprintf("// file %d\nnamespace Game { public class C%d { public int V = %d; } }\n", i, i, random.Intn(100000))
		if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			return perfFixture{}, err
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			return perfFixture{}, err
		}
	}
	if err := os.MkdirAll(filepath.Join(src, "art"), 0o777); err != nil {
		return perfFixture{}, err
	}
	for i := 0; i < pointerCount; i++ {
		path := filepath.Join(src, "art", fmt.Sprintf("painting_%d.psd", i))
		body := fmt.Sprintf("version https://git-lfs.github.com/spec/v1\noid sha256:%064x\nsize %d\n", random.Uint64(), 512*1024+i)
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			return perfFixture{}, err
		}
	}
	if err := os.WriteFile(filepath.Join(src, ".gitattributes"), []byte("*.psd filter=lfs diff=lfs merge=lfs -text\n"), 0o644); err != nil {
		return perfFixture{}, err
	}
	fixture := perfFixture{
		BulkCount: bulkCount, BulkBytes: bulkBytes,
		MediumCount: mediumCount, MediumBytes: mediumBytes,
		SmallCount: smallCount, SmallBytes: smallBytes,
		PointerCount:  pointerCount,
		TotalFiles:    bulkCount + mediumCount + smallCount + pointerCount + 1,
		TotalBytes:    bulkCount*bulkBytes + mediumCount*mediumBytes + smallCount*smallBytes + pointerCount*512,
		GeneratedTime: time.Now().Format(time.RFC3339),
	}
	return fixture, nil
}

func writeRandomFile(path string, size int, random *rand.Rand) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		return err
	}
	buf := make([]byte, size)
	if _, err := random.Read(buf); err != nil {
		return err
	}
	return os.WriteFile(path, buf, 0o644)
}

func copyTree(from, to string) error {
	return filepath.Walk(from, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		target := filepath.Join(to, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o777)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o777); err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, info.Mode().Perm())
	})
}
