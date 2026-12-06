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
	"github.com/go-git/go-git/v6/plumbing/filemode"
	gitindex "github.com/go-git/go-git/v6/plumbing/format/index"
	"github.com/go-git/go-git/v6/plumbing/object"
	"github.com/neko233-com/git-next/internal/cli"
)

// repoRoot returns the working tree root for a non-bare repository.
func (c *Context) repoRoot(repo *git.Repository) (string, error) {
	dir, err := c.gitDirectory(repo)
	if err != nil {
		return "", err
	}
	return filepath.Dir(dir), nil
}

// cwdPrefix returns the slash-separated path from the repository root to the
// current directory. Git pathspecs are relative to the current directory.
func (c *Context) cwdPrefix(repo *git.Repository) (string, error) {
	root, err := c.repoRoot(repo)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(root, c.Dir)
	if err != nil {
		return "", err
	}
	if rel == "." {
		return "", nil
	}
	return filepath.ToSlash(rel), nil
}

func (c *Context) repoPath(repo *git.Repository, spec string) (string, error) {
	prefix, err := c.cwdPrefix(repo)
	if err != nil {
		return "", err
	}
	spec = strings.TrimPrefix(filepath.ToSlash(spec), "./")
	if filepath.IsAbs(spec) {
		root, err := c.repoRoot(repo)
		if err != nil {
			return "", err
		}
		rel, err := filepath.Rel(root, spec)
		if err != nil {
			return "", err
		}
		spec = filepath.ToSlash(rel)
	}
	joined := path.Clean(path.Join(prefix, spec))
	if joined == "." {
		return "", nil
	}
	if joined == ".." || strings.HasPrefix(joined, "../") {
		return "", fmt.Errorf("pathspec %q is outside the repository", spec)
	}
	return joined, nil
}

func treePathMap(tree *object.Tree) (map[string]object.TreeEntry, error) {
	out := map[string]object.TreeEntry{}
	iter := tree.Files()
	defer iter.Close()
	err := iter.ForEach(func(file *object.File) error {
		out[file.Name] = object.TreeEntry{Name: file.Name, Hash: file.Hash, Mode: file.Mode}
		return nil
	})
	return out, err
}

func indexPathMap(idx *gitindex.Index) map[string]*gitindex.Entry {
	out := map[string]*gitindex.Entry{}
	for _, entry := range idx.Entries {
		if entry.Stage == 0 {
			out[entry.Name] = entry
		}
	}
	return out
}

// expandPathspecs validates every pathspec before any write. A missing path is
// an error, matching git restore/reset refusing to touch the repository.
func expandPathspecs(candidates map[string]bool, specs []string) ([]string, error) {
	selected := map[string]bool{}
	for _, spec := range specs {
		found := false
		if spec == "" || spec == "." {
			for name := range candidates {
				selected[name] = true
				found = true
			}
			if !found {
				return nil, fmt.Errorf("pathspec %q did not match any file(s) known to git", spec)
			}
			continue
		}
		if candidates[spec] {
			selected[spec] = true
			continue
		}
		prefix := spec + "/"
		for name := range candidates {
			if strings.HasPrefix(name, prefix) {
				selected[name] = true
				found = true
			}
		}
		if !found {
			return nil, fmt.Errorf("pathspec %q did not match any file(s) known to git", spec)
		}
	}
	out := make([]string, 0, len(selected))
	for name := range selected {
		out = append(out, name)
	}
	sort.Strings(out)
	return out, nil
}

type restoreSource struct {
	exists bool
	hash   plumbing.Hash
	mode   filemode.FileMode
}

func (c *Context) restoreEntries(repo *git.Repository, tree *object.Tree, idx *gitindex.Index, source string) (map[string]bool, map[string]restoreSource, error) {
	entries := map[string]restoreSource{}
	candidates := map[string]bool{}
	switch source {
	case "index":
		for name, entry := range indexPathMap(idx) {
			candidates[name] = true
			entries[name] = restoreSource{exists: true, hash: entry.Hash, mode: entry.Mode}
		}
	case "tree":
		files, err := treePathMap(tree)
		if err != nil {
			return nil, nil, err
		}
		for name, entry := range files {
			candidates[name] = true
			entries[name] = restoreSource{exists: true, hash: entry.Hash, mode: entry.Mode}
		}
		// A source tree may not contain paths that the index knows about.
		// Git still accepts those pathspecs and removes the path when the
		// source does not have it.
		for name := range indexPathMap(idx) {
			candidates[name] = true
		}
	default:
		return nil, nil, fmt.Errorf("unknown restore source %q", source)
	}
	return candidates, entries, nil
}

