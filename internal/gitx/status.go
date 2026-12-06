package gitx

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	git "github.com/go-git/go-git/v6"
	"github.com/go-git/go-git/v6/plumbing"
	"github.com/go-git/go-git/v6/plumbing/object"
	"github.com/neko233-com/git-next/internal/cli"
)

func (c *Context) checkIndexLock(repo *git.Repository) error {
	dir, err := c.gitDirectory(repo)
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, "index.lock")); err == nil {
		return fmt.Errorf("another writer holds the index lock")
	}
	return nil
}

func (c *Context) cmdAdd(p *cli.Parsed) error {
	repo, wt, err := c.repoAndWorktree()
	if err != nil {
		return err
	}
	if err := c.checkIndexLock(repo); err != nil {
		return err
	}
	paths := p.Positional()
	if p.Has("all") || len(paths) == 0 {
		if !p.Has("all") {
			return fmt.Errorf("add requires paths or --all")
		}
		return wt.AddWithOptions(&git.AddOptions{All: true})
	}
	for _, path := range paths {
		if err := wt.AddWithOptions(&git.AddOptions{Path: filepath.ToSlash(path)}); err != nil {
			return err
		}
	}
	return nil
}

func stripspace(message string, dropComments bool) string {
	lines := strings.Split(message, "\n")
	out := make([]string, 0, len(lines))
	blank := false
	for _, line := range lines {
		line = strings.TrimRight(line, " \t\r")
		if dropComments && strings.HasPrefix(line, "#") {
			continue
		}
		if line == "" {
			if len(out) > 0 && !blank {
				out = append(out, "")
				blank = true
			}
			continue
		}
		out = append(out, line)
		blank = false
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return strings.Join(out, "\n") + "\n"
}

func cleanupMessage(message, mode string) string {
	switch mode {
	case "verbatim":
		return message
	case "scissors":
		// git commit -m applies the same whitespace cleanup as --cleanup=whitespace;
		// the scissors marker only truncates when the message comes from an editor.
		return stripspace(message, false)
	case "whitespace":
		return stripspace(message, false)
	case "strip", "":
		return stripspace(message, true)
	default:
		return strings.TrimSpace(message) + "\n"
	}
}

func (c *Context) runHook(repo *git.Repository, name string) error {
	dir, err := c.gitDirectory(repo)
	if err != nil {
		return err
	}
	hook := filepath.Join(dir, "hooks", name)
	info, err := os.Stat(hook)
	if err != nil || info.IsDir() {
		return nil
	}
	root := filepath.Dir(dir)
	if c.WorkTree != "" {
		root = c.WorkTree
	}
	env := append(os.Environ(),
		"GIT_DIR="+dir,
		"GIT_WORK_TREE="+root,
		"GIT_INDEX_FILE="+filepath.Join(dir, "index"),
	)
	if runtime.GOOS == "windows" {
		data, err := os.ReadFile(hook)
		if err != nil {
			return err
		}
		if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(string(data))), "@echo") {
			return fmt.Errorf("hook %s is not a Windows batch file; cannot execute it without a POSIX shell", name)
		}
		tmp, err := os.CreateTemp("", "git-next-hook-*.bat")
		if err != nil {
			return err
		}
		tmpName := tmp.Name()
		defer os.Remove(tmpName)
		if _, err := tmp.Write(data); err != nil {
			tmp.Close()
			return err
		}
		if err := tmp.Close(); err != nil {
			return err
		}
		comspec := os.Getenv("COMSPEC")
		if comspec == "" {
			comspec = filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe")
		}
		if comspec == "" {
			comspec = `C:\Windows\System32\cmd.exe`
		}
		cmd := exec.Command(comspec, "/d", "/c", "call", tmpName)
		cmd.Dir = root
		cmd.Env = env
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("hook %s failed: %w", name, err)
		}
		return nil
	}
	if info.Mode()&0o111 == 0 {
		return nil
	}
	cmd := exec.Command(hook)
	cmd.Dir = root
	cmd.Env = env
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("hook %s failed: %w", name, err)
	}
	return nil
}

