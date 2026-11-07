package aiagent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, root, name, body string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", name, err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

func commands(checks []Check) []string {
	list := make([]string, len(checks))
	for i, check := range checks {
		list[i] = check.Command()
	}
	return list
}

func TestDetectChecksFollowsTheModule(t *testing.T) {
	root := t.TempDir()
	if got := DetectChecks(root); len(got) != 0 {
		t.Fatalf("a directory with no project must detect no checks, got %v", commands(got))
	}
	writeFile(t, root, "go.mod", "module example.com/shop\n\ngo 1.22\n")
	got := strings.Join(commands(DetectChecks(root)), " | ")
	for _, want := range []string{"gofmt -l .", "go build ./...", "go vet ./...", "go test ./..."} {
		if !strings.Contains(got, want) {
			t.Fatalf("checks %q missing %q", got, want)
		}
	}
}

func TestDetectChecksAddsDoctorForAManagedProject(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "go.mod", "module example.com/shop\n\ngo 1.22\n")
	writeFile(t, root, ".gokub.yaml", "name: shop\n")
	found := false
	for _, check := range DetectChecks(root) {
		if check.Name == "doctor" && check.Reason == ".gokub.yaml" {
			found = true
		}
	}
	if !found {
		t.Fatal("a project with a manifest must be checked with gokub doctor")
	}
}

func TestDetectChecksSkipsToolsThatAreNotInstalled(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "go.mod", "module example.com/shop\n\ngo 1.22\n")
	writeFile(t, root, ".golangci.yml", "linters:\n  enable: [govet]\n")
	got := strings.Join(commands(DetectChecks(root)), " | ")
	if available("golangci-lint") {
		if !strings.Contains(got, "golangci-lint run") {
			t.Fatalf("a configured and installed linter must be checked: %s", got)
		}
		return
	}
	if strings.Contains(got, "golangci-lint") {
		t.Fatalf("an uninstalled tool must not become a check: %s", got)
	}
}

func TestDetectChecksUsesMakeLintWhenThatIsHowTheProjectLints(t *testing.T) {
	if !available("make") {
		t.Skip("make not installed")
	}
	root := t.TempDir()
	writeFile(t, root, "go.mod", "module example.com/shop\n\ngo 1.22\n")
	writeFile(t, root, "Makefile", "lint:\n\techo linting\n")
	got := strings.Join(commands(DetectChecks(root)), " | ")
	if !strings.Contains(got, "make lint") {
		t.Fatalf("a Makefile lint target must be used: %s", got)
	}
}

func TestCustomChecksFileReplacesDetection(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "go.mod", "module example.com/shop\n\ngo 1.22\n")
	writeFile(t, root, CustomChecksFile, "# the project decides\nmake verify\n\ngo test -race ./...\n")
	got := commands(DetectChecks(root))
	want := []string{"make verify", "go test -race ./..."}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("custom checks must replace detection, got %v", got)
	}
}

func TestEmptyCustomChecksFileDisablesVerification(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "go.mod", "module example.com/shop\n\ngo 1.22\n")
	writeFile(t, root, CustomChecksFile, "# nothing to run here\n")
	if got := DetectChecks(root); len(got) != 0 {
		t.Fatalf("an empty checks file must disable verification, got %v", commands(got))
	}
}

func TestAllowedToolsCoversEveryCheckBinaryExactlyOnce(t *testing.T) {
	checks := []Check{
		{Name: "lint", Args: []string{"golangci-lint", "run"}},
		{Name: "test", Args: []string{"go", "test", "./..."}},
		{Name: "doctor", Args: []string{"/usr/local/bin/gokub", "doctor"}},
	}
	allowed := AllowedTools(checks)
	joined := strings.Join(allowed, " ")
	if !strings.Contains(joined, "Bash(golangci-lint:*)") {
		t.Fatalf("a detected linter must be runnable by the agent: %s", joined)
	}
	if strings.Count(joined, "Bash(go:*)") != 1 || strings.Count(joined, "Bash(gokub:*)") != 1 {
		t.Fatalf("binaries already allowed must not be repeated: %s", joined)
	}
}

func TestVerificationRuleNamesTheProjectsOwnChecks(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "go.mod", "module example.com/shop\n\ngo 1.22\n")
	rules := BuildRules(root)
	if !strings.Contains(rules, "go test ./...") {
		t.Fatalf("the agent must be told which checks judge it:\n%s", rules)
	}

	writeFile(t, root, CustomChecksFile, "make verify\n")
	rules = BuildRules(root)
	if !strings.Contains(rules, "make verify") || strings.Contains(rules, "go test ./...") {
		t.Fatalf("a project that defines its own checks must be told those:\n%s", rules)
	}
}

func TestVerificationRuleIsHonestWhenThereIsNoSuite(t *testing.T) {
	rules := BuildRules(t.TempDir())
	if !strings.Contains(rules, "no automated verification suite") {
		t.Fatalf("GOKUB must not promise checks it will not run:\n%s", rules)
	}
}