func eolForPath(root, name string) string {
	// Minimal .gitattributes reader: the last matching line wins. It supports
	// the text/eol attributes used by the acceptance fixtures and by Git's
	// default text normalization.
	dir := path.Dir(name)
	for {
		file := filepath.Join(root, filepath.FromSlash(path.Join(dir, ".gitattributes")))
		if data, err := os.ReadFile(file); err == nil {
			for _, line := range strings.Split(string(data), "\n") {
				line = strings.TrimSpace(line)
				if line == "" || strings.HasPrefix(line, "#") {
					continue
				}
				fields := strings.Fields(line)
				if len(fields) < 2 {
					continue
				}
				if matched, _ := path.Match(fields[0], path.Base(name)); !matched {
					continue
				}
				eol := ""
				text := true
				for _, attr := range fields[1:] {
					switch {
					case attr == "-text" || attr == "binary":
						text = false
					case attr == "text":
						text = true
					case strings.HasPrefix(attr, "eol="):
						eol = strings.TrimPrefix(attr, "eol=")
					}
				}
				if !text {
					return ""
				}
				if eol != "" {
					return eol
				}
				return "lf"
			}
		}
		if dir == "." || dir == "/" || dir == "" {
			break
		}
		dir = path.Dir(dir)
	}
	return ""
}

func checkoutBytes(data []byte, eol string) []byte {
	switch eol {
	case "crlf":
		s := strings.ReplaceAll(string(data), "\r\n", "\n")
		return []byte(strings.ReplaceAll(s, "\n", "\r\n"))
	case "lf":
		return []byte(strings.ReplaceAll(string(data), "\r\n", "\n"))
	default:
		return data
	}
}

func (c *Context) writeWorktreeFile(repo *git.Repository, name string, src restoreSource) error {
	root, err := c.repoRoot(repo)
	if err != nil {
		return err
	}
	full := filepath.Join(root, filepath.FromSlash(name))
	if !src.exists {
		if err := os.Remove(full); err != nil && !os.IsNotExist(err) {
			return err
		}
		for dir := filepath.Dir(full); dir != root && strings.HasPrefix(dir, root); dir = filepath.Dir(dir) {
			if err := os.Remove(dir); err != nil {
				break
			}
		}
		return nil
	}
	data, err := blobData(repo, src.hash)
	if err != nil {
		return err
	}
	data = checkoutBytes(data, eolForPath(root, name))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return err
	}
	perm := os.FileMode(0o644)
	if src.mode == filemode.Executable {
		perm = 0o755
	}
	return os.WriteFile(full, data, perm)
}

func setIndexEntry(idx *gitindex.Index, name string, src restoreSource) {
	kept := idx.Entries[:0]
	for _, entry := range idx.Entries {
		if entry.Name != name {
			kept = append(kept, entry)
		}
	}
	idx.Entries = kept
	if src.exists {
		idx.Entries = append(idx.Entries, &gitindex.Entry{
			Name: name, Hash: src.hash, Mode: src.mode, Stage: 0,
		})
	}
}

func (c *Context) cmdRestore(p *cli.Parsed) error {
	repo, _, err := c.repoAndWorktree()
	if err != nil {
		return err
	}
	if err := c.checkIndexLock(repo); err != nil {
		return err
	}
	paths := p.Positional()
	if len(paths) == 0 {
		return fmt.Errorf("restore requires at least one path")
	}
	staged := p.Has("staged")
	worktree := p.Has("worktree")
	if !staged && !worktree {
		worktree = true
	}
	source := p.Get("source")
	useTree := source != ""
	if source == "" {
		if staged {
			source = "HEAD"
			useTree = true
		} else {
			source = "index"
		}
	}
	var tree *object.Tree
	if useTree {
		tree, err = treeForRevision(repo, source)
		if err != nil {
			return err
		}
	}
	idx, err := repo.Storer.Index()
	if err != nil {
		return err
	}
	srcKind := "index"
	if useTree {
		srcKind = "tree"
	}
	candidates, entries, err := c.restoreEntries(repo, tree, idx, srcKind)
	if err != nil {
		return err
	}
	repoSpecs := make([]string, 0, len(paths))
	for _, spec := range paths {
		repoSpec, err := c.repoPath(repo, spec)
		if err != nil {
			return err
		}
		repoSpecs = append(repoSpecs, repoSpec)
	}
	selected, err := expandPathspecs(candidates, repoSpecs)
	if err != nil {
		return err
	}
	if staged {
		for _, name := range selected {
			src := entries[name]
			setIndexEntry(idx, name, src)
		}
		if err := repo.Storer.SetIndex(idx); err != nil {
			return err
		}
	}
	if worktree {
		for _, name := range selected {
			src := entries[name]
			if err := c.writeWorktreeFile(repo, name, src); err != nil {
				return err
			}
		}
	}
	return nil
}
