package cli

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
)

// Capability commands (enable, switch, disable, recipe add) edit an existing
// project, so they must say exactly what they touch. A dry run applies the
// change to a scratch copy of the project and prints the diff; a real run
// prints the files it created, modified, or removed.

// maxSnapshotFile caps how much of one file a snapshot keeps in memory; larger
// files are compared by size only.
const maxSnapshotFile = 1 << 20

// maxDiffLines caps the lines printed per file so a dry run stays readable.
const maxDiffLines = 120

var snapshotSkipDirs = map[string]bool{
	".git": true, "node_modules": true, "vendor": true, "dist": true,
}

type fileState struct {
	size    int64
	content []byte // nil when the file is larger than maxSnapshotFile
}

type snapshot map[string]fileState

// takeSnapshot records every regular file under root, keyed by slash path.
func takeSnapshot(root string) (snapshot, error) {
	snap := snapshot{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if path != root && snapshotSkipDirs[entry.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		state := fileState{size: info.Size()}
		if info.Size() <= maxSnapshotFile {
			if state.content, err = os.ReadFile(path); err != nil {
				return err
			}
		}
		snap[filepath.ToSlash(rel)] = state
		return nil
	})
	return snap, err
}

type fileChange struct {
	path   string
	kind   string // "created", "modified", "removed"
	before []byte
	after  []byte
}

func diffSnapshots(before, after snapshot) []fileChange {
	var changes []fileChange
	for path, next := range after {
		prev, ok := before[path]
		switch {
		case !ok:
			changes = append(changes, fileChange{path: path, kind: "created", after: next.content})
		case prev.size != next.size || !bytes.Equal(prev.content, next.content):
			changes = append(changes, fileChange{path: path, kind: "modified", before: prev.content, after: next.content})
		}
	}
	for path, prev := range before {
		if _, ok := after[path]; !ok {
			changes = append(changes, fileChange{path: path, kind: "removed", before: prev.content})
		}
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].path < changes[j].path })
	return changes
}

// copyProject copies the project files (minus snapshotSkipDirs) into dst.
func copyProject(src, dst string) error {
	return filepath.WalkDir(src, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if entry.IsDir() {
			if path != src && snapshotSkipDirs[entry.Name()] {
				return filepath.SkipDir
			}
			return os.MkdirAll(target, 0o755)
		}
		if !entry.Type().IsRegular() || privateKeyFile(entry.Name()) {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		return copyFile(path, target, info.Mode().Perm())
	})
}

// privateKeyFile reports key material no generator reads; it is left out of
// the dry-run scratch copy so it never sits in a second location.
func privateKeyFile(name string) bool {
	for _, suffix := range []string{".pem", ".key", ".p12", ".pfx", ".jks"} {
		if strings.HasSuffix(name, suffix) {
			return true
		}
	}
	return false
}

