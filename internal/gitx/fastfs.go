package gitx

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/go-git/go-billy/v6"
	git "github.com/go-git/go-git/v6"
	"github.com/go-git/go-git/v6/plumbing/cache"
	"github.com/go-git/go-git/v6/storage/filesystem"
	"github.com/go-git/go-git/v6/storage/filesystem/dotgit"
)

// fastFS is a minimal billy.Filesystem over plain os calls. go-billy's only
// OS-backed implementation (BoundOS) opens a directory handle for every single
// syscall, which costs milliseconds per call on Windows: staging 1,200 files
// spent 31 of 33 seconds inside those opens. git-next therefore opens every
// repository through this shim instead, keeping go-git's algorithms but using
// ordinary os.* calls underneath.
type fastFS struct {
	root string
	lock sync.Mutex
	dirs sync.Map
}

func newFastFS(root string) *fastFS {
	abs, err := filepath.Abs(root)
	if err != nil {
		abs = filepath.Clean(root)
	}
	return &fastFS{root: abs}
}

func (f *fastFS) resolve(name string) (string, error) {
	clean := filepath.Clean(filepath.FromSlash(name))
	if filepath.IsAbs(clean) || filepath.VolumeName(clean) != "" {
		if clean == f.root {
			return f.root, nil
		}
		if strings.HasPrefix(clean, f.root+string(filepath.Separator)) {
			return clean, nil
		}
		return "", os.ErrPermission
	}
	clean = filepath.Clean(filepath.FromSlash("/" + strings.TrimPrefix(filepath.ToSlash(name), "/")))
	full := filepath.Join(f.root, strings.TrimPrefix(clean, string(filepath.Separator)))
	if full != f.root && !strings.HasPrefix(full, f.root+string(filepath.Separator)) {
		return "", os.ErrPermission
	}
	return full, nil
}

func (f *fastFS) Create(filename string) (billy.File, error) {
	return f.OpenFile(filename, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o666)
}

func (f *fastFS) Open(filename string) (billy.File, error) {
	return f.OpenFile(filename, os.O_RDONLY, 0)
}

func (f *fastFS) OpenFile(filename string, flag int, perm os.FileMode) (billy.File, error) {
	full, err := f.resolve(filename)
	if err != nil {
		return nil, err
	}
	// go-billy's BoundOS creates the parent directory whenever a file is opened
	// for creation, and go-git relies on it when it writes a ref such as
	// refs/remotes/origin/main for the first time.
	if flag&os.O_CREATE != 0 {
		dir := filepath.Dir(full)
		if _, done := f.dirs.Load(dir); !done {
			if err := os.MkdirAll(dir, 0o777); err != nil {
				return nil, err
			}
			f.dirs.Store(dir, struct{}{})
		}
	}
	return os.OpenFile(full, flag, perm)
}

func (f *fastFS) Stat(filename string) (os.FileInfo, error) {
	full, err := f.resolve(filename)
	if err != nil {
		return nil, err
	}
	return os.Stat(full)
}

func (f *fastFS) Lstat(filename string) (os.FileInfo, error) {
	full, err := f.resolve(filename)
	if err != nil {
		return nil, err
	}
	return os.Lstat(full)
}

func (f *fastFS) Rename(oldpath, newpath string) error {
	from, err := f.resolve(oldpath)
	if err != nil {
		return err
	}
	to, err := f.resolve(newpath)
	if err != nil {
		return err
	}
	// go-billy's BoundOS creates the destination directory as part of Rename,
	// and go-git depends on that when it moves loose objects and refs into
	// fan-out directories; plain os.Rename fails with ENOENT there.
	if err := os.MkdirAll(filepath.Dir(to), 0o777); err != nil {
		return err
	}
	return os.Rename(from, to)
}

func (f *fastFS) Remove(filename string) error {
	full, err := f.resolve(filename)
	if err != nil {
		return err
	}
	return os.Remove(full)
}

func (f *fastFS) Join(elem ...string) string {
	joined := filepath.Clean(filepath.Join(elem...))
	if joined == f.root {
		return ""
	}
	if strings.HasPrefix(joined, f.root+string(filepath.Separator)) {
		return filepath.ToSlash(strings.TrimPrefix(joined, f.root+string(filepath.Separator)))
	}
	return filepath.ToSlash(joined)
}

