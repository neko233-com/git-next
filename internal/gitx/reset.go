package gitx

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	git "github.com/go-git/go-git/v6"
	"github.com/go-git/go-git/v6/plumbing"
	gitindex "github.com/go-git/go-git/v6/plumbing/format/index"
	"github.com/go-git/go-git/v6/plumbing/object"
	"github.com/neko233-com/git-next/internal/cli"
)

func (c *Context) checkPathLocks(repo *git.Repository, names ...string) error {
	dir, err := c.gitDirectory(repo)
	if err != nil {
		return err
	}
	for _, name := range names {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(name))); err == nil {
			return fmt.Errorf("another writer holds %s", name)
		}
	}
	return nil
}

func indexFromTree(tree *object.Tree) (*gitindex.Index, error) {
	files, err := treePathMap(tree)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	idx := &gitindex.Index{Version: 2}
	for _, name := range names {
		entry := files[name]
		idx.Entries = append(idx.Entries, &gitindex.Entry{Name: name, Hash: entry.Hash, Mode: entry.Mode, Stage: 0})
	}
	return idx, nil
}

func (c *Context) writeReflog(repo *git.Repository, old, new plumbing.Hash, message string, branchChanged bool) error {
	dir, err := c.gitDirectory(repo)
	if err != nil {
		return err
	}
	sigAuthor, sigCommitter := commitSignature(repo)
	_ = sigAuthor
	name := sigCommitter.Name
	if name == "" {
		name = "git-next"
	}
	email := sigCommitter.Email
	if email == "" {
		email = "git-next@localhost"
	}
	when := sigCommitter.When
	if when.IsZero() {
		when = time.Now()
	}
	line := fmt.Sprintf("%s %s %s <%s> %d %s\t%s\n", old.String(), new.String(), name, email, when.Unix(), when.Format("-0700"), message)
	var files []string
	files = append(files, filepath.Join(dir, "logs", "HEAD"))
	if branchChanged {
		if branch := currentBranchName(repo); branch != "" {
			files = append(files, filepath.Join(dir, "logs", "refs", "heads", filepath.FromSlash(branch)))
		}
	}
	for _, file := range files {
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return err
		}
		f, err := os.OpenFile(file, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		if _, err := f.WriteString(line); err != nil {
			f.Close()
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
	}
	return nil
}

func (c *Context) setHead(repo *git.Repository, hash plumbing.Hash) error {
	head, err := repo.Reference(plumbing.HEAD, false)
	if err == nil && head.Type() == plumbing.SymbolicReference {
		return repo.Storer.SetReference(plumbing.NewHashReference(head.Target(), hash))
	}
	return repo.Storer.SetReference(plumbing.NewHashReference(plumbing.HEAD, hash))
}

func (c *Context) writeOrigHead(repo *git.Repository, hash plumbing.Hash) error {
	dir, err := c.gitDirectory(repo)
	if err != nil {
		return err
	}
	return atomicWrite(filepath.Join(dir, "ORIG_HEAD"), []byte(hash.String()+"\n"))
}

func (c *Context) unstagedLines(repo *git.Repository, wt *git.Worktree) (string, error) {
	status, err := wt.Status()
	if err != nil {
		return "", err
	}
	idx, err := repo.Storer.Index()
	if err != nil {
		return "", err
	}
	indexEntries := indexPathMap(idx)
	root, err := c.repoRoot(repo)
	if err != nil {
		return "", err
	}
	paths := make([]string, 0, len(status))
	for path := range status {
		paths = append(paths, filepath.ToSlash(path))
	}
	sort.Strings(paths)
	var out strings.Builder
	for _, path := range paths {
		item := status[path]
		code := byte(0)
		switch item.Worktree {
		case 'M':
			code = 'M'
		case 'D':
			code = 'D'
		case 'A':
			code = 'A'
		}
		if code == 0 {
			continue
		}
		if code == 'M' {
			entry, ok := indexEntries[path]
			if ok {
				data, readErr := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
				if readErr == nil {
					normalized := data
					switch eolForPath(root, path) {
					case "crlf", "lf":
						normalized = []byte(strings.ReplaceAll(string(data), "\r\n", "\n"))
					}
					if blobHash(repo, normalized) == entry.Hash {
						continue
					}
				}
			}
		}
		out.WriteByte(code)
		out.WriteByte('\t')
		out.WriteString(path)
		out.WriteByte('\n')
	}
	return out.String(), nil
}

// hardReset moves the branch, replaces the index, and restores the worktree
// from the target tree with the repository's end-of-line rules.
func (c *Context) hardReset(repo *git.Repository, target *object.Tree) error {
	idx, err := repo.Storer.Index()
	if err != nil {
		return err
	}
	oldFiles := indexPathMap(idx)
	targetFiles, err := treePathMap(target)
	if err != nil {
		return err
	}
	root, err := c.repoRoot(repo)
	if err != nil {
		return err
	}
	for name := range oldFiles {
		if _, ok := targetFiles[name]; ok {
			continue
		}
		full := filepath.Join(root, filepath.FromSlash(name))
		if err := os.Remove(full); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	for name, entry := range targetFiles {
		if err := c.writeWorktreeFile(repo, name, restoreSource{exists: true, hash: entry.Hash, mode: entry.Mode}); err != nil {
			return err
		}
	}
	newIdx, err := indexFromTree(target)
	if err != nil {
		return err
	}
	return repo.Storer.SetIndex(newIdx)
}

func (c *Context) cmdReset(p *cli.Parsed) error {
	repo, wt, err := c.repoAndWorktree()
	if err != nil {
		return err
	}
	if err := c.checkIndexLock(repo); err != nil {
		return err
	}
	revision := "HEAD"
	var paths []string
	if after, hasLiteral := p.AfterLiteral(); hasLiteral {
		paths = after
		before := p.BeforeLiteral()
		if len(before) > 1 {
			return fmt.Errorf("reset accepts at most one revision")
		}
		if len(before) == 1 {
			revision = before[0]
		}
	} else {
		before := p.BeforeLiteral()
		if len(before) > 1 {
			return fmt.Errorf("reset accepts at most one revision")
		}
		if len(before) == 1 {
			revision = before[0]
		}
	}
	soft := p.Has("soft")
	hard := p.Has("hard")
	if p.Has("merge") || p.Has("keep") {
		return fmt.Errorf("reset --merge/--keep is not supported")
	}
	revHash, err := resolve(repo, revision)
	if err != nil {
		return err
	}
	hash := plumbing.NewHash(revHash)
	target, err := treeForRevision(repo, revHash)
	if err != nil {
		return err
	}
	head, headErr := repo.Head()
	oldHash := plumbing.ZeroHash
	if headErr == nil {
		oldHash = head.Hash()
	}
	if len(paths) > 0 {
		if soft || hard {
			return fmt.Errorf("reset --soft/--hard cannot be combined with paths")
		}
		return c.resetPaths(repo, wt, target, revision, paths)
	}
	if soft {
		if err := c.checkPathLocks(repo, "HEAD.lock", "refs/heads/"+currentBranchName(repo)+".lock"); err != nil {
			return err
		}
		if oldHash != plumbing.ZeroHash {
			if err := c.writeOrigHead(repo, oldHash); err != nil {
				return err
			}
		}
		if err := c.setHead(repo, hash); err != nil {
			return err
		}
		if err := c.writeReflog(repo, oldHash, hash, "reset: moving to "+revision, oldHash != hash); err != nil {
			return err
		}
		return nil
	}
	if hard {
		if err := c.checkPathLocks(repo, "HEAD.lock", "refs/heads/"+currentBranchName(repo)+".lock", "ORIG_HEAD.lock"); err != nil {
			return err
		}
		if oldHash != plumbing.ZeroHash {
			if err := c.writeOrigHead(repo, oldHash); err != nil {
				return err
			}
		}
		if err := c.hardReset(repo, target); err != nil {
			return err
		}
		if err := c.setHead(repo, hash); err != nil {
			return err
		}
		if err := c.writeReflog(repo, oldHash, hash, "reset: moving to "+revision, oldHash != hash); err != nil {
			return err
		}
		commit, err := repo.CommitObject(hash)
		if err == nil {
			subject := strings.SplitN(commit.Message, "\n", 2)[0]
			fmt.Printf("HEAD is now at %s %s\n", hash.String()[:7], subject)
		}
		return nil
	}
	if err := c.checkPathLocks(repo, "HEAD.lock", "refs/heads/"+currentBranchName(repo)+".lock"); err != nil {
		return err
	}
	if oldHash != plumbing.ZeroHash {
		if err := c.writeOrigHead(repo, oldHash); err != nil {
			return err
		}
	}
	newIdx, err := indexFromTree(target)
	if err != nil {
		return err
	}
	if err := repo.Storer.SetIndex(newIdx); err != nil {
		return err
	}
	if err := c.setHead(repo, hash); err != nil {
		return err
	}
	if err := c.writeReflog(repo, oldHash, hash, "reset: moving to "+revision, oldHash != hash); err != nil {
		return err
	}
	lines, err := c.unstagedLines(repo, wt)
	if err != nil {
		return err
	}
	fmt.Print("Unstaged changes after reset:\n" + lines)
	return nil
}

func (c *Context) resetPaths(repo *git.Repository, wt *git.Worktree, tree *object.Tree, revision string, paths []string) error {
	idx, err := repo.Storer.Index()
	if err != nil {
		return err
	}
	treeFiles, err := treePathMap(tree)
	if err != nil {
		return err
	}
	candidates := map[string]bool{}
	for name := range treeFiles {
		candidates[name] = true
	}
	for name := range indexPathMap(idx) {
		candidates[name] = true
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
	for _, name := range selected {
		entry, ok := treeFiles[name]
		src := restoreSource{exists: ok}
		if ok {
			src.hash = entry.Hash
			src.mode = entry.Mode
		}
		setIndexEntry(idx, name, src)
	}
	if err := repo.Storer.SetIndex(idx); err != nil {
		return err
	}
	lines, err := c.unstagedLines(repo, wt)
	if err != nil {
		return err
	}
	fmt.Print("Unstaged changes after reset:\n" + lines)
	return nil
}
