package gitx

import (
	"crypto/sha1"
	"crypto/sha256"
	"hash"

	git "github.com/go-git/go-git/v6"
	"github.com/go-git/go-git/v6/plumbing"
	formatcfg "github.com/go-git/go-git/v6/plumbing/format/config"
)

func repoObjectFormat(repo *git.Repository) formatcfg.ObjectFormat {
	if repo == nil {
		return formatcfg.SHA1
	}
	cfg, err := repo.Config()
	if err != nil || cfg == nil {
		return formatcfg.SHA1
	}
	if cfg.Extensions.ObjectFormat == formatcfg.SHA256 {
		return formatcfg.SHA256
	}
	return formatcfg.SHA1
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
