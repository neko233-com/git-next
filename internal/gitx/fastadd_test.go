package gitx

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-git/go-git/v6/plumbing"
	"github.com/neko233-com/git-next/internal/cli"
)

// newAddFixture initialises a repository in a temp dir and returns its context.
func newAddFixture(t *testing.T) (*Context, string) {
	t.Helper()
	dir := t.TempDir()
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(previous) })
	ctx := &Context{Inv: &cli.Invocation{Command: "init"}, Dir: dir}
	if err := ctx.cmdInit(parse(t, "init", []string{"-b", "main", "."})); err != nil {
		t.Fatal(err)
	}
	return ctx, dir
}

func writeFile(t *testing.T, dir, name string, data []byte) {
	t.Helper()
	full := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(full), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func blobContent(t *testing.T, ctx *Context, hash plumbing.Hash) []byte {
	t.Helper()
	repo, err := ctx.Open()
	if err != nil {
		t.Fatal(err)
	}
	obj, err := repo.Storer.EncodedObject(plumbing.BlobObject, hash)
	if err != nil {
		t.Fatalf("blob %s unreadable: %v", hash, err)
	}
	reader, err := obj.Reader()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	data, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func indexEntries(t *testing.T, ctx *Context) map[string]string {
	t.Helper()
	repo, err := ctx.Open()
	if err != nil {
		t.Fatal(err)
	}
	idx, err := repo.Storer.Index()
	if err != nil {
		t.Fatal(err)
	}
	byName := make(map[string]string, len(idx.Entries))
	for _, e := range idx.Entries {
		byName[e.Name] = e.Hash.String()
	}
	return byName
}

// TestFastAddStagesTree checks the staged tree, the stored blob bytes and the
// ignore handling all at once: the fast path writes loose objects itself, so a
// wrong header or a skipped CRLF fold would surface as a corrupt blob here.
func TestFastAddStagesTree(t *testing.T) {
	ctx, dir := newAddFixture(t)
	writeFile(t, dir, ".gitignore", []byte("*.log\nbuild/\n"))
	writeFile(t, dir, "src/a.txt", []byte("one\r\ntwo\r\n"))
	writeFile(t, dir, "src/bin.dat", []byte{0x00, 0x01, 0x02, 0xff})
	writeFile(t, dir, "deep/nested/c.txt", []byte("hello\n"))
	writeFile(t, dir, "skip.log", []byte("ignored\n"))
	writeFile(t, dir, "build/out.bin", []byte("ignored\n"))

	if err := ctx.cmdAdd(parse(t, "add", []string{"-A"})); err != nil {
		t.Fatal(err)
	}
	entries := indexEntries(t, ctx)
	for _, name := range []string{"src/a.txt", "src/bin.dat", "deep/nested/c.txt", ".gitignore"} {
		if _, ok := entries[name]; !ok {
			t.Fatalf("missing index entry %s (have %v)", name, entries)
		}
	}
	for _, name := range []string{"skip.log", "build/out.bin"} {
		if _, ok := entries[name]; ok {
			t.Fatalf("ignored file %s was staged", name)
		}
	}

	if got := blobContent(t, ctx, plumbing.NewHash(entries["src/a.txt"])); string(got) != "one\ntwo\n" {
		t.Fatalf("CRLF text blob = %q, want LF", got)
	}
	if got := blobContent(t, ctx, plumbing.NewHash(entries["src/bin.dat"])); !bytes.Equal(got, []byte{0x00, 0x01, 0x02, 0xff}) {
		t.Fatalf("binary blob = %x, want raw bytes", got)
	}

	// Deleting a tracked file and re-adding must drop it from the index, which
	// is how git add -A records removals.
	if err := os.Remove(filepath.Join(dir, "src", "a.txt")); err != nil {
		t.Fatal(err)
	}
	if err := ctx.cmdAdd(parse(t, "add", []string{"-A"})); err != nil {
		t.Fatal(err)
	}
	if _, ok := indexEntries(t, ctx)["src/a.txt"]; ok {
		t.Fatal("deleted file still staged after add -A")
	}
}

// TestFastAddPathspecLimitsScope covers `git add <dir>`, which must stage only
// that subtree and leave unrelated untracked files alone.
func TestFastAddPathspecLimitsScope(t *testing.T) {
	ctx, dir := newAddFixture(t)
	writeFile(t, dir, "src/a.txt", []byte("a\n"))
	writeFile(t, dir, "other/b.txt", []byte("b\n"))

	if err := ctx.cmdAdd(parse(t, "add", []string{"src"})); err != nil {
		t.Fatal(err)
	}
	entries := indexEntries(t, ctx)
	if _, ok := entries["src/a.txt"]; !ok {
		t.Fatal("pathspec add missed src/a.txt")
	}
	if _, ok := entries["other/b.txt"]; ok {
		t.Fatal("pathspec add staged a sibling directory")
	}
}

// TestFastAddUpdateRefreshesTrackedOnly pins `git add -u`: tracked files are
// restaged, deletions are staged, and an untracked file must stay untracked.
func TestFastAddUpdateRefreshesTrackedOnly(t *testing.T) {
	ctx, dir := newAddFixture(t)
	writeFile(t, dir, "a.txt", []byte("one\n"))
	writeFile(t, dir, "b.txt", []byte("two\n"))
	if err := ctx.cmdAdd(parse(t, "add", []string{"-A"})); err != nil {
		t.Fatal(err)
	}
	if err := ctx.cmdCommit(parse(t, "commit", []string{"-m", "seed"})); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "a.txt", []byte("changed\n"))
	writeFile(t, dir, "sub/new.txt", []byte("x\n"))
	if err := os.Remove(filepath.Join(dir, "b.txt")); err != nil {
		t.Fatal(err)
	}
	if err := ctx.cmdAdd(parse(t, "add", []string{"-u"})); err != nil {
		t.Fatal(err)
	}
	entries := indexEntries(t, ctx)
	if _, ok := entries["sub/new.txt"]; ok {
		t.Fatal("add -u staged an untracked file")
	}
	if _, ok := entries["b.txt"]; ok {
		t.Fatal("add -u did not stage the deletion")
	}
	if got := blobContent(t, ctx, plumbing.NewHash(entries["a.txt"])); string(got) != "changed\n" {
		t.Fatalf("add -u left stale content %q", got)
	}
}

// TestFastAddRejectsEmptyInvocation keeps the Git-compatible error for a bare
// `git add`, which would otherwise silently scan the whole tree.
func TestFastAddRejectsEmptyInvocation(t *testing.T) {
	ctx, _ := newAddFixture(t)
	if err := ctx.cmdAdd(parse(t, "add", nil)); err == nil {
		t.Fatal("expected git add with no arguments to fail")
	}
}
