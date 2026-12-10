package gitx

import (
	"compress/zlib"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	git "github.com/go-git/go-git/v6"
	"github.com/go-git/go-git/v6/plumbing"
	"github.com/go-git/go-git/v6/plumbing/filemode"
	formatcfg "github.com/go-git/go-git/v6/plumbing/format/config"
	"github.com/go-git/go-git/v6/plumbing/format/gitignore"
	"github.com/go-git/go-git/v6/plumbing/format/index"
)

// fastAdd stages the working tree without going through go-git's
// Worktree.AddWithOptions. That path builds a full Status map first and then
// copies every blob through a temp file plus rename, which on Windows costs
// roughly ten milliseconds per file: staging 5,000 game assets took minutes.
// Here the tree is walked once, blobs are hashed and written in parallel, and
// loose objects are created directly at their final path. The index keeps the
// same shape go-git produces, so status/diff/commit see exactly what the slow
// path would have written.

type addPlan struct {
	c          *Context
	repo       *git.Repository
	root       string
	objectsDir string
	format     formatcfg.ObjectFormat
	normalize  bool
	updateOnly bool
	force      bool
	dirs       sync.Map
	entries    map[string]*index.Entry
	indexMod   time.Time
	kept       []addResult
	indexed    map[string]bool
}

type addJob struct {
	rel  string
	info os.FileInfo
}

type addResult struct {
	rel      string
	hash     plumbing.Hash
	mode     filemode.FileMode
	size     uint32
	modified time.Time
}

// fastAdd stages everything under the requested paths. An empty paths slice
// with all set stages the whole tree (git add -A / -u).
func (c *Context) fastAdd(repo *git.Repository, all, update, force bool, paths []string) error {
	wt, err := c.Worktree(repo)
	if err != nil {
		return err
	}
	idx, err := repo.Storer.Index()
	if err != nil {
		return err
	}
	gitDir, err := c.gitDirectory(repo)
	if err != nil {
		return err
	}
	objectsDir := filepath.Join(gitDir, "objects")
	if data, readErr := os.ReadFile(filepath.Join(gitDir, "commondir")); readErr == nil {
		target := strings.TrimSpace(string(data))
		if target != "" {
			if !filepath.IsAbs(target) {
				target = filepath.Join(gitDir, target)
			}
			objectsDir = filepath.Join(filepath.Clean(target), "objects")
		}
	}

	plan := &addPlan{
		c:          c,
		repo:       repo,
		root:       wt.Filesystem().Root(),
		objectsDir: objectsDir,
		format:     c.objectFormat(repo),
		normalize:  c.crlfNormalize(repo),
		updateOnly: update,
		force:      force,
		indexed:    map[string]bool{},
	}
	plan.entries = make(map[string]*index.Entry, len(idx.Entries))
	for _, e := range idx.Entries {
		if _, ok := plan.entries[e.Name]; !ok {
			plan.entries[e.Name] = e
		}
	}
	plan.indexMod = idx.ModTime

	var jobs []addJob
	switch {
	case len(paths) == 0 && (all || update):
		jobs = plan.walkDir("", nil)
	case len(paths) == 0:
		return errors.New("nothing specified, nothing added")
	default:
		for _, spec := range paths {
			rel := filepath.ToSlash(filepath.Clean(spec))
			rel = strings.TrimPrefix(rel, "./")
			full := plan.root
			if rel != "" && rel != "." && rel != "/" {
				full = filepath.Join(plan.root, filepath.FromSlash(rel))
			} else {
				rel = ""
			}
			info, statErr := os.Lstat(full)
			if statErr != nil {
				return fmt.Errorf("pathspec '%s' did not match any files", spec)
			}
			if info.IsDir() {
				jobs = append(jobs, plan.walkDir(rel, nil)...)
				continue
			}
			if update {
				if _, tracked := plan.entries[rel]; !tracked {
					continue
				}
			}
			if res, unchanged := plan.unchanged(rel, info); unchanged {
				plan.kept = append(plan.kept, res)
				continue
			}
			jobs = append(jobs, addJob{rel: rel, info: info})
		}
	}

	for i := 0; i < 256; i++ {
		_ = os.MkdirAll(filepath.Join(objectsDir, fmt.Sprintf("%02x", i)), 0o777)
	}

	staged, err := plan.run(jobs)
	if err != nil {
		return err
	}
	results := append(plan.kept, staged...)

	entryByName := make(map[string]*index.Entry, len(idx.Entries))
	for _, e := range idx.Entries {
		if _, ok := entryByName[e.Name]; !ok {
			entryByName[e.Name] = e
		}
	}
	seen := make(map[string]bool, len(results))
	now := time.Now()
	for _, res := range results {
		seen[res.rel] = true
		e := entryByName[res.rel]
		if e == nil {
			e = &index.Entry{Name: res.rel, CreatedAt: now}
			idx.Entries = append(idx.Entries, e)
			entryByName[res.rel] = e
		}
		e.Hash = res.hash
		e.Mode = res.mode
		e.Size = res.size
		e.ModifiedAt = res.modified
	}

	kept := idx.Entries[:0]
	for _, e := range idx.Entries {
		if seen[e.Name] || !stageDeletes(all, update, paths, e.Name) {
			kept = append(kept, e)
			continue
		}
		if _, statErr := os.Lstat(filepath.Join(plan.root, filepath.FromSlash(e.Name))); statErr == nil {
			kept = append(kept, e)
		}
	}
	idx.Entries = kept
	sortIndexEntries(idx.Entries)
	return repo.Storer.SetIndex(idx)
}

