package gitx

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	git "github.com/go-git/go-git/v6"
	"github.com/go-git/go-git/v6/plumbing"
	"github.com/go-git/go-git/v6/plumbing/filemode"
	"github.com/go-git/go-git/v6/plumbing/object"
	"github.com/neko233-com/git-next/internal/cli"
)

// compileGrepRegexp turns the user pattern into the RE2 form of the requested
// matching mode. Git uses POSIX ERE; RE2 is a close superset for these flags.
func compileGrepRegexp(p *cli.Parsed, pattern string) (*regexp.Regexp, error) {
	expr := pattern
	if p.Has("fixed-strings") {
		expr = regexp.QuoteMeta(expr)
	}
	if p.Has("word-regexp") {
		expr = `\b(?:` + expr + `)\b`
	}
	if p.Has("ignore-case") {
		expr = "(?i)" + expr
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return nil, fmt.Errorf("invalid pattern %q: %w", pattern, err)
	}
	return re, nil
}

// grepSource is one searchable file: its display path and contents.
type grepSource struct {
	path string
	data []byte
}

func (c *Context) grepIndexSources(repo *git.Repository, worktree bool, filters []string) ([]grepSource, error) {
	idx, err := repo.Storer.Index()
	if err != nil {
		return nil, err
	}
	var out []grepSource
	for _, entry := range idx.Entries {
		name := entry.Name
		if entry.Mode == filemode.Submodule {
			continue
		}
		if !matchesGrepPath(name, filters) {
			continue
		}
		var data []byte
		if worktree {
			full := filepath.Join(c.Dir, filepath.FromSlash(name))
			data, err = os.ReadFile(full)
			if err != nil {
				continue // deleted in the worktree: nothing to search
			}
		} else {
			blob, blobErr := repo.BlobObject(entry.Hash)
			if blobErr != nil {
				return nil, blobErr
			}
			reader, readErr := blob.Reader()
			if readErr != nil {
				return nil, readErr
			}
			data = make([]byte, blob.Size)
			_, err = readFull(reader, data)
			reader.Close()
			if err != nil {
				return nil, err
			}
		}
		out = append(out, grepSource{path: name, data: data})
	}
	return out, nil
}

func (c *Context) grepTreeSources(repo *git.Repository, revision string, filters []string) ([]grepSource, error) {
	hash, err := resolve(repo, revision)
	if err != nil {
		return nil, err
	}
	obj, err := repo.Object(plumbing.AnyObject, plumbing.NewHash(hash))
	if err != nil {
		return nil, err
	}
	var tree *object.Tree
	switch typed := obj.(type) {
	case *object.Commit:
		tree, err = typed.Tree()
		if err != nil {
			return nil, err
		}
	case *object.Tree:
		tree = typed
	default:
		return nil, fmt.Errorf("%q is not a tree-ish", revision)
	}
	var out []grepSource
	err = tree.Files().ForEach(func(file *object.File) error {
		if !matchesGrepPath(file.Name, filters) {
			return nil
		}
		contents, readErr := file.Contents()
		if readErr != nil {
			return readErr
		}
		out = append(out, grepSource{path: file.Name, data: []byte(contents)})
		return nil
	})
	return out, err
}

// matchesGrepPath applies literal pathspec prefixes, which covers the
// file-or-directory form Git documents for grep.
func matchesGrepPath(name string, filters []string) bool {
	if len(filters) == 0 {
		return true
	}
	for _, filter := range filters {
		filter = strings.TrimPrefix(filepath.ToSlash(filter), "./")
		if filter == "" || filter == "." {
			return true
		}
		if name == filter || strings.HasPrefix(name, strings.TrimSuffix(filter, "/")+"/") {
			return true
		}
	}
	return false
}

func splitGrepLines(data []byte) []string {
	if len(data) == 0 {
		return nil
	}
	lines := strings.Split(string(data), "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func grepLineMatches(exprs []*regexp.Regexp, line string) bool {
	for _, re := range exprs {
		if re.MatchString(line) {
			return true
		}
	}
	return false
}

func (c *Context) cmdGrep(p *cli.Parsed) error {
	repo, err := c.Open()
	if err != nil {
		return err
	}
	args := p.Positional()
	patterns := p.All("regexp")
	if len(patterns) == 0 {
		if len(args) == 0 {
			return fmt.Errorf("grep requires a pattern (or -e <pattern>)")
		}
		patterns = []string{args[0]}
		args = args[1:]
	}
	var exprs []*regexp.Regexp
	for _, pattern := range patterns {
		re, compileErr := compileGrepRegexp(p, pattern)
		if compileErr != nil {
			return compileErr
		}
		exprs = append(exprs, re)
	}
	invert := p.Has("invert-match")
	lineNo := p.Has("line-number")
	filesOnly := p.Has("files-with-matches")
	countOnly := p.Has("count")

	revision := ""
	if len(args) > 0 && historyRevision(repo, args[0]) {
		revision = args[0]
		args = args[1:]
	}
	var sources []grepSource
	switch {
	case revision != "":
		sources, err = c.grepTreeSources(repo, revision, args)
	case p.Has("cached"):
		sources, err = c.grepIndexSources(repo, false, args)
	default:
		sources, err = c.grepIndexSources(repo, true, args)
	}
	if err != nil {
		return err
	}
	sort.Slice(sources, func(i, j int) bool { return sources[i].path < sources[j].path })

	matched := false
	prefix := ""
	if revision != "" {
		prefix = revision + ":"
	}
	for _, source := range sources {
		binary := bytes.IndexByte(source.data, 0) >= 0
		lines := splitGrepLines(source.data)
		var hits []int
		for i, line := range lines {
			if grepLineMatches(exprs, line) != invert {
				hits = append(hits, i)
			}
		}
		if len(hits) == 0 {
			continue
		}
		matched = true
		switch {
		case filesOnly:
			fmt.Println(prefix + source.path)
		case binary:
			fmt.Printf("Binary file %s%s matches\n", prefix, source.path)
		case countOnly:
			fmt.Printf("%s%s:%d\n", prefix, source.path, len(hits))
		default:
			for _, i := range hits {
				if lineNo {
					fmt.Printf("%s%s:%d:%s\n", prefix, source.path, i+1, lines[i])
				} else {
					fmt.Printf("%s%s:%s\n", prefix, source.path, lines[i])
				}
			}
		}
	}
	if !matched {
		return exitWithCode(1)
	}
	return nil
}

// historyRevision reports whether the argument names a commit or tree, which
// is how grep distinguishes "<tree-ish>" from a pathspec.
func historyRevision(repo *git.Repository, revision string) bool {
	hash, err := repo.ResolveRevision(plumbing.Revision(revision))
	if err != nil {
		return false
	}
	obj, err := repo.Object(plumbing.AnyObject, *hash)
	if err != nil {
		return false
	}
	switch obj.(type) {
	case *object.Commit, *object.Tree:
		return true
	}
	return false
}
