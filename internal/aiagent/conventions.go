package aiagent

import (
	"os"
	"path/filepath"
)

// ConventionsFile records how THIS repository is actually laid out — where
// handlers live, how routes register, which database layer is real. `gokub ai
// adopt` writes it; every later `gokub ai` run feeds it to the agent so the
// generated code lands in the project's own structure instead of GOKUB's.
const ConventionsFile = ".gokub/conventions.md"

// ConventionsPath returns the absolute conventions path for a project root.
func ConventionsPath(root string) string {
	return filepath.Join(root, filepath.FromSlash(ConventionsFile))
}

// ReadConventions returns the recorded conventions, or "" when adopt has not
// run yet.
func ReadConventions(root string) string {
	data, err := os.ReadFile(ConventionsPath(root))
	if err != nil {
		return ""
	}
	return string(data)
}

// HasConventions reports whether the project has been mapped by adopt.
func HasConventions(root string) bool {
	info, err := os.Stat(ConventionsPath(root))
	return err == nil && !info.IsDir()
}
