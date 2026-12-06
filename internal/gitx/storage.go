package gitx

import (
	"bytes"
	"os"
	"path/filepath"

	"github.com/go-git/go-billy/v6"
	git "github.com/go-git/go-git/v6"
	formatcfg "github.com/go-git/go-git/v6/plumbing/format/config"
	"github.com/go-git/go-git/v6/plumbing/format/index"
	"github.com/go-git/go-git/v6/storage"
	xstorage "github.com/go-git/go-git/v6/x/storage"
)

// tolerantStorage normalizes index files whose trailer checksum is all zeroes.
// Some Windows Git builds write that trailer when the index is not locked; the
// bytes are otherwise a valid v2/v3/v4 index. The on-disk file is left intact,
// so read-only commands never modify repository metadata.
type tolerantStorage struct {
	storage.Storer
	indexPath string
	format    formatcfg.ObjectFormat
}

func (s *tolerantStorage) Index() (*index.Index, error) {
	data, err := os.ReadFile(s.indexPath)
	if os.IsNotExist(err) {
		return &index.Index{Version: 2}, nil
	}
	if err != nil {
		return nil, err
	}
	hasher := objectHash(s.format)
	size := hasher.Size()
	if len(data) >= size && allZero(data[len(data)-size:]) {
		fixed := append([]byte(nil), data...)
		hasher.Reset()
		_, _ = hasher.Write(data[:len(data)-size])
		copy(fixed[len(fixed)-size:], hasher.Sum(nil))
		idx := &index.Index{}
		if err := index.NewDecoder(bytes.NewReader(fixed), objectHash(s.format)).Decode(idx); err == nil {
			return idx, nil
		}
	}
	return s.Storer.Index()
}

func (s *tolerantStorage) SupportsExtension(name, value string) bool {
	if checker, ok := s.Storer.(xstorage.ExtensionChecker); ok {
		return checker.SupportsExtension(name, value)
	}
	return false
}

func allZero(data []byte) bool {
	for _, value := range data {
		if value != 0 {
			return false
		}
	}
	return true
}

func openWithTolerantIndex(repo *git.Repository, gitDir string) (*git.Repository, error) {
	store, ok := repo.Storer.(storage.Storer)
	if !ok {
		return repo, nil
	}
	var worktree billy.Filesystem
	if wt, err := repo.Worktree(); err == nil {
		worktree = wt.Filesystem()
	}
	wrapped := &tolerantStorage{Storer: store, indexPath: filepath.Join(gitDir, "index"), format: repoObjectFormat(repo)}
	return git.Open(wrapped, worktree)
}
