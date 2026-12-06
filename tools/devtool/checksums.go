// Copyright 2026 git-next contributors. MIT license.
package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

func init() {
	register("checksums", "Write SHA256SUMS over release assets, sorted by file name", "dir?", writeChecksums)
}

// writeChecksums produces the exact `<sha256>  <name>` layout the installers
// verify, using LF endings and lower-case hex so Windows and POSIX agree byte
// for byte. Keeping it in Go removes the last PowerShell/POSIX split here.
func writeChecksums(a *app, o options) error {
	dir := a.path(o.value("dir", "target/release-assets"))
	entries, e := os.ReadDir(dir)
	if e != nil {
		return e
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || entry.Name() == "SHA256SUMS" {
			continue
		}
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	if len(names) == 0 {
		return fmt.Errorf("no release assets in %s", dir)
	}
	body := ""
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		body += fmt.Sprintf("%x  %s\n", sum, name)
	}
	target := filepath.Join(dir, "SHA256SUMS")
	if e = os.WriteFile(target, []byte(body), 0644); e != nil {
		return e
	}
	fmt.Fprint(a.out, body)
	return nil
}