func (f *fastFS) TempFile(dir, prefix string) (billy.File, error) {
	full, err := f.resolve(dir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(full, 0o777); err != nil {
		return nil, err
	}
	return os.CreateTemp(full, prefix)
}

func (f *fastFS) ReadDir(path string) ([]os.DirEntry, error) {
	full, err := f.resolve(path)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(full)
	if err != nil {
		return nil, err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	return entries, nil
}

func (f *fastFS) MkdirAll(filename string, perm os.FileMode) error {
	full, err := f.resolve(filename)
	if err != nil {
		return err
	}
	return os.MkdirAll(full, perm)
}

func (f *fastFS) Symlink(target, link string) error {
	full, err := f.resolve(link)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o777); err != nil {
		return err
	}
	return os.Symlink(target, full)
}

func (f *fastFS) Readlink(link string) (string, error) {
	full, err := f.resolve(link)
	if err != nil {
		return "", err
	}
	return os.Readlink(full)
}

func (f *fastFS) Chroot(path string) (billy.Filesystem, error) {
	root, err := f.resolve(path)
	if err != nil {
		return nil, err
	}
	return newFastFS(root), nil
}

func (f *fastFS) Root() string { return f.root }

// Lock and Unlock keep the billy.Mutex contract; the CLI is single-process, so
// an in-process mutex is enough to serialise reference/index writers.
func (f *fastFS) Lock() error   { f.lock.Lock(); return nil }
func (f *fastFS) Unlock() error { f.lock.Unlock(); return nil }

// openRepository builds a go-git repository whose object store and worktree sit
// on fastFS, mirroring PlainOpenWithOptions' discovery without BoundOS. An
// explicit gitDir (--git-dir) and workTree (--work-tree) skip discovery.
func openRepository(root, gitDir, workTree string, bare bool) (*git.Repository, string, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, "", err
	}
	gitRoot := ""
	if gitDir != "" {
		gitRoot, err = filepath.Abs(gitDir)
		if err != nil {
			return nil, "", err
		}
		if workTree != "" {
			abs, err = filepath.Abs(workTree)
			if err != nil {
				return nil, "", err
			}
		}
	} else {
		for {
			info, statErr := os.Stat(abs)
			if statErr == nil && !info.IsDir() {
				abs = filepath.Dir(abs)
			}
			candidate := filepath.Join(abs, ".git")
			if _, statErr := os.Lstat(candidate); statErr == nil {
				gitRoot = candidate
				break
			}
			parent := filepath.Dir(abs)
			if parent == abs {
				return nil, "", errors.New("not a git repository")
			}
			abs = parent
		}
		if info, statErr := os.Stat(gitRoot); statErr == nil && !info.IsDir() {
			data, readErr := os.ReadFile(gitRoot)
			if readErr != nil {
				return nil, "", readErr
			}
			line := strings.TrimSpace(string(data))
			target := strings.TrimSpace(strings.TrimPrefix(line, "gitdir:"))
			if target == "" || target == line {
				return nil, "", errors.New("malformed .git file")
			}
			if !filepath.IsAbs(target) {
				target = filepath.Join(abs, target)
			}
			gitRoot = filepath.Clean(target)
		}
	}

	dot := newFastFS(gitRoot)
	common := dot
	if data, readErr := os.ReadFile(filepath.Join(gitRoot, "commondir")); readErr == nil {
		target := strings.TrimSpace(string(data))
		if target != "" {
			if !filepath.IsAbs(target) {
				target = filepath.Join(gitRoot, target)
			}
			common = newFastFS(target)
		}
	}
	repositoryFS := dotgit.NewRepositoryFilesystem(dot, common)
	storage := filesystem.NewStorageWithOptions(repositoryFS, cache.NewObjectLRUDefault(), filesystem.Options{})

	worktreeRoot := abs
	if bare {
		worktreeRoot = gitRoot
	}
	repo, err := git.Open(storage, newFastFS(worktreeRoot))
	if err != nil {
		_ = storage.Close()
		return nil, "", err
	}
	return repo, gitRoot, nil
}