func (c *Context) cmdCommit(p *cli.Parsed) error {
	repo, wt, err := c.repoAndWorktree()
	if err != nil {
		return err
	}
	if err := c.checkIndexLock(repo); err != nil {
		return err
	}
	messages := p.All("message")
	message := strings.Join(messages, "\n\n")
	if message == "" {
		if !p.Has("no-edit") {
			return fmt.Errorf("pass -m for a commit message, or --no-edit to finish a pending merge; interactive message editing is not yet supported")
		}
		dir, err := c.gitDirectory(repo)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(filepath.Join(dir, "MERGE_MSG"))
		if err != nil {
			return fmt.Errorf("no pending commit message: %w", err)
		}
		message = string(data)
	}
	cleanup := p.Get("cleanup")
	if cleanup == "" {
		if cfg, err := repo.Config(); err == nil && cfg.Raw != nil {
			for _, section := range cfg.Raw.Sections {
				if section.IsName("commit") {
					cleanup = section.Options.Get("cleanup")
				}
			}
		}
	}
	message = cleanupMessage(message, cleanup)
	author, committer := commitSignature(repo)
	if err := c.runHook(repo, "pre-commit"); err != nil {
		return err
	}
	root := false
	var parents []plumbing.Hash
	if head, headErr := repo.Head(); headErr == nil {
		parents = append(parents, head.Hash())
	} else {
		root = true
	}
	if dir, dirErr := c.gitDirectory(repo); dirErr == nil {
		if data, readErr := os.ReadFile(filepath.Join(dir, "MERGE_HEAD")); readErr == nil {
			for _, line := range strings.Split(string(data), "\n") {
				line = strings.TrimSpace(line)
				if line != "" {
					parents = append(parents, plumbing.NewHash(line))
				}
			}
		}
	}
	if len(parents) == 1 {
		// A normal commit still lets go-git derive the single parent.
		parents = nil
	}
	opts := &git.CommitOptions{
		Author: author, Committer: committer, All: p.Has("all"),
		AllowEmptyCommits: p.Has("allow-empty"), Parents: parents,
	}
	hash, err := wt.Commit(message, opts)
	if err != nil {
		return err
	}
	if !p.Has("quiet") {
		printCommitSummary(repo, hash, message, root)
	}
	if dir, dirErr := c.gitDirectory(repo); dirErr == nil {
		_ = os.Remove(filepath.Join(dir, "MERGE_MSG"))
		_ = os.Remove(filepath.Join(dir, "MERGE_HEAD"))
	}
	return nil
}

// printCommitSummary writes the one-line summary and change counts Git prints
// after a successful commit; -q suppresses it.
func printCommitSummary(repo *git.Repository, hash plumbing.Hash, message string, root bool) {
	commit, err := repo.CommitObject(hash)
	if err != nil {
		return
	}
	subject := strings.SplitN(strings.TrimSpace(message), "\n", 2)[0]
	branch := currentBranchName(repo)
	if branch == "" {
		branch = "detached HEAD"
	}
	marker := ""
	if root {
		marker = " (root-commit)"
	}
	fmt.Printf("[%s%s %s] %s\n", branch, marker, shortHash(hash.String()), subject)
	stats, err := commit.Stats()
	if err != nil || len(stats) == 0 {
		return
	}
	insertions, deletions := 0, 0
	for _, stat := range stats {
		insertions += stat.Addition
		deletions += stat.Deletion
	}
	fmt.Printf(" %d %s changed", len(stats), plural(len(stats), "file", "files"))
	if insertions > 0 {
		fmt.Printf(", %d %s(+)", insertions, plural(insertions, "insertion", "insertions"))
	}
	if deletions > 0 {
		fmt.Printf(", %d %s(-)", deletions, plural(deletions, "deletion", "deletions"))
	}
	fmt.Println()
}

func plural(count int, one, many string) string {
	if count == 1 {
		return one
	}
	return many
}

func quotePorcelainPath(path string) string {
	if !strings.ContainsAny(path, " \t\n\r\"\\") {
		return path
	}
	var out strings.Builder
	out.WriteByte('"')
	for _, r := range path {
		switch r {
		case '\\', '"':
			out.WriteByte('\\')
			out.WriteRune(r)
		case '\n':
			out.WriteString("\\n")
		case '\t':
			out.WriteString("\\t")
		case '\r':
			out.WriteString("\\r")
		default:
			out.WriteRune(r)
		}
	}
	out.WriteByte('"')
	return out.String()
}

func currentBranchName(repo *git.Repository) string {
	head, err := repo.Head()
	if err == nil && head.Name().IsBranch() {
		return head.Name().Short()
	}
	ref, refErr := repo.Reference(plumbing.HEAD, false)
	if refErr == nil && ref.Type() == plumbing.SymbolicReference {
		name := ref.Target()
		if name.IsBranch() {
			return name.Short()
		}
	}
	return ""
}

