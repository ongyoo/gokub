package aiagent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	gokub "github.com/ongyoo/gokub"
)

// SnapshotFile records the shape of the repository at the moment its
// conventions were written, so GOKUB can tell that a recorded map has gone
// stale instead of handing the agent a description of a project that no longer
// exists.
const SnapshotFile = ".gokub/conventions.lock"

// Snapshot is what adopt saw.
type Snapshot struct {
	Fingerprint  string   `json:"fingerprint"`
	GokubVersion string   `json:"gokubVersion"`
	UpdatedAt    string   `json:"updatedAt"`
	Packages     []string `json:"packages"`
	GoFiles      int      `json:"goFiles"`
}

// State is how well the recorded conventions still match the repository.
type State string

const (
	// StateMissing means the project has never been surveyed.
	StateMissing State = "missing"
	// StateFresh means the recorded conventions still describe this tree.
	StateFresh State = "fresh"
	// StateStale means the tree moved on since the survey.
	StateStale State = "stale"
	// StateUnknown means conventions exist but were written without a snapshot.
	StateUnknown State = "unknown"
)

// skipDir lists directories that say nothing about a project's conventions.
var skipDir = map[string]bool{
	"vendor": true, "node_modules": true, "testdata": true, "dist": true,
	"bin": true, "build": true, "tmp": true, ".git": true,
}

// Scan walks the repository and returns its Go package directories (relative,
// slash-separated) and the number of Go files. It is the raw material for both
// the fingerprint and the drift report.
func Scan(root string) ([]string, int) {
	packages := []string{}
	goFiles := 0
	seen := map[string]bool{}
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			name := entry.Name()
			if path != root && (strings.HasPrefix(name, ".") || skipDir[name]) {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		goFiles++
		rel, relErr := filepath.Rel(root, filepath.Dir(path))
		if relErr != nil {
			return nil
		}
		dir := filepath.ToSlash(rel)
		if !seen[dir] {
			seen[dir] = true
			packages = append(packages, dir)
		}
		return nil
	})
	sort.Strings(packages)
	return packages, goFiles
}

// Fingerprint hashes what a change would invalidate the conventions: the module
// declaration and the set of Go packages. Editing a function body does not move
// it; adding, removing, or relocating a package does.
func Fingerprint(root string) (string, []string, int) {
	packages, goFiles := Scan(root)
	hash := sha256.New()
	if module, err := os.ReadFile(filepath.Join(root, "go.mod")); err == nil {
		hash.Write(module)
	}
	for _, pkg := range packages {
		hash.Write([]byte(pkg))
		hash.Write([]byte{0})
	}
	return hex.EncodeToString(hash.Sum(nil))[:16], packages, goFiles
}

// WriteSnapshot records the current shape next to the conventions.
func WriteSnapshot(root string) error {
	fingerprint, packages, goFiles := Fingerprint(root)
	snapshot := Snapshot{
		Fingerprint:  fingerprint,
		GokubVersion: gokub.Version,
		UpdatedAt:    time.Now().UTC().Format(time.RFC3339),
		Packages:     packages,
		GoFiles:      goFiles,
	}
	content, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(root, filepath.FromSlash(SnapshotFile))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, append(content, '\n'), 0o644)
}

// ReadSnapshot returns the recorded shape, if any.
func ReadSnapshot(root string) (Snapshot, bool) {
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(SnapshotFile)))
	if err != nil {
		return Snapshot{}, false
	}
	var snapshot Snapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return Snapshot{}, false
	}
	return snapshot, true
}

// Freshness reports whether the recorded conventions still describe the
// repository, with a human reason naming what moved.
func Freshness(root string) (State, string) {
	if !HasConventions(root) {
		return StateMissing, "this project has not been surveyed yet"
	}
	snapshot, ok := ReadSnapshot(root)
	if !ok {
		return StateUnknown, "no " + SnapshotFile + " to compare against"
	}
	fingerprint, packages, goFiles := Fingerprint(root)
	if fingerprint == snapshot.Fingerprint {
		return StateFresh, "recorded " + shortDate(snapshot.UpdatedAt)
	}
	return StateStale, driftReason(snapshot, packages, goFiles)
}

// driftReason names the packages that appeared or disappeared, falling back to
// the file count when the package set is unchanged but go.mod moved.
func driftReason(snapshot Snapshot, packages []string, goFiles int) string {
	added, removed := diff(snapshot.Packages, packages)
	parts := []string{}
	if len(added) > 0 {
		parts = append(parts, "new packages: "+strings.Join(limit(added, 4), ", "))
	}
	if len(removed) > 0 {
		parts = append(parts, "gone: "+strings.Join(limit(removed, 4), ", "))
	}
	if len(parts) == 0 {
		if goFiles != snapshot.GoFiles {
			return fmt.Sprintf("%d Go files now, %d when surveyed", goFiles, snapshot.GoFiles)
		}
		return "go.mod changed since the survey"
	}
	return strings.Join(parts, "; ") + " (surveyed " + shortDate(snapshot.UpdatedAt) + ")"
}

func diff(before, after []string) (added, removed []string) {
	had := map[string]bool{}
	for _, item := range before {
		had[item] = true
	}
	has := map[string]bool{}
	for _, item := range after {
		has[item] = true
		if !had[item] {
			added = append(added, item)
		}
	}
	for _, item := range before {
		if !has[item] {
			removed = append(removed, item)
		}
	}
	return added, removed
}

func limit(values []string, max int) []string {
	if len(values) <= max {
		return values
	}
	return append(values[:max:max], fmt.Sprintf("+%d more", len(values)-max))
}

func shortDate(value string) string {
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return "earlier"
	}
	return parsed.Local().Format("2006-01-02")
}
