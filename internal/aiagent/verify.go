package aiagent

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// CustomChecksFile lets a project replace GOKUB's detected verification suite
// with its own: one command per line, `#` for comments.
const CustomChecksFile = ".gokub/checks"

// Check is one verification command GOKUB runs itself after an AI change.
// GOKUB runs these rather than trusting the agent's own report: a headless
// agent's shell can be rewritten or denied by the host's hooks and permissions,
// so "tests passed" is only credible when the CLI ran them.
type Check struct {
	Name string
	Args []string
	// FailOnOutput marks a command that reports problems by printing rather
	// than by exit status (gofmt -l).
	FailOnOutput bool
	// Reason records why this check applies to this project, so `gokub ai
	// checks` can explain the suite instead of asserting it.
	Reason string
}

// Command renders the check as it would be typed.
func (c Check) Command() string { return strings.Join(c.Args, " ") }

// DetectChecks builds the verification suite from what the project actually
// contains: its module, its linter config, its Makefile, its code generators.
// A tool that is configured but not installed is left out rather than reported
// as a failure — GOKUB verifies the project, it does not police the toolbox.
func DetectChecks(root string) []Check {
	if custom, ok := customChecks(root); ok {
		return custom
	}
	checks := []Check{}
	if fileExists(filepath.Join(root, "go.mod")) {
		checks = append(checks,
			Check{Name: "gofmt", Args: []string{"gofmt", "-l", "."}, FailOnOutput: true, Reason: "go.mod"},
			Check{Name: "build", Args: []string{"go", "build", "./..."}, Reason: "go.mod"},
			Check{Name: "vet", Args: []string{"go", "vet", "./..."}, Reason: "go.mod"},
			Check{Name: "test", Args: []string{"go", "test", "./..."}, Reason: "go.mod"},
		)
	}
	if config := firstExisting(root, ".golangci.yml", ".golangci.yaml", ".golangci.toml", ".golangci.json"); config != "" {
		if available("golangci-lint") {
			checks = append(checks, Check{Name: "lint", Args: []string{"golangci-lint", "run"}, Reason: config})
		}
	} else if target := makeTarget(root, "lint"); target != "" && available("make") {
		checks = append(checks, Check{Name: "lint", Args: []string{"make", "lint"}, Reason: target})
	}
	if available("staticcheck") && makefileMentions(root, "staticcheck") {
		checks = append(checks, Check{Name: "staticcheck", Args: []string{"staticcheck", "./..."}, Reason: "Makefile: staticcheck"})
	}
	if config := firstExisting(root, "sqlc.yaml", "sqlc.yml", "sqlc.json"); config != "" && available("sqlc") {
		checks = append(checks, Check{Name: "sqlc", Args: []string{"sqlc", "diff"}, Reason: config})
	}
	if config := firstExisting(root, "buf.yaml", "buf.yml"); config != "" && available("buf") {
		checks = append(checks, Check{Name: "buf", Args: []string{"buf", "lint"}, Reason: config})
	}
	if fileExists(filepath.Join(root, ".gokub.yaml")) {
		if exe, err := os.Executable(); err == nil {
			checks = append(checks, Check{Name: "doctor", Args: []string{exe, "doctor"}, Reason: ".gokub.yaml"})
		}
	}
	return checks
}

// customChecks reads CustomChecksFile. It reports ok=false when the file is
// absent, and an empty suite when the file exists but lists nothing — an
// explicit way to turn verification off for a project.
func customChecks(root string) ([]Check, bool) {
	file, err := os.Open(filepath.Join(root, filepath.FromSlash(CustomChecksFile)))
	if err != nil {
		return nil, false
	}
	defer file.Close()
	checks := []Check{}
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		checks = append(checks, Check{Name: fields[0], Args: fields, Reason: CustomChecksFile})
	}
	return checks, true
}

// CheckBinaries returns the distinct executables the suite runs, for building
// the agent's Bash allow-list from the same source of truth as verification.
func CheckBinaries(checks []Check) []string {
	seen := map[string]bool{}
	binaries := []string{}
	for _, check := range checks {
		binary := filepath.Base(check.Args[0])
		if binary == "" || seen[binary] {
			continue
		}
		seen[binary] = true
		binaries = append(binaries, binary)
	}
	return binaries
}

// CheckResult is the outcome of one check.
type CheckResult struct {
	Check
	OK     bool
	Output string
	Err    error
}

// Verify runs every check in root and returns each outcome. A check whose
// binary is missing is reported as a failure with its error, never silently
// skipped.
func Verify(ctx context.Context, root string, checks []Check) []CheckResult {
	results := make([]CheckResult, 0, len(checks))
	for _, check := range checks {
		cmd := exec.CommandContext(ctx, check.Args[0], check.Args[1:]...)
		cmd.Dir = root
		raw, err := cmd.CombinedOutput()
		output := strings.TrimSpace(string(raw))
		result := CheckResult{Check: check, Output: output, Err: err}
		result.OK = err == nil && !(check.FailOnOutput && output != "")
		results = append(results, result)
	}
	return results
}

// Failures returns only the checks that did not pass.
func Failures(results []CheckResult) []CheckResult {
	failed := []CheckResult{}
	for _, result := range results {
		if !result.OK {
			failed = append(failed, result)
		}
	}
	return failed
}

// RepairPrompt turns failing checks into the follow-up task for the agent. It
// carries the real command output, so the agent repairs what actually broke
// instead of guessing.
func RepairPrompt(failed []CheckResult) string {
	var b strings.Builder
	b.WriteString("The verification checks GOKUB ran after your change did not pass. Fix the cause of each\n")
	b.WriteString("failure — do not silence a check, skip a test, or delete failing code to make it green.\n")
	for _, result := range failed {
		fmt.Fprintf(&b, "\n$ %s\n", result.Command())
		if result.Output != "" {
			b.WriteString(truncate(result.Output, 4000))
			b.WriteString("\n")
		} else if result.Err != nil {
			fmt.Fprintf(&b, "%v\n", result.Err)
		}
	}
	b.WriteString("\nWhen the cause is genuinely outside this change, say so plainly instead of editing around it.")
	return b.String()
}

func available(binary string) bool {
	_, err := exec.LookPath(binary)
	return err == nil
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func firstExisting(root string, names ...string) string {
	for _, name := range names {
		if fileExists(filepath.Join(root, name)) {
			return name
		}
	}
	return ""
}

// makeTarget reports "Makefile: <target>" when the Makefile declares it.
func makeTarget(root, target string) string {
	data, err := os.ReadFile(filepath.Join(root, "Makefile"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, target+":") {
			return "Makefile: " + target
		}
	}
	return ""
}

func makefileMentions(root, needle string) bool {
	data, err := os.ReadFile(filepath.Join(root, "Makefile"))
	return err == nil && strings.Contains(string(data), needle)
}
