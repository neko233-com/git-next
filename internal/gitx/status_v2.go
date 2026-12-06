package gitx

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	git "github.com/go-git/go-git/v6"
	"github.com/go-git/go-git/v6/plumbing"
	gitindex "github.com/go-git/go-git/v6/plumbing/format/index"
	"github.com/go-git/go-git/v6/plumbing/object"
	"github.com/neko233-com/git-next/internal/cli"
)

type statusEntry struct {
	path   string
	orig   string
	rename bool
	x, y   byte
	mH     string
	mI     string
	mW     string
	hH     string
	hI     string
}

func (c *Context) statusSetting(repo *git.Repository, section, key string) string {
	full := section + "." + key
	for _, override := range c.Overrides {
		name, value, ok := strings.Cut(override, "=")
		if ok && strings.EqualFold(name, full) {
			return value
		}
	}
	cfg, err := repo.Config()
	if err != nil || cfg.Raw == nil {
		return ""
	}
	return cfg.Raw.Section(section).Options.Get(key)
}

func v2Mode(mode fmt.Stringer) string {
	if mode == nil {
		return "000000"
	}
	value := mode.String()
	if len(value) == 7 && value[0] == '0' {
		return value[1:]
	}
	return value
}

func quoteStatusPath(name string, quote bool) string {
	if !quote {
		return name
	}
	needs := false
	for i := 0; i < len(name); i++ {
		b := name[i]
		if b == '"' || b == '\\' || b < 0x20 || b >= 0x80 {
			needs = true
			break
		}
	}
	if !needs {
		return name
	}
	var out strings.Builder
	out.WriteByte('"')
	for i := 0; i < len(name); i++ {
		b := name[i]
		switch {
		case b == '"' || b == '\\':
			out.WriteByte('\\')
			out.WriteByte(b)
		case b == '\n':
			out.WriteString("\\n")
		case b == '\t':
			out.WriteString("\\t")
		case b == '\r':
			out.WriteString("\\r")
		case b < 0x20 || b >= 0x80:
			out.WriteString(fmt.Sprintf("\\%03o", b))
		default:
			out.WriteByte(b)
		}
	}
	out.WriteByte('"')
	return out.String()
}

func statusPathMatch(name string, specs []string) bool {
	if len(specs) == 0 {
		return true
	}
	for _, spec := range specs {
		if spec == "" || spec == "." {
			return true
		}
		if name == spec || strings.HasPrefix(name, spec+"/") {
			return true
		}
	}
	return false
}

func statusUnderPrefix(name, prefix string) bool {
	if prefix == "" {
		return true
	}
	return name == prefix || strings.HasPrefix(name, prefix+"/")
}

func statusRelative(name, prefix string) string {
	if prefix == "" {
		return name
	}
	if name == prefix {
		return path.Base(name)
	}
	return strings.TrimPrefix(name, prefix+"/")
}

func statusWorktreeMatches(repo *git.Repository, root, name string, idxEntry *gitindex.Entry, mW string) bool {
	if mW != v2Mode(idxEntry.Mode) {
		return false
	}
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
	if err != nil {
		return false
	}
	if blobHash(repo, data) == idxEntry.Hash {
		return true
	}
	// Tolerate CRLF<->LF round-trips when the text filter normalizes EOL.
	switch eolForPath(root, name) {
	case "crlf", "lf":
		normalized := strings.ReplaceAll(string(data), "\r\n", "\n")
		return blobHash(repo, []byte(normalized)) == idxEntry.Hash
	}
	return false
}

func statusWorktreeMode(root, name string) string {
	info, err := os.Stat(filepath.Join(root, filepath.FromSlash(name)))
	if err != nil {
		return "000000"
	}
	if info.Mode()&0o111 != 0 {
		return "100755"
	}
	return "100644"
}

