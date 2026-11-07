package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ongyoo/gokub/internal/aiagent"
	"github.com/ongyoo/gokub/internal/manifest"
)

func TestAIRulesPrintsProjectRules(t *testing.T) {
	root := t.TempDir()
	m := manifest.New("shop", "example.com/shop")
	m.Template = "existing"
	if err := manifest.Write(filepath.Join(root, manifest.FileName), m); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	var out bytes.Buffer
	if err := Run([]string{"ai", "rules", "--path", root}, strings.NewReader(""), &out, &out); err != nil {
		t.Fatalf("ai rules: %v", err)
	}
	for _, want := range []string{"<gokub-rules>", "example.com/shop", "gokub add crud"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("output missing %q:\n%s", want, out.String())
		}
	}
}

func TestAIRejectsMissingProjectDirectory(t *testing.T) {
	var out bytes.Buffer
	err := Run([]string{"ai", "rules", "--path", filepath.Join(t.TempDir(), "absent")}, strings.NewReader(""), &out, &out)
	if err == nil {
		t.Fatal("a missing project directory must fail")
	}
}

func TestAIWithoutRequestAndWithoutInputFails(t *testing.T) {
	var out bytes.Buffer
	err := Run([]string{"ai", "--path", t.TempDir()}, strings.NewReader("\n"), &out, &out)
	if err == nil || !strings.Contains(err.Error(), "usage: gokub ai") {
		t.Fatalf("want a usage error, got %v", err)
	}
}

func TestAIDryRunShowsTheClaudeCommand(t *testing.T) {
	if _, err := aiagent.Locate(); err != nil {
		t.Skip("claude CLI not installed")
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/shop\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}
	var out bytes.Buffer
	if err := Run([]string{"ai", "--path", root, "--dry-run", "--no-skills", "add", "orders"}, strings.NewReader(""), &out, &out); err != nil {
		t.Fatalf("ai --dry-run: %v", err)
	}
	got := out.String()
	for _, want := range []string{"--permission-mode plan", "add orders"} {
		if !strings.Contains(got, want) {
			t.Fatalf("dry run missing %q:\n%s", want, got)
		}
	}
}

func TestAIInstallsClaudeSkillsBeforeRunning(t *testing.T) {
	if _, err := aiagent.Locate(); err != nil {
		t.Skip("claude CLI not installed")
	}
	root := t.TempDir()
	var out bytes.Buffer
	if err := Run([]string{"ai", "--path", root, "--dry-run", "build something"}, strings.NewReader(""), &out, &out); err != nil {
		t.Fatalf("ai --dry-run: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, ".claude", "skills", "gokub-project", "SKILL.md")); err != nil {
		t.Fatalf("gokub skills must be installed for the agent: %v", err)
	}
}

func TestHelpDocumentsAI(t *testing.T) {
	var out bytes.Buffer
	if err := Run([]string{"help", "ai"}, strings.NewReader(""), &out, &out); err != nil {
		t.Fatalf("help ai: %v", err)
	}
	for _, want := range []string{"gokub ai adopt", "--dry-run", "@anthropic-ai/claude-code"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("help missing %q:\n%s", want, out.String())
		}
	}
}

func writeProject(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", name, err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
}

func TestAIChecksListsTheDetectedSuiteWithItsReasons(t *testing.T) {
	root := t.TempDir()
	writeProject(t, root, map[string]string{"go.mod": "module example.com/shop\n\ngo 1.22\n"})
	var out bytes.Buffer
	if err := Run([]string{"ai", "checks", "--path", root}, strings.NewReader(""), &out, &out); err != nil {
		t.Fatalf("ai checks: %v", err)
	}
	for _, want := range []string{"go test ./...", "from go.mod"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("checks listing missing %q:\n%s", want, out.String())
		}
	}
}

func TestAIChecksRunReportsAFailingProject(t *testing.T) {
	root := t.TempDir()
	writeProject(t, root, map[string]string{
		"go.mod":  "module example.com/shop\n\ngo 1.22\n",
		"shop.go": "package shop\n\nfunc Broken() int {\n\treturn \"nope\"\n}\n",
	})
	var out bytes.Buffer
	err := Run([]string{"ai", "checks", "--run", "--path", root}, strings.NewReader(""), &out, &out)
	if err == nil {
		t.Fatalf("a broken project must fail the run:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "cannot use") {
		t.Fatalf("the real compiler output must be shown:\n%s", out.String())
	}
}

func TestAIAdoptCheckReportsStaleConventions(t *testing.T) {
	root := t.TempDir()
	writeProject(t, root, map[string]string{
		"go.mod":                "module example.com/shop\n\ngo 1.22\n",
		"api/http/products.go":  "package http\n",
		aiagent.ConventionsFile: "# GOKUB conventions\n",
	})
	if err := aiagent.WriteSnapshot(root); err != nil {
		t.Fatalf("write snapshot: %v", err)
	}
	var fresh bytes.Buffer
	if err := Run([]string{"ai", "adopt", "--check", "--path", root}, strings.NewReader(""), &fresh, &fresh); err != nil {
		t.Fatalf("a just-recorded survey must read as fresh: %v", err)
	}

	writeProject(t, root, map[string]string{"internal/billing/service.go": "package billing\n"})
	var stale bytes.Buffer
	err := Run([]string{"ai", "adopt", "--check", "--path", root}, strings.NewReader(""), &stale, &stale)
	if err == nil {
		t.Fatalf("a moved tree must fail --check:\n%s", stale.String())
	}
	if !strings.Contains(stale.String(), "internal/billing") {
		t.Fatalf("the drift must name the new package:\n%s", stale.String())
	}
}

func TestAINonInteractiveDoesNotStopToAskAboutConventions(t *testing.T) {
	if _, err := aiagent.Locate(); err != nil {
		t.Skip("claude CLI not installed")
	}
	root := t.TempDir()
	writeProject(t, root, map[string]string{"go.mod": "module example.com/shop\n\ngo 1.22\n"})
	var out bytes.Buffer
	if err := Run([]string{"ai", "--path", root, "--dry-run", "--no-skills", "add orders"}, strings.NewReader(""), &out, &out); err != nil {
		t.Fatalf("ai --dry-run: %v", err)
	}
	if strings.Contains(out.String(), "[y/N]") {
		t.Fatalf("a piped run must not prompt:\n%s", out.String())
	}
}
