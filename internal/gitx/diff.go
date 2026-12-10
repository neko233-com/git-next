package gitx

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	git "github.com/go-git/go-git/v6"
	"github.com/go-git/go-git/v6/plumbing"
	"github.com/go-git/go-git/v6/plumbing/format/index"
	"github.com/go-git/go-git/v6/plumbing/object"
	"github.com/neko233-com/git-next/internal/cli"
)

// snapshot describes one side of a diff: either a blob in the object store or a
// file in the working tree. Contents stay lazy so unchanged paths cost one stat
// or one streaming hash instead of a blob read.
type snapshot struct {
	exists  bool
	mode    string
	hash    string
	content []byte
	size    int64
	fsPath  string
}

const binaryProbe = 8000

func readFull(reader interface{ Read([]byte) (int, error) }, data []byte) (int, error) {
	total := 0
	for total < len(data) {
		n, err := reader.Read(data[total:])
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

func (c *Context) headTree(repo *git.Repository) (*object.Tree, error) {
	hash, err := resolve(repo, "HEAD")
	if err != nil {
		return nil, err
	}
	commit, err := repo.CommitObject(plumbing.NewHash(hash))
	if err != nil {
		return nil, err
	}
	return commit.Tree()
}

func fileModeString(mode os.FileMode) string {
	if mode&0o111 != 0 {
		return "100755"
	}
	return "100644"
}

// hashWorktreeFile streams the file through the blob header and content so a
// multi-megabyte game asset never has to sit in memory just to be hashed. When
// core.autocrlf asks for LF storage the CRLF form is folded away on the fly, so
// a CRLF checkout still hashes to the LF blob the index recorded.
func (c *Context) hashWorktreeFile(repo *git.Repository, path string, size int64) (plumbing.Hash, error) {
	if c.crlfNormalize(repo) && !worktreeBinary(path) {
		return c.hashNormalizedFile(repo, path)
	}
	file, err := os.Open(path)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	defer file.Close()
	hasher := plumbing.NewHasher(c.objectFormat(repo), plumbing.BlobObject, size)
	if _, err := io.Copy(hasher, file); err != nil {
		return plumbing.ZeroHash, err
	}
	return hasher.Sum(), nil
}

// crlfWriter folds CRLF to LF while streaming, mirroring Git's checkout
// conversion so hashes and diff bodies agree with the stored blobs.
type crlfWriter struct {
	target   io.Writer
	lastIsCR bool
	written  int64
}

func (w *crlfWriter) Write(data []byte) (int, error) {
	out := make([]byte, 0, len(data))
	for _, b := range data {
		if w.lastIsCR {
			w.lastIsCR = false
			if b == '\n' {
				out = append(out, '\n')
				continue
			}
			out = append(out, '\r')
		}
		if b == '\r' {
			w.lastIsCR = true
			continue
		}
		out = append(out, b)
	}
	if len(out) > 0 {
		if _, err := w.target.Write(out); err != nil {
			return 0, err
		}
		w.written += int64(len(out))
	}
	return len(data), nil
}

// flush emits a trailing lone CR that was held back waiting for its LF.
func (w *crlfWriter) flush() error {
	if !w.lastIsCR {
		return nil
	}
	w.lastIsCR = false
	if _, err := w.target.Write([]byte("\r")); err != nil {
		return err
	}
	w.written++
	return nil
}

// hashNormalizedFile hashes CRLF-folded content with the folded byte count in
// the blob header, so the result equals Git's filtered hash. Two streaming
// passes keep memory flat: one counts, one hashes.
func (c *Context) hashNormalizedFile(repo *git.Repository, path string) (plumbing.Hash, error) {
	counted, err := countNormalizedFile(path)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	file, err := os.Open(path)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	defer file.Close()
	hasher := plumbing.NewHasher(c.objectFormat(repo), plumbing.BlobObject, counted)
	writer := &crlfWriter{target: hasher}
	if _, err := io.Copy(writer, file); err != nil {
		return plumbing.ZeroHash, err
	}
	if err := writer.flush(); err != nil {
		return plumbing.ZeroHash, err
	}
	return hasher.Sum(), nil
}

func countNormalizedFile(path string) (int64, error) {
	file, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer file.Close()
	counter := &crlfWriter{target: io.Discard}
	if _, err := io.Copy(counter, file); err != nil {
		return 0, err
	}
	if err := counter.flush(); err != nil {
		return 0, err
	}
	return counter.written, nil
}

func normalizeCRLF(data []byte) []byte {
	if !bytes.Contains(data, []byte("\r\n")) {
		return data
	}
	out := make([]byte, 0, len(data))
	for i := 0; i < len(data); i++ {
		if data[i] == '\r' && i+1 < len(data) && data[i+1] == '\n' {
			continue
		}
		out = append(out, data[i])
	}
	return out
}

// crlfNormalize reports whether the repository stores LF for text files, which
// makes working-tree CRLF bytes hash and diff like the LF blobs in the index.
func (c *Context) crlfNormalize(repo *git.Repository) bool {
	if c.crlfSet {
		return c.crlf
	}
	c.crlfSet = true
	cfg, err := repo.Config()
	if err != nil || cfg == nil || cfg.Raw == nil {
		return false
	}
	for _, section := range cfg.Raw.Sections {
		if section.IsName("core") {
			switch strings.ToLower(strings.TrimSpace(section.Options.Get("autocrlf"))) {
			case "true", "input":
				c.crlf = true
			}
		}
	}
	return c.crlf
}

func (c *Context) worktreeSnapshot(repo *git.Repository, path string) snapshot {
	full := filepath.Join(c.Dir, filepath.FromSlash(path))
	info, err := os.Lstat(full)
	if err != nil || info.IsDir() {
		return snapshot{mode: "000000"}
	}
	hash, err := c.hashWorktreeFile(repo, full, info.Size())
	if err != nil {
		return snapshot{mode: "000000"}
	}
	return snapshot{
		exists: true, mode: fileModeString(info.Mode()), hash: hash.String(),
		size: info.Size(), fsPath: full,
	}
}

func treePaths(tree *object.Tree) map[string]snapshot {
	out := map[string]snapshot{}
	if tree == nil {
		return out
	}
	for _, entry := range tree.Entries {
		if entry.Name == "" {
			continue
		}
		mode := "100644"
		if entry.Mode == 0o100755 {
			mode = "100755"
		}
		out[entry.Name] = snapshot{exists: true, mode: mode, hash: entry.Hash.String()}
	}
	return out
}

func (c *Context) indexPaths(repo *git.Repository) (map[string]snapshot, error) {
	out := map[string]snapshot{}
	idx, err := repo.Storer.Index()
	if err != nil {
		return out, err
	}
	for _, entry := range idx.Entries {
		if entry.Stage != 0 {
			continue
		}
		mode := "100644"
		if entry.Mode == 0o100755 {
			mode = "100755"
		}
		out[entry.Name] = snapshot{
			exists: true, mode: mode, hash: entry.Hash.String(), size: int64(entry.Size),
		}
	}
	return out, nil
}

// worktreeState pairs every index path with its working-tree state. The index
// carries stat data, so a path whose size, mode and modification time still
// match skips hashing entirely; anything racy falls back to a streaming hash.
func (c *Context) worktreeState(repo *git.Repository, idx *index.Index) map[string]snapshot {
	out := make(map[string]snapshot, len(idx.Entries))
	gitDir, err := c.gitDirectory(repo)
	if err != nil {
		gitDir = filepath.Join(c.Dir, ".git")
	}
	var indexTime time.Time
	if info, statErr := os.Stat(filepath.Join(gitDir, "index")); statErr == nil {
		indexTime = info.ModTime()
	}
	for _, entry := range idx.Entries {
		if entry.Stage != 0 || entry.SkipWorktree {
			continue
		}
		entryMode := "100644"
		if entry.Mode == 0o100755 {
			entryMode = "100755"
		}
		full := filepath.Join(c.Dir, filepath.FromSlash(entry.Name))
		info, statErr := os.Lstat(full)
		if statErr != nil || info.IsDir() {
			out[entry.Name] = snapshot{mode: "000000"}
			continue
		}
		mode := fileModeString(info.Mode())
		trusted := mode == entryMode &&
			info.Size() == int64(entry.Size) &&
			info.ModTime().Equal(entry.ModifiedAt) &&
			!indexTime.IsZero() && indexTime.Sub(entry.ModifiedAt) > 2*time.Second
		if trusted {
			out[entry.Name] = snapshot{
				exists: true, mode: mode, hash: entry.Hash.String(),
				size: info.Size(), fsPath: full,
			}
			continue
		}
		hash, err := c.hashWorktreeFile(repo, full, info.Size())
		if err != nil {
			out[entry.Name] = snapshot{mode: "000000"}
			continue
		}
		out[entry.Name] = snapshot{
			exists: true, mode: mode, hash: hash.String(), size: info.Size(), fsPath: full,
		}
	}
	return out
}

func (c *Context) contentOf(repo *git.Repository, snap snapshot) snapshot {
	if !snap.exists || snap.content != nil {
		return snap
	}
	if snap.fsPath != "" {
		if data, err := os.ReadFile(snap.fsPath); err == nil {
			if c.crlfNormalize(repo) {
				data = normalizeCRLF(data)
			}
			snap.content = data
		}
		return snap
	}
	obj, err := repo.Storer.EncodedObject(plumbing.BlobObject, plumbing.NewHash(snap.hash))
	if err != nil {
		return snap
	}
	reader, err := obj.Reader()
	if err != nil {
		return snap
	}
	defer reader.Close()
	data := make([]byte, obj.Size())
	if _, err := readFull(reader, data); err == nil {
		snap.content = data
	}
	return snap
}

// worktreeBinary probes a file's first bytes so classification does not read
// large assets.
func worktreeBinary(path string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	buf := make([]byte, binaryProbe)
	n, _ := io.ReadFull(file, buf)
	return bytes.IndexByte(buf[:n], 0) >= 0
}

func dataBinary(data []byte) bool {
	if len(data) > binaryProbe {
		data = data[:binaryProbe]
	}
	return bytes.IndexByte(data, 0) >= 0
}

// snapshotBinary classifies a side without loading large payloads: worktree
// paths are probed on disk, blob paths through a bounded object reader.
func (c *Context) snapshotBinary(repo *git.Repository, snap snapshot) bool {
	if !snap.exists {
		return false
	}
	if snap.content != nil {
		return dataBinary(snap.content)
	}
	if snap.fsPath != "" {
		file, err := os.Open(snap.fsPath)
		if err != nil {
			return false
		}
		defer file.Close()
		buf := make([]byte, binaryProbe)
		n, _ := io.ReadFull(file, buf)
		return bytes.IndexByte(buf[:n], 0) >= 0
	}
	obj, err := repo.Storer.EncodedObject(plumbing.BlobObject, plumbing.NewHash(snap.hash))
	if err != nil {
		return false
	}
	reader, err := obj.Reader()
	if err != nil {
		return false
	}
	defer reader.Close()
	buf := make([]byte, binaryProbe)
	n, _ := io.ReadFull(reader, buf)
	return bytes.IndexByte(buf[:n], 0) >= 0
}

func splitLines(data []byte) []string {
	if len(data) == 0 {
		return nil
	}
	lines := strings.SplitAfter(string(data), "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func zeroObjectID(hash string, full bool) string {
	size := len(hash)
	if size == 0 {
		size = 40
	}
	zeros := strings.Repeat("0", size)
	if full {
		return zeros
	}
	return zeros[:7]
}

func renderBinaryDiff(path string, before, after snapshot) string {
	fromPath, toPath := "a/"+path, "b/"+path
	if !before.exists {
		fromPath = "/dev/null"
	}
	if !after.exists {
		toPath = "/dev/null"
	}
	return fmt.Sprintf("Binary files %s and %s differ\n", fromPath, toPath)
}

func renderFileDiff(path string, before, after snapshot, fullIndex, histogram bool, context int) (string, error) {
	if before.hash == after.hash && before.exists == after.exists {
		if before.mode == after.mode || !before.exists || !after.exists {
			return "", nil
		}
		return fmt.Sprintf("diff --git a/%s b/%s\nold mode %s\nnew mode %s\n", path, path, before.mode, after.mode), nil
	}
	mode := after.mode
	if !after.exists {
		mode = before.mode
	}
	oldShort, newShort := shortHash(before.hash), shortHash(after.hash)
	if fullIndex {
		oldShort, newShort = before.hash, after.hash
	}
	if !before.exists {
		oldShort = zeroObjectID(after.hash, fullIndex)
	}
	if !after.exists {
		newShort = zeroObjectID(before.hash, fullIndex)
	}
	var out strings.Builder
	out.WriteString(fmt.Sprintf("diff --git a/%s b/%s\n", path, path))
	if !before.exists {
		out.WriteString("new file mode " + mode + "\n")
	}
	if !after.exists {
		out.WriteString("deleted file mode " + mode + "\n")
	}
	if !before.exists || !after.exists {
		out.WriteString(fmt.Sprintf("index %s..%s\n", oldShort, newShort))
	} else {
		out.WriteString(fmt.Sprintf("index %s..%s %s\n", oldShort, newShort, mode))
	}
	beforeLines, afterLines := splitLines(before.content), splitLines(after.content)
	var ops []diffOp
	if histogram {
		ops = histogramOps(beforeLines, afterLines)
	} else {
		ops = myersOps(beforeLines, afterLines)
	}
	body := renderUnified(ops, beforeLines, afterLines, context)
	if body == "" {
		return "", nil
	}
	fromPath, toPath := "a/"+path, "b/"+path
	if !before.exists {
		fromPath = "/dev/null"
	}
	if !after.exists {
		toPath = "/dev/null"
	}
	out.WriteString("--- " + fromPath + "\n")
	out.WriteString("+++ " + toPath + "\n")
	out.WriteString(body)
	return out.String(), nil
}

// changeStat counts insertions and deletions for --stat/--numstat rendering.
func changeStat(before, after snapshot, histogram bool) (int, int) {
	a, b := splitLines(before.content), splitLines(after.content)
	var ops []diffOp
	if histogram {
		ops = histogramOps(a, b)
	} else {
		ops = myersOps(a, b)
	}
	added, removed := 0, 0
	for _, op := range ops {
		switch op.kind {
		case '+':
			added += op.b1 - op.b0
		case '-':
			removed += op.a1 - op.a0
		}
	}
	return added, removed
}

type statRow struct {
	path           string
	added, removed int
	binary         bool
	beforeBytes    int64
	afterBytes     int64
}

// renderStat mirrors Git's --stat layout closely: ` path | 7 +++----` rows plus
// the trailing ` N file changed, ...` summary. Long graphs are scaled to a
// terminal width of 80 columns like Git does.
func renderStat(rows []statRow, short bool) string {
	if len(rows) == 0 {
		return ""
	}
	nameWidth, countWidth := 0, 1
	for _, row := range rows {
		if len(row.path) > nameWidth {
			nameWidth = len(row.path)
		}
		count := row.added + row.removed
		if digits := len(strconv.Itoa(count)); digits > countWidth {
			countWidth = digits
		}
	}
	var out strings.Builder
	totalAdded, totalRemoved := 0, 0
	if !short {
		for _, row := range rows {
			path := row.path + strings.Repeat(" ", nameWidth-len(row.path))
			if row.binary {
				fmt.Fprintf(&out, " %s | %s\n", path, "Bin "+strconv.FormatInt(row.beforeBytes, 10)+" -> "+strconv.FormatInt(row.afterBytes, 10)+" bytes")
				continue
			}
			count := row.added + row.removed
			graph := strings.Repeat("+", row.added) + strings.Repeat("-", row.removed)
			if len(graph) > 60 {
				graph = scaleGraph(row.added, row.removed, 60)
			}
			totalAdded += row.added
			totalRemoved += row.removed
			fmt.Fprintf(&out, " %s | %*d %s\n", path, countWidth, count, graph)
		}
	} else {
		for _, row := range rows {
			if row.binary {
				continue
			}
			totalAdded += row.added
			totalRemoved += row.removed
		}
	}
	files := len(rows)
	summary := " " + strconv.Itoa(files) + " file" + plural(files, "", "s") + " changed"
	if totalAdded > 0 || totalRemoved == 0 {
		summary += ", " + strconv.Itoa(totalAdded) + " insertion" + plural(totalAdded, "", "s") + "(+)"
	}
	if totalRemoved > 0 || totalAdded == 0 {
		summary += ", " + strconv.Itoa(totalRemoved) + " deletion" + plural(totalRemoved, "", "s") + "(-)"
	}
	if short {
		return strings.TrimPrefix(summary, " ") + "\n"
	}
	return out.String() + summary + "\n"
}

func scaleGraph(added, removed, width int) string {
	total := added + removed
	if total <= width {
		return strings.Repeat("+", added) + strings.Repeat("-", removed)
	}
	plus := added * width / total
	minus := removed * width / total
	if plus == 0 && added > 0 {
		plus = 1
	}
	if minus == 0 && removed > 0 {
		minus = 1
	}
	return strings.Repeat("+", plus) + strings.Repeat("-", minus)
}

func (c *Context) collectDiff(repo *git.Repository, left, right map[string]snapshot, p *cli.Parsed) (string, int, error) {
	histogram, err := diffAlgorithm(p)
	if err != nil {
		return "", 0, err
	}
	paths := map[string]bool{}
	for path := range left {
		paths[path] = true
	}
	for path := range right {
		paths[path] = true
	}
	ordered := make([]string, 0, len(paths))
	for path := range paths {
		ordered = append(ordered, path)
	}
	sort.Strings(ordered)
	contextLines := 3
	if value := p.Get("unified"); value != "" {
		contextLines = parseInt(value, 3)
	}
	var out strings.Builder
	changed := 0
	var statRows []statRow
	for _, path := range ordered {
		if len(p.Positional()) > 0 && !containsPath(p.Positional(), path) {
			continue
		}
		before, after := left[path], right[path]
		if before.hash == after.hash && before.exists == after.exists && before.mode == after.mode {
			continue
		}
		changed++
		if p.Has("quiet") {
			continue
		}
		if p.Has("name-only") {
			out.WriteString(path + "\n")
			continue
		}
		if p.Has("name-status") {
			code := "M"
			if !before.exists {
				code = "A"
			} else if !after.exists {
				code = "D"
			}
			out.WriteString(code + "\t" + path + "\n")
			continue
		}
		if p.Has("stat") || p.Has("shortstat") || p.Has("numstat") {
			binary := c.snapshotBinary(repo, before) || c.snapshotBinary(repo, after)
			row := statRow{path: path, binary: binary, beforeBytes: before.size, afterBytes: after.size}
			if !binary {
				before = c.contentOf(repo, before)
				after = c.contentOf(repo, after)
				row.added, row.removed = changeStat(before, after, histogram)
			}
			statRows = append(statRows, row)
			continue
		}
		if c.snapshotBinary(repo, before) || c.snapshotBinary(repo, after) {
			out.WriteString(renderBinaryDiff(path, before, after))
			continue
		}
		before = c.contentOf(repo, before)
		after = c.contentOf(repo, after)
		text, err := renderFileDiff(path, before, after, p.Has("full-index"), histogram, contextLines)
		if err != nil {
			return "", changed, err
		}
		out.WriteString(text)
	}
	if p.Has("quiet") {
		return "", changed, nil
	}
	if p.Has("stat") {
		out.WriteString(renderStat(statRows, false))
	}
	if p.Has("shortstat") {
		out.WriteString(renderStat(statRows, true))
	}
	if p.Has("numstat") {
		for _, row := range statRows {
			if row.binary {
				out.WriteString("-\t-\t" + row.path + "\n")
				continue
			}
			out.WriteString(strconv.Itoa(row.added) + "\t" + strconv.Itoa(row.removed) + "\t" + row.path + "\n")
		}
	}
	return out.String(), changed, nil
}

// diffAlgorithm reports whether the histogram matcher was requested. Unknown
// or unimplemented algorithms fail loudly instead of being ignored.
func diffAlgorithm(p *cli.Parsed) (bool, error) {
	algorithm := p.Get("diff-algorithm")
	if p.Has("histogram") {
		algorithm = "histogram"
	}
	switch algorithm {
	case "", "myers", "minimal":
		return false, nil
	case "histogram":
		return true, nil
	case "patience":
		return false, fmt.Errorf("diff algorithm %q is not implemented; supported: myers, minimal, histogram", algorithm)
	default:
		return false, fmt.Errorf("unknown diff algorithm %q; supported: myers, minimal, histogram", algorithm)
	}
}

func containsPath(values []string, value string) bool {
	for _, item := range values {
		if item == value {
			return true
		}
	}
	return false
}

func countLines(data []byte) int {
	if len(data) == 0 {
		return 0
	}
	return len(strings.SplitAfter(string(data), "\n"))
}

func (c *Context) cmdDiff(p *cli.Parsed, show bool) error {
	repo, err := c.Open()
	if err != nil {
		return err
	}
	if show {
		return c.cmdShow(repo, p)
	}
	var left, right map[string]snapshot
	switch {
	case p.Has("cached"):
		tree, err := c.headTree(repo)
		if err != nil {
			left = map[string]snapshot{}
		} else {
			left = treePaths(tree)
		}
		right, err = c.indexPaths(repo)
		if err != nil {
			return err
		}
	default:
		idx, err := repo.Storer.Index()
		if err != nil {
			return err
		}
		left, err = c.indexPaths(repo)
		if err != nil {
			return err
		}
		right = c.worktreeState(repo, idx)
	}
	if p.Has("reverse") {
		left, right = right, left
	}
	text, changed, err := c.collectDiff(repo, left, right, p)
	if err != nil {
		return err
	}
	fmt.Print(text)
	if p.Has("exit-code") && changed > 0 {
		return exitWithCode(1)
	}
	return nil
}

func (c *Context) cmdShow(repo *git.Repository, p *cli.Parsed) error {
	args := p.Positional()
	revision := "HEAD"
	if len(args) > 0 {
		revision = args[0]
	}
	hash, err := resolve(repo, revision)
	if err != nil {
		return err
	}
	commit, err := repo.CommitObject(plumbing.NewHash(hash))
	if err != nil {
		return fmt.Errorf("object %q is not a commit", revision)
	}
	fmt.Printf("commit %s\n", commit.Hash)
	fmt.Printf("Author: %s <%s>\n", commit.Author.Name, commit.Author.Email)
	fmt.Printf("Date:   %s\n\n", formatGitDate(commit.Author.When))
	for _, line := range strings.Split(strings.TrimSuffix(commit.Message, "\n"), "\n") {
		if line == "" {
			fmt.Println()
		} else {
			fmt.Printf("    %s\n", line)
		}
	}
	if p.Has("no-patch") {
		return nil
	}
	fmt.Println()
	var before map[string]snapshot
	if commit.NumParents() > 0 {
		parent, err := commit.Parent(0)
		if err != nil {
			return err
		}
		tree, err := parent.Tree()
		if err != nil {
			return err
		}
		before = treePaths(tree)
	} else {
		before = map[string]snapshot{}
	}
	tree, err := commit.Tree()
	if err != nil {
		return err
	}
	text, _, err := c.collectDiff(repo, before, treePaths(tree), p)
	if err != nil {
		return err
	}
	fmt.Print(text)
	return nil
}