func copyFile(src, dst string, perm fs.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// projectChange is a mutation of the project at root. tidy reports whether the
// change may run `go mod tidy` (skipped in a dry run: it needs the network).
type projectChange struct {
	title string
	next  string // printed after a real run
	tidy  bool
	apply func(root string, tidy bool) error
}

// runProjectChange applies change for real, or previews it when dryRun is set.
func runProjectChange(out io.Writer, dryRun bool, change projectChange) error {
	if dryRun {
		return previewProjectChange(out, change)
	}
	before, err := takeSnapshot(".")
	if err != nil {
		return fmt.Errorf("snapshot project: %w", err)
	}
	if err := change.apply(".", change.tidy); err != nil {
		return err
	}
	after, err := takeSnapshot(".")
	if err != nil {
		return fmt.Errorf("snapshot project: %w", err)
	}
	success(out, "%s", change.title)
	printChangeList(out, diffSnapshots(before, after))
	if change.next != "" {
		fmt.Fprintf(out, "  %s\n", newPalette().dim(change.next))
	}
	return nil
}

func previewProjectChange(out io.Writer, change projectChange) error {
	scratch, err := os.MkdirTemp("", "gokub-dry-run-*")
	if err != nil {
		return err
	}
	// The copy includes .env; remove it even when the user presses Ctrl-C.
	stop := removeOnSignal(scratch)
	defer func() {
		stop()
		os.RemoveAll(scratch)
	}()
	if err := copyProject(".", scratch); err != nil {
		return fmt.Errorf("copy project for dry run: %w", err)
	}
	before, err := takeSnapshot(scratch)
	if err != nil {
		return err
	}
	if err := change.apply(scratch, false); err != nil {
		return err
	}
	after, err := takeSnapshot(scratch)
	if err != nil {
		return err
	}
	p := newPalette()
	section(out, "Dry run: "+change.title)
	changes := diffSnapshots(before, after)
	if len(changes) == 0 {
		fmt.Fprintf(out, "  %s\n", p.dim("no file changes"))
	}
	for _, c := range changes {
		printFileDiff(out, c)
	}
	if change.tidy {
		fmt.Fprintf(out, "\n  %s\n", p.dim("would also run go mod tidy (go.mod/go.sum changes not shown)"))
	}
	fmt.Fprintf(out, "\n  %s\n", p.amber("nothing was written; rerun without --dry-run to apply"))
	return nil
}

// removeOnSignal deletes dir and exits if SIGINT or SIGTERM arrives before
// the returned stop function is called.
func removeOnSignal(dir string) (stop func()) {
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	done := make(chan struct{})
	go func() {
		select {
		case <-signals:
			os.RemoveAll(dir)
			os.Exit(130)
		case <-done:
		}
	}()
	return func() {
		signal.Stop(signals)
		close(done)
	}
}

func printChangeList(out io.Writer, changes []fileChange) {
	p := newPalette()
	if len(changes) == 0 {
		fmt.Fprintf(out, "  %s\n", p.dim("no files changed"))
		return
	}
	for _, c := range changes {
		fmt.Fprintf(out, "  %s %s\n", p.dim(fmt.Sprintf("%-8s", c.kind)), c.path)
	}
}

func printFileDiff(out io.Writer, c fileChange) {
	p := newPalette()
	fmt.Fprintf(out, "\n  %s %s\n", p.amber(c.kind), p.silver(c.path))
	if (c.kind != "removed" && c.after == nil) || (c.kind != "created" && c.before == nil) {
		fmt.Fprintf(out, "    %s\n", p.dim("(large file, diff omitted)"))
		return
	}
	lines := lineDiff(splitLines(c.before), splitLines(c.after))
	for i, line := range lines {
		if secretFile(c.path) {
			line = redactEnvLine(line)
		}
		lines[i] = stripControl(line)
	}
	printed := 0
	for _, line := range lines {
		if printed == maxDiffLines {
			fmt.Fprintf(out, "    %s\n", p.dim(fmt.Sprintf("… %d more line(s)", len(lines)-printed)))
			return
		}
		switch line[0] {
		case '+':
			fmt.Fprintf(out, "    %s\n", p.ok(line))
		case '-':
			fmt.Fprintf(out, "    %s\n", p.fail(line))
		default:
			fmt.Fprintf(out, "    %s\n", p.dim(line))
		}
		printed++
	}
}

// secretFile reports files whose values must never be printed: .env and its
// variants (.env.local, prod.env), but not the committed .env.example.
func secretFile(path string) bool {
	base := filepath.Base(path)
	if strings.HasSuffix(base, ".example") || strings.HasSuffix(base, ".sample") || strings.HasSuffix(base, ".template") {
		return false
	}
	return base == ".env" || strings.HasPrefix(base, ".env.") || strings.HasSuffix(base, ".env")
}

// redactEnvLine keeps a diff line's marker and KEY but hides its value, so a
// dry run (often read by an AI agent or pasted into a chat) never shows
// secrets from the context lines around a change.
func redactEnvLine(line string) string {
	if line == "@@" || len(line) < 2 {
		return line
	}
	marker, body := line[:1], line[1:]
	trimmed := strings.TrimSpace(body)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return line
	}
	if key, _, found := strings.Cut(body, "="); found {
		return marker + key + "=<redacted>"
	}
	return marker + "<redacted>"
}

// stripControl drops terminal control characters (keeping tabs) so file
// content cannot inject escape sequences into the user's terminal.
func stripControl(line string) string {
	return strings.Map(func(r rune) rune {
		if r == '\t' || (r >= 0x20 && r != 0x7f && !(r >= 0x80 && r < 0xa0)) {
			return r
		}
		return -1
	}, line)
}

func splitLines(content []byte) []string {
	if len(content) == 0 {
		return nil
	}
	return strings.Split(strings.TrimSuffix(string(content), "\n"), "\n")
}

// diffContext is how many unchanged lines surround each change.
const diffContext = 2

// lineDiff returns a compact line diff ("+", "-", " " prefixed, "@@" between
// distant hunks) using a longest-common-subsequence table. Very large inputs
// fall back to a whole-file replacement to keep memory bounded.
func lineDiff(a, b []string) []string {
	if len(a)*len(b) > 4_000_000 {
		var out []string
		for _, line := range a {
			out = append(out, "-"+line)
		}
		for _, line := range b {
			out = append(out, "+"+line)
		}
		return out
	}
	lcs := make([][]int, len(a)+1)
	for i := range lcs {
		lcs[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else if lcs[i+1][j] >= lcs[i][j+1] {
				lcs[i][j] = lcs[i+1][j]
			} else {
				lcs[i][j] = lcs[i][j+1]
			}
		}
	}
	var ops []string
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		switch {
		case i < len(a) && j < len(b) && a[i] == b[j]:
			ops = append(ops, " "+a[i])
			i++
			j++
		case j < len(b) && (i == len(a) || lcs[i][j+1] >= lcs[i+1][j]):
			ops = append(ops, "+"+b[j])
			j++
		default:
			ops = append(ops, "-"+a[i])
			i++
		}
	}
	// Keep only changes and their context.
	keep := make([]bool, len(ops))
	for k, op := range ops {
		if op[0] != ' ' {
			for c := k - diffContext; c <= k+diffContext; c++ {
				if c >= 0 && c < len(ops) {
					keep[c] = true
				}
			}
		}
	}
	var out []string
	gap := false
	for k, op := range ops {
		if !keep[k] {
			gap = true
			continue
		}
		if gap && len(out) > 0 {
			out = append(out, "@@")
		}
		gap = false
		out = append(out, op)
	}
	return out
}

// takeFlag removes a boolean flag from args wherever it appears, so flags may
// follow positional arguments (gokub enable cache redis --dry-run).
func takeFlag(args []string, name string) ([]string, bool) {
	rest := make([]string, 0, len(args))
	found := false
	for _, arg := range args {
		if arg == "--"+name || arg == "-"+name {
			found = true
			continue
		}
		rest = append(rest, arg)
	}
	return rest, found
}