func headHash(repo *git.Repository) string {
	head, err := repo.Head()
	if err != nil {
		return strings.Repeat("0", repoHexSize(repo))
	}
	return head.Hash().String()
}

func branchUpstream(repo *git.Repository, branch string) (plumbing.ReferenceName, bool) {
	cfg, err := repo.Config()
	if err != nil {
		return "", false
	}
	remote := ""
	merge := ""
	for _, section := range cfg.Raw.Sections {
		if !section.IsName("branch") {
			continue
		}
		for _, subsection := range section.Subsections {
			if subsection.IsName(branch) {
				remote = subsection.Options.Get("remote")
				merge = subsection.Options.Get("merge")
			}
		}
	}
	if remote == "" || merge == "" {
		return "", false
	}
	return plumbing.NewRemoteReferenceName(remote, strings.TrimPrefix(merge, "refs/heads/")), true
}

func (c *Context) branchHeader(repo *git.Repository, v2, nul bool) string {
	sep := "\n"
	if nul {
		sep = "\x00"
	}
	branch := currentBranchName(repo)
	upstream, hasUpstream := branchUpstream(repo, branch)
	if v2 {
		oid := headHash(repo)
		if _, err := repo.Head(); err != nil {
			oid = "(initial)"
		}
		out := fmt.Sprintf("# branch.oid %s%s# branch.head %s%s", oid, sep, branch, sep)
		if hasUpstream {
			out += fmt.Sprintf("# branch.upstream %s%s", upstream.Short(), sep)
			if reference, err := repo.Reference(upstream, true); err == nil {
				ahead, behind := 0, 0
				if head, err := repo.Head(); err == nil {
					ahead, behind = countDivergence(repo, head.Hash(), reference.Hash())
				}
				out += fmt.Sprintf("# branch.ab +%d -%d%s", ahead, behind, sep)
			}
		}
		return out
	}
	if branch == "" {
		return "## HEAD (no branch)" + sep
	}
	if _, err := repo.Head(); err != nil {
		return "## No commits yet on " + branch + sep
	}
	out := "## " + branch
	if hasUpstream {
		out += "..." + upstream.Short()
		if reference, err := repo.Reference(upstream, true); err == nil {
			if head, err := repo.Head(); err == nil {
				ahead, behind := countDivergence(repo, head.Hash(), reference.Hash())
				var parts []string
				if ahead > 0 {
					parts = append(parts, fmt.Sprintf("ahead %d", ahead))
				}
				if behind > 0 {
					parts = append(parts, fmt.Sprintf("behind %d", behind))
				}
				if len(parts) > 0 {
					out += " [" + strings.Join(parts, ", ") + "]"
				}
			}
		} else {
			out += " [gone]"
		}
	}
	return out + sep
}

func countDivergence(repo *git.Repository, local, upstream plumbing.Hash) (int, int) {
	localIter, err := repo.Log(&git.LogOptions{From: local})
	if err != nil {
		return 0, 0
	}
	localSet := map[plumbing.Hash]bool{}
	_ = localIter.ForEach(func(commit *object.Commit) error {
		localSet[commit.Hash] = true
		return nil
	})
	localIter.Close()
	upIter, err := repo.Log(&git.LogOptions{From: upstream})
	if err != nil {
		return 0, 0
	}
	ahead, behind := 0, 0
	_ = upIter.ForEach(func(commit *object.Commit) error {
		if localSet[commit.Hash] {
			return storerStop
		}
		behind++
		return nil
	})
	upIter.Close()
	for hash := range localSet {
		if hash == upstream {
			break
		}
	}
	for hash := range localSet {
		iter, err := repo.Log(&git.LogOptions{From: hash})
		if err != nil {
			continue
		}
		found := false
		_ = iter.ForEach(func(commit *object.Commit) error {
			if commit.Hash == upstream {
				found = true
				return storerStop
			}
			return nil
		})
		iter.Close()
		if !found {
			ahead++
		}
	}
	return ahead, behind
}