// stageDeletes reports whether a missing index entry falls inside the pathspec
// of this add invocation, mirroring Git staging deletions for -A/-u and for
// explicitly named directories.
func stageDeletes(all, update bool, paths []string, name string) bool {
	if len(paths) == 0 {
		return all || update
	}
	for _, spec := range paths {
		rel := filepath.ToSlash(filepath.Clean(spec))
		rel = strings.TrimPrefix(rel, "./")
		if rel == "." || rel == "" {
			return true
		}
		if name == rel || strings.HasPrefix(name, rel+"/") {
			return true
		}
	}
	return false
}

// sortIndexEntries keeps the on-disk index ordered the way Git expects, with a
// directory's entries ordered as if the name ended with a slash.
func sortIndexEntries(entries []*index.Entry) {
	for i := 1; i < len(entries); i++ {
		for j := i; j > 0 && indexNameLess(entries[j].Name, entries[j-1].Name); j-- {
			entries[j], entries[j-1] = entries[j-1], entries[j]
		}
	}
}

func indexNameLess(a, b string) bool {
	for i := 0; i < len(a) && i < len(b); i++ {
		ca, cb := a[i], b[i]
		if ca == cb {
			continue
		}
		if ca == '/' {
			return true
		}
		if cb == '/' {
			return false
		}
		return ca < cb
	}
	return len(a) < len(b)
}

// unchanged reports whether the index already records exactly this file, in
// which case staging can skip the read and the hash entirely. Git leans on the
// same stat comparison; without it `git add -A` on a clean 5,000-file tree
// would re-read every asset. The two-second guard mirrors Git's "racily clean"
// rule: an entry whose mtime is as new as the index itself is re-hashed.
func (p *addPlan) unchanged(rel string, info os.FileInfo) (addResult, bool) {
	e := p.entries[rel]
	if e == nil || p.force {
		return addResult{}, false
	}
	if e.Size != uint32(info.Size()) || !e.ModifiedAt.Equal(info.ModTime()) {
		return addResult{}, false
	}
	mode, err := filemode.NewFromOSFileMode(info.Mode())
	if err != nil || mode != e.Mode {
		return addResult{}, false
	}
	if !p.indexMod.IsZero() && !e.ModifiedAt.Add(2*time.Second).Before(p.indexMod) {
		return addResult{}, false
	}
	return addResult{rel: rel, hash: e.Hash, mode: e.Mode, size: e.Size, modified: e.ModifiedAt}, true
}
func (p *addPlan) walkDir(relDir string, inherited []gitignore.Pattern) []addJob {
	full := p.root
	if relDir != "" {
		full = filepath.Join(p.root, filepath.FromSlash(relDir))
	}
	patterns := inherited
	if extra, err := gitignore.ReadPatterns(newFastFS(full), nil); err == nil && len(extra) > 0 {
		patterns = append(append([]gitignore.Pattern{}, inherited...), extra...)
	}
	entries, err := os.ReadDir(full)
	if err != nil {
		return nil
	}
	var matcher gitignore.Matcher
	if len(patterns) > 0 {
		matcher = gitignore.NewMatcher(patterns)
	}
	var jobs []addJob
	for _, entry := range entries {
		name := entry.Name()
		if relDir == "" && name == ".git" {
			continue
		}
		rel := name
		if relDir != "" {
			rel = relDir + "/" + name
		}
		if entry.IsDir() {
			if matcher != nil && matcher.Match(strings.Split(rel, "/"), true) {
				continue
			}
			if _, statErr := os.Lstat(filepath.Join(full, name, ".git")); statErr == nil {
				jobs = append(jobs, addJob{rel: rel, info: nil})
				continue
			}
			jobs = append(jobs, p.walkDir(rel, patterns)...)
			continue
		}
		if matcher != nil && matcher.Match(strings.Split(rel, "/"), false) {
			continue
		}
		info, statErr := os.Lstat(filepath.Join(full, name))
		if statErr != nil {
			continue
		}
		// git add -u refreshes tracked paths only; a file the index has never
		// seen stays untracked until a plain add or -A names it.
		if p.updateOnly {
			if _, tracked := p.entries[rel]; !tracked {
				continue
			}
		}
		if res, unchanged := p.unchanged(rel, info); unchanged {
			p.kept = append(p.kept, res)
			continue
		}
		jobs = append(jobs, addJob{rel: rel, info: info})
	}
	return jobs
}

