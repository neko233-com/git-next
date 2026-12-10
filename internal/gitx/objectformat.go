package gitx

import (
	"crypto/sha1"
	"crypto/sha256"
	"fmt"
	"hash"
	"sync"

	git "github.com/go-git/go-git/v6"
	"github.com/go-git/go-git/v6/plumbing"
	formatcfg "github.com/go-git/go-git/v6/plumbing/format/config"
)

// Object format is immutable for a repository's lifetime, but each lookup used
// to re-read .git/config. Diffing a large tree called it once per file, so the
// answer is memoised per storer instance for the life of the process.
var formatCache sync.Map

func repoObjectFormat(repo *git.Repository) formatcfg.ObjectFormat {
	if repo == nil {
		return formatcfg.SHA1
	}
	key := fmt.Sprintf("%p", repo.Storer)
	if cached, ok := formatCache.Load(key); ok {
		return cached.(formatcfg.ObjectFormat)
	}
	format := formatcfg.SHA1
	if cfg, err := repo.Config(); err == nil && cfg != nil && cfg.Extensions.ObjectFormat == formatcfg.SHA256 {
		format = formatcfg.SHA256
	}
	formatCache.Store(key, format)
	return format
}

// objectFormat returns the repository's object format, caching it on the
// context so hot loops do not even pay for a map lookup.
func (c *Context) objectFormat(repo *git.Repository) formatcfg.ObjectFormat {
	if c.formatSet {
		return c.format
	}
	c.format = repoObjectFormat(repo)
	c.formatSet = true
	return c.format
}

func repoHexSize(repo *git.Repository) int {
	return repoObjectFormat(repo).HexSize()
}

func blobHash(repo *git.Repository, data []byte) plumbing.Hash {
	h, err := plumbing.FromObjectFormat(repoObjectFormat(repo)).Compute(plumbing.BlobObject, data)
	if err != nil {
		return plumbing.ZeroHash
	}
	return h
}

func defaultBlobHash(data []byte) plumbing.Hash {
	h, err := plumbing.FromObjectFormat(formatcfg.SHA1).Compute(plumbing.BlobObject, data)
	if err != nil {
		return plumbing.ZeroHash
	}
	return h
}

func objectHash(format formatcfg.ObjectFormat) hash.Hash {
	if format == formatcfg.SHA256 {
		return sha256.New()
	}
	return sha1.New()
}