func (c *Context) renderV2Status(repo *git.Repository, p *cli.Parsed, nul, branch bool) error {
	root, err := c.repoRoot(repo)
	if err != nil {
		return err
	}
	// Porcelain v2 paths are always repository-root-relative, and the
	// status covers the whole worktree even from a subdirectory.
	prefix := ""
	headFiles := map[string]object.TreeEntry{}
	if head, err := repo.Head(); err == nil {
		if commit, err := repo.CommitObject(head.Hash()); err == nil {
			if tree, err := commit.Tree(); err == nil {
				headFiles, _ = treePathMap(tree)
			}
		}
	}
	idx, err := repo.Storer.Index()
	if err != nil {
		return err
	}
	indexFiles := map[string]*gitindex.Entry{}
	intent := map[string]bool{}
	for _, entry := range idx.Entries {
		if entry.Stage != 0 {
			continue
		}
		if entry.IntentToAdd {
			intent[entry.Name] = true
			continue
		}
		indexFiles[entry.Name] = entry
	}
	work := map[string]bool{}
	_ = filepath.WalkDir(root, func(full string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, full)
		if err != nil {
			return nil
		}
		name := filepath.ToSlash(rel)
		if statusUnderPrefix(name, prefix) {
			work[name] = true
		}
		return nil
	})
	quote := true
	if strings.EqualFold(c.statusSetting(repo, "core", "quotePath"), "false") {
		quote = false
	}
	renames := true
	if strings.EqualFold(c.statusSetting(repo, "status", "renames"), "false") {
		renames = false
	}
	specs := []string{}
	if after, ok := p.AfterLiteral(); ok {
		for _, item := range after {
			repoSpec, err := c.repoPath(repo, item)
			if err != nil {
				return err
			}
			specs = append(specs, repoSpec)
		}
	}
	hexSize := repoHexSize(repo)
	zero := strings.Repeat("0", hexSize)
	entries := map[string]*statusEntry{}
	get := func(name string) *statusEntry {
		if entry, ok := entries[name]; ok {
			return entry
		}
		entry := &statusEntry{
			path: name, mH: "000000", mI: "000000", mW: "000000",
			hH: zero, hI: zero,
		}
		entries[name] = entry
		return entry
	}
	// Staged changes: HEAD tree compared with the index.
	for name, headEntry := range headFiles {
		entry := get(name)
		entry.mH = v2Mode(headEntry.Mode)
		entry.hH = headEntry.Hash.String()
		if idxEntry, ok := indexFiles[name]; ok {
			entry.mI = v2Mode(idxEntry.Mode)
			entry.hI = idxEntry.Hash.String()
			if idxEntry.Hash != headEntry.Hash || v2Mode(idxEntry.Mode) != v2Mode(headEntry.Mode) {
				entry.x = 'M'
			}
		} else {
			entry.x = 'D'
		}
	}
	for name, idxEntry := range indexFiles {
		if _, ok := headFiles[name]; ok {
			continue
		}
		entry := get(name)
		entry.x = 'A'
		entry.mI = v2Mode(idxEntry.Mode)
		entry.hI = idxEntry.Hash.String()
	}
	// Unstaged changes: index compared with the worktree.
	for name, idxEntry := range indexFiles {
		entry := get(name)
		entry.mI = v2Mode(idxEntry.Mode)
		entry.hI = idxEntry.Hash.String()
		if !work[name] {
			entry.y = 'D'
			continue
		}
		entry.mW = statusWorktreeMode(root, name)
		if !statusWorktreeMatches(repo, root, name, idxEntry, entry.mW) {
			entry.y = 'M'
		}
	}
	for name := range intent {
		entry := get(name)
		entry.y = 'A'
		entry.mW = statusWorktreeMode(root, name)
	}
	// Untracked files are only those absent from both HEAD and the index.
	untracked := []string{}
	untrackedMode := p.Get("untracked-files")
	if untrackedMode == "" {
		untrackedMode = "normal"
	}
	if untrackedMode != "no" && untrackedMode != "false" {
		for name := range work {
			if intent[name] {
				continue
			}
			if _, inIndex := indexFiles[name]; inIndex {
				continue
			}
			if _, inHead := headFiles[name]; inHead {
				continue
			}
			untracked = append(untracked, name)
		}
	}
	// Exact-content rename detection for staged additions and deletions.
	if renames {
		added := map[plumbing.Hash][]string{}
		deleted := map[plumbing.Hash][]string{}
		for name, entry := range entries {
			if entry.x == 'A' && entry.y == 0 {
				added[plumbing.NewHash(entry.hI)] = append(added[plumbing.NewHash(entry.hI)], name)
			}
			if entry.x == 'D' && entry.y == 0 {
				deleted[plumbing.NewHash(entry.hH)] = append(deleted[plumbing.NewHash(entry.hH)], name)
			}
		}
		for hash, adds := range added {
			dels := deleted[hash]
			if len(adds) != 1 || len(dels) != 1 {
				continue
			}
			newName, oldName := adds[0], dels[0]
			entry := entries[newName]
			entry.x = 'R'
			entry.orig = oldName
			entry.rename = true
			// HEAD side fields come from the rename source.
			old := entries[oldName]
			entry.mH = old.mH
			entry.hH = old.hH
			delete(entries, oldName)
		}
	}
	ordered := make([]*statusEntry, 0, len(entries))
	for _, entry := range entries {
		if entry.x == 0 && entry.y == 0 {
			continue
		}
		if !statusPathMatch(entry.path, specs) {
			continue
		}
		ordered = append(ordered, entry)
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].path < ordered[j].path })
	sep := "\n"
	if nul {
		sep = "\x00"
	}
	var out strings.Builder
	if branch {
		out.WriteString(c.branchHeader(repo, true, nul))
	}
	for _, entry := range ordered {
		x, y := entry.x, entry.y
		if x == 0 {
			x = '.'
		}
		if y == 0 {
			y = '.'
		}
		pathName := statusRelative(entry.path, prefix)
		if entry.rename {
			out.WriteString(fmt.Sprintf("2 %c%c N... %s %s %s %s %s R100 ", x, y, entry.mH, entry.mI, entry.mW, entry.hH, entry.hI))
			if nul {
				out.WriteString(pathName)
				out.WriteByte(0)
				out.WriteString(statusRelative(entry.orig, prefix))
			} else {
				out.WriteString(quoteStatusPath(pathName, quote))
				out.WriteByte('\t')
				out.WriteString(quoteStatusPath(statusRelative(entry.orig, prefix), quote))
			}
		} else {
			out.WriteString(fmt.Sprintf("1 %c%c N... %s %s %s %s %s ", x, y, entry.mH, entry.mI, entry.mW, entry.hH, entry.hI))
			if nul {
				out.WriteString(pathName)
			} else {
				out.WriteString(quoteStatusPath(pathName, quote))
			}
		}
		out.WriteString(sep)
	}
	if len(untracked) > 0 {
		labels := map[string]bool{}
		if untrackedMode == "all" {
			for _, name := range untracked {
				if statusPathMatch(name, specs) {
					labels[statusRelative(name, prefix)] = true
				}
			}
		} else {
			tracked := map[string]bool{}
			for name := range headFiles {
				tracked[name] = true
			}
			for name := range indexFiles {
				tracked[name] = true
			}
			for _, name := range untracked {
				if !statusPathMatch(name, specs) {
					continue
				}
				rel := statusRelative(name, prefix)
				parts := strings.Split(rel, "/")
				label := rel
				for i := 1; i < len(parts); i++ {
					dir := strings.Join(parts[:i], "/")
					hasTracked := false
					needle := dir + "/"
					if prefix != "" {
						needle = prefix + "/" + needle
					}
					for trackedName := range tracked {
						if strings.HasPrefix(trackedName, needle) {
							hasTracked = true
							break
						}
					}
					if !hasTracked {
						label = dir + "/"
						break
					}
				}
				labels[label] = true
			}
		}
		sorted := make([]string, 0, len(labels))
		for label := range labels {
			sorted = append(sorted, label)
		}
		sort.Strings(sorted)
		for _, label := range sorted {
			out.WriteString("? ")
			if nul {
				out.WriteString(label)
			} else {
				out.WriteString(quoteStatusPath(label, quote))
			}
			out.WriteString(sep)
		}
	}
	fmt.Print(out.String())
	return nil
}