func (p *addPlan) run(jobs []addJob) ([]addResult, error) {
	if len(jobs) == 0 {
		return nil, nil
	}
	workers := runtime.NumCPU() * 2
	if workers > 16 {
		workers = 16
	}
	if workers < 1 {
		workers = 1
	}
	ch := make(chan addJob)
	results := make([]addResult, 0, len(jobs))
	var mu sync.Mutex
	var firstErr error
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range ch {
				res, err := p.stageFile(job)
				if err != nil {
					mu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					mu.Unlock()
					continue
				}
				mu.Lock()
				results = append(results, res)
				mu.Unlock()
			}
		}()
	}
	for _, job := range jobs {
		ch <- job
	}
	close(ch)
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	return results, nil
}

func (p *addPlan) stageFile(job addJob) (addResult, error) {
	full := filepath.Join(p.root, filepath.FromSlash(job.rel))
	res := addResult{rel: job.rel}

	// A nil FileInfo marks a directory holding its own .git: a submodule, which
	// Git records as a gitlink to the commit the submodule HEAD names.
	if job.info == nil {
		hash, err := submoduleHead(full)
		if err != nil {
			return res, nil
		}
		res.hash = hash
		res.mode = filemode.Submodule
		return res, nil
	}

	info := job.info
	res.modified = info.ModTime()
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(full)
		if err != nil {
			return res, err
		}
		hash, err := p.writeMemoryBlob([]byte(target))
		if err != nil {
			return res, err
		}
		res.hash = hash
		res.mode = filemode.Symlink
		res.size = uint32(len(target))
		return res, nil
	}

	mode, err := filemode.NewFromOSFileMode(info.Mode())
	if err != nil {
		return res, err
	}
	if !mode.IsFile() && mode != filemode.Executable && mode != filemode.Regular {
		mode = filemode.Regular
	}
	// Small files, which in a game project are almost all of them, are read
	// once and staged from memory: hashing and writing used to open the same
	// file twice, and on Windows every open is the expensive part.
	if info.Size() <= smallFileLimit {
		data, readErr := os.ReadFile(full)
		if readErr != nil {
			return res, readErr
		}
		if p.normalize && !dataBinary(data) {
			data = normalizeCRLF(data)
		}
		hash, writeErr := p.writeMemoryBlob(data)
		if writeErr != nil {
			return res, writeErr
		}
		res.hash = hash
		res.mode = mode
		res.size = uint32(info.Size())
		return res, nil
	}
	normalize := p.normalize && !worktreeBinary(full)
	size := info.Size()
	if normalize {
		if size, err = countNormalizedFile(full); err != nil {
			return res, err
		}
	}
	hash, err := p.hashFile(full, size, normalize)
	if err != nil {
		return res, err
	}
	if err := p.writeFileBlob(full, size, normalize, hash); err != nil {
		return res, err
	}
	res.hash = hash
	res.mode = mode
	res.size = uint32(info.Size())
	return res, nil
}

// smallFileLimit is the size below which a file is staged from a single read.
const smallFileLimit = 1 << 20