func (c *Context) cmdStatus(p *cli.Parsed) error {
	repo, wt, err := c.repoAndWorktree()
	if err != nil {
		return err
	}
	porcelain := p.Get("porcelain")
	nul := p.Has("nul")
	v2 := porcelain == "v2" || porcelain == "2"
	isPorcelain := porcelain != "" || nul
	short := p.Has("short")
	branch := p.Has("branch")
	if v2 {
		return c.renderV2Status(repo, p, nul, branch)
	}
	status, err := wt.StatusWithOptions(git.StatusOptions{Strategy: git.Preload})
	if err != nil {
		return err
	}
	paths := make([]string, 0, len(status))
	for path := range status {
		paths = append(paths, filepath.ToSlash(path))
	}
	sort.Strings(paths)
	var out strings.Builder
	recordSep := "\n"
	if nul {
		recordSep = "\x00"
	}
	if branch && (isPorcelain || short) {
		out.WriteString(c.branchHeader(repo, v2, nul))
	}
	if !isPorcelain && !short {
		return c.renderLongStatus(repo, status, paths, branch)
	}
	grouped := [3][]string{}
	for _, path := range paths {
		item := status[path]
		if item.Staging == ' ' && item.Worktree == ' ' {
			continue
		}
		group := 0
		if item.Worktree == '?' && item.Staging == '?' {
			group = 1
		}
		grouped[group] = append(grouped[group], path)
	}
	for group := 0; group < 3; group++ {
		for _, path := range grouped[group] {
			item := status[path]
			if v2 {
				if item.Worktree == '?' && item.Staging == '?' {
					out.WriteString("? " + path + recordSep)
				} else {
					out.WriteString(c.renderV2Row(repo, path, item))
					out.WriteString(recordSep)
				}
				continue
			}
			out.WriteString(string(item.Staging))
			out.WriteString(string(item.Worktree))
			out.WriteByte(' ')
			if nul {
				out.WriteString(path)
				out.WriteByte(0)
			} else {
				out.WriteString(quotePorcelainPath(path))
				out.WriteByte('\n')
			}
		}
	}
	fmt.Print(out.String())
	return nil
}

func (c *Context) renderV2Row(repo *git.Repository, path string, item *git.FileStatus) string {
	mH, mI, mW := "000000", "000000", "000000"
	hexSize := repoHexSize(repo)
	hH, hI := strings.Repeat("0", hexSize), strings.Repeat("0", hexSize)
	if commit, err := repo.CommitObject(plumbing.NewHash(headHash(repo))); err == nil {
		if tree, err := commit.Tree(); err == nil {
			if file, err := tree.File(path); err == nil {
				mH = "100644"
				hH = file.Hash.String()
			}
		}
	}
	idx, err := repo.Storer.Index()
	if err == nil {
		for _, entry := range idx.Entries {
			if entry.Name == path {
				mI = fmt.Sprintf("%06o", entry.Mode)
				hI = entry.Hash.String()
				break
			}
		}
	}
	if _, err := os.Stat(filepath.Join(c.Dir, filepath.FromSlash(path))); err == nil {
		mW = "100644"
	}
	code := []byte{byte(item.Staging), byte(item.Worktree)}
	for i, b := range code {
		if b == ' ' {
			code[i] = '.'
		}
	}
	return fmt.Sprintf("1 %s N... %s %s %s %s %s %s", string(code), mH, mI, mW, hH, hI, path)
}

func (c *Context) renderLongStatus(repo *git.Repository, status git.Status, paths []string, branch bool) error {
	var out strings.Builder
	if branch {
		out.WriteString(c.branchHeader(repo, false, false))
	}
	seen := map[string]bool{}
	for _, want := range []string{"Changes to be committed:", "Changes not staged for commit:", "Untracked files:"} {
		var rows []string
		for _, path := range paths {
			item := status[path]
			var label, detail string
			switch {
			case item.Staging != ' ' && item.Staging != '?':
				label, detail = "Changes to be committed:", stagedAction(byte(item.Staging))
			case item.Worktree == '?':
				label, detail = "Untracked files:", "  (use \"git add <file>...\" to update what will be committed)"
			case item.Worktree != ' ':
				label, detail = "Changes not staged for commit:", "  (use \"git add <file>...\" to update what will be committed)"
			default:
				continue
			}
			if label != want {
				continue
			}
			rows = append(rows, fmt.Sprintf("\t%s:   %s\n", detail, quotePorcelainPath(path)))
		}
		if len(rows) == 0 {
			continue
		}
		if !seen[want] {
			out.WriteString(want + "\n")
			out.WriteString("  (use \"git add <file>...\" to update what will be committed)\n\n")
			seen[want] = true
		}
		out.WriteString(strings.Join(rows, ""))
		out.WriteByte('\n')
	}
	if out.Len() == 0 {
		out.WriteString("nothing to commit, working tree clean\n")
	}
	fmt.Print(out.String())
	return nil
}

func stagedAction(code byte) string {
	switch code {
	case 'A':
		return "new file"
	case 'D':
		return "deleted"
	case 'R':
		return "renamed"
	default:
		return "modified"
	}
}