// submoduleHead resolves the commit a submodule checkout points at, following
// the "gitdir:" indirection worktree checkouts use.
func submoduleHead(dir string) (plumbing.Hash, error) {
	dot := filepath.Join(dir, ".git")
	gitDir := dot
	if info, err := os.Lstat(dot); err == nil && !info.IsDir() {
		data, readErr := os.ReadFile(dot)
		if readErr != nil {
			return plumbing.ZeroHash, readErr
		}
		target := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(data)), "gitdir:"))
		if target == "" {
			return plumbing.ZeroHash, errors.New("malformed submodule .git")
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(dir, target)
		}
		gitDir = filepath.Clean(target)
	}
	head, err := os.ReadFile(filepath.Join(gitDir, "HEAD"))
	if err != nil {
		return plumbing.ZeroHash, err
	}
	line := strings.TrimSpace(string(head))
	if strings.HasPrefix(line, "ref: ") {
		ref := strings.TrimSpace(strings.TrimPrefix(line, "ref: "))
		if data, readErr := os.ReadFile(filepath.Join(gitDir, filepath.FromSlash(ref))); readErr == nil {
			return plumbing.NewHash(strings.TrimSpace(string(data))), nil
		}
		if packed, readErr := os.ReadFile(filepath.Join(gitDir, "packed-refs")); readErr == nil {
			for _, row := range strings.Split(string(packed), "\n") {
				fields := strings.Fields(row)
				if len(fields) == 2 && fields[1] == ref {
					return plumbing.NewHash(fields[0]), nil
				}
			}
		}
		return plumbing.ZeroHash, errors.New("submodule ref not found")
	}
	return plumbing.NewHash(line), nil
}

func (p *addPlan) hashFile(full string, size int64, normalize bool) (plumbing.Hash, error) {
	file, err := os.Open(full)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	defer file.Close()
	hasher := plumbing.NewHasher(p.format, plumbing.BlobObject, size)
	if normalize {
		writer := &crlfWriter{target: hasher}
		if _, err := io.Copy(writer, file); err != nil {
			return plumbing.ZeroHash, err
		}
		if err := writer.flush(); err != nil {
			return plumbing.ZeroHash, err
		}
	} else if _, err := io.Copy(hasher, file); err != nil {
		return plumbing.ZeroHash, err
	}
	return hasher.Sum(), nil
}

// objectPath is the loose-object location for a hash, fanning out on the first
// byte like Git does.
func (p *addPlan) objectPath(hash plumbing.Hash) string {
	hex := hash.String()
	return filepath.Join(p.objectsDir, hex[:2], hex[2:])
}

func (p *addPlan) writeMemoryBlob(body []byte) (plumbing.Hash, error) {
	hasher := plumbing.NewHasher(p.format, plumbing.BlobObject, int64(len(body)))
	if _, err := hasher.Write(body); err != nil {
		return plumbing.ZeroHash, err
	}
	hash := hasher.Sum()
	err := p.createObject(p.objectPath(hash), int64(len(body)), func(w io.Writer) error {
		_, writeErr := w.Write(body)
		return writeErr
	})
	if err != nil {
		return plumbing.ZeroHash, err
	}
	return hash, nil
}

// writeFileBlob streams a working-tree file into its loose object. An existing
// object is skipped: content addressing means the bytes are already identical,
// and avoiding the copy removes the read/write pair that dominated add.
func (p *addPlan) writeFileBlob(full string, size int64, normalize bool, hash plumbing.Hash) error {
	target := p.objectPath(hash)
	return p.createObject(target, size, func(w io.Writer) error {
		file, err := os.Open(full)
		if err != nil {
			return err
		}
		defer file.Close()
		if normalize {
			writer := &crlfWriter{target: w}
			if _, err := io.Copy(writer, file); err != nil {
				return err
			}
			return writer.flush()
		}
		_, err = io.Copy(w, file)
		return err
	})
}

// createObject writes "blob <size>\0" plus the body, zlib compressed, straight
// to the object's final path. A partial file can only appear if the process is
// killed mid-write, and such an object is reported by fsck exactly like Git's
// own leftover temp files.
func (p *addPlan) createObject(target string, size int64, body func(io.Writer) error) error {
	if err := p.ensureDir(filepath.Dir(target)); err != nil {
		return err
	}
	file, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o444)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return nil
		}
		return err
	}
	ok := false
	defer func() {
		_ = file.Close()
		if !ok {
			_ = os.Remove(target)
		}
	}()
	// BestSpeed keeps staging CPU-bound work small; Git repacks the objects
	// later anyway, so shaving bytes here buys nothing worth the time.
	zw, zerr := zlib.NewWriterLevel(file, zlib.BestSpeed)
	if zerr != nil {
		return zerr
	}
	header := []byte(fmt.Sprintf("%s %d", plumbing.BlobObject, size))
	header = append(header, 0)
	if _, err := zw.Write(header); err != nil {
		return err
	}
	if err := body(zw); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	ok = true
	return file.Close()
}

// ensureDir creates a fan-out directory once per process. Loose objects all
// share 256 directories, and re-creating them per object was pure syscall tax.
func (p *addPlan) ensureDir(dir string) error {
	if _, done := p.dirs.Load(dir); done {
		return nil
	}
	if err := os.MkdirAll(dir, 0o777); err != nil {
		return err
	}
	p.dirs.Store(dir, struct{}{})
	return nil
}
