package aiagent

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ongyoo/gokub/internal/manifest"
)

func TestOptionsArgs(t *testing.T) {
	args := Options{
		Prompt:         "add orders",
		SystemPrompt:   "rules",
		PermissionMode: "plan",
		Model:          "opus",
		AllowedTools:   []string{"Read", "Bash(go:*)"},
		Continue:       true,
		Passthrough:    []string{"--debug"},
	}.Args()
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"-p add orders",
		"--append-system-prompt rules",
		"--permission-mode plan",
		"--model opus",
		"--continue",
		"--allowedTools Read,Bash(go:*)",
		"--output-format stream-json --verbose",
		"--debug",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("args %q missing %q", joined, want)
		}
	}
	if args[0] != "-p" || args[1] != "add orders" {
		t.Fatalf("prompt must lead the arguments, got %v", args[:2])
	}
}

func TestOptionsArgsRawSkipsStreamFormat(t *testing.T) {
	args := strings.Join(Options{Prompt: "x", Raw: true}.Args(), " ")
	if strings.Contains(args, "stream-json") {
		t.Fatalf("raw mode must not request stream-json: %s", args)
	}
}

func TestRenderTranscript(t *testing.T) {
	stream := strings.Join([]string{
		`{"type":"system","subtype":"init"}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"Adding the domain."}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash","input":{"command":"go test ./..."}}]}}`,
		`not json`,
		`{"type":"result","result":"done","is_error":false,"num_turns":3,"total_cost_usd":0.12}`,
	}, "\n")
	var out bytes.Buffer
	if err := render(strings.NewReader(stream), &out); err != nil {
		t.Fatalf("render: %v", err)
	}
	got := out.String()
	for _, want := range []string{"Adding the domain.", "· Bash go test ./...", "done", "3 turns · $0.1200"} {
		if !strings.Contains(got, want) {
			t.Fatalf("transcript %q missing %q", got, want)
		}
	}
}

func TestRenderReportsErrorResult(t *testing.T) {
	var out bytes.Buffer
	err := render(strings.NewReader(`{"type":"result","result":"boom","is_error":true}`), &out)
	if err == nil {
		t.Fatal("an error result must fail the run")
	}
}

func TestBuildRulesForAdoptedProject(t *testing.T) {
	root := t.TempDir()
	m := manifest.New("shop", "example.com/shop")
	m.Template = "existing"
	m.Framework = "echo"
	if err := manifest.Write(filepath.Join(root, manifest.FileName), m); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	rules := BuildRules(root)
	for _, want := range []string{"ADOPTED", "example.com/shop", "echo", "gokub add crud", ConventionsFile} {
		if !strings.Contains(rules, want) {
			t.Fatalf("rules missing %q:\n%s", want, rules)
		}
	}
}

func TestBuildRulesIncludesRecordedConventions(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Dir(ConventionsPath(root)), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(ConventionsPath(root), []byte("## Layout\nhandlers live in api/http"), 0o644); err != nil {
		t.Fatalf("write conventions: %v", err)
	}
	if !HasConventions(root) {
		t.Fatal("HasConventions must see the written file")
	}
	rules := BuildRules(root)
	if !strings.Contains(rules, "handlers live in api/http") {
		t.Fatalf("recorded conventions must reach the agent:\n%s", rules)
	}
	if !strings.Contains(rules, "has not been adopted by GOKUB") {
		t.Fatalf("a project without a manifest must say so:\n%s", rules)
	}
}

func TestAdoptPromptWritesOnlyConventions(t *testing.T) {
	prompt := AdoptPrompt()
	if !strings.Contains(prompt, ConventionsFile) {
		t.Fatal("adopt prompt must name the conventions file")
	}
	if !strings.Contains(prompt, "Do not change any application source file") {
		t.Fatal("adopt must stay read-only over application source")
	}
}

func TestRenderDoesNotRepeatTheFinalMessage(t *testing.T) {
	stream := strings.Join([]string{
		`{"type":"assistant","message":{"content":[{"type":"text","text":"All done."}]}}`,
		`{"type":"result","result":"All done.","num_turns":1}`,
	}, "\n")
	var out bytes.Buffer
	if err := render(strings.NewReader(stream), &out); err != nil {
		t.Fatalf("render: %v", err)
	}
	if strings.Count(out.String(), "All done.") != 1 {
		t.Fatalf("the final message must appear once:\n%s", out.String())
	}
}

func TestVerifyReportsFormattingAndBuildFailures(t *testing.T) {
	root := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	write("go.mod", "module example.com/shop\n\ngo 1.22\n")
	write("shop.go", "package shop\n\nfunc Broken() int {\n\treturn \"not an int\"\n}\n")

	failed := Failures(Verify(context.Background(), root, DetectChecks(root)))
	names := map[string]bool{}
	for _, result := range failed {
		names[result.Name] = true
	}
	if !names["build"] {
		t.Fatalf("a type error must fail the build check, got %v", names)
	}

	prompt := RepairPrompt(failed)
	if !strings.Contains(prompt, "go build ./...") {
		t.Fatalf("repair prompt must carry the failing command:\n%s", prompt)
	}
	if !strings.Contains(prompt, "do not silence a check") {
		t.Fatal("repair prompt must forbid silencing the check")
	}
}

func TestVerifyPassesOnACleanModule(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/shop\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "shop.go"), []byte("package shop\n\nfunc Name() string { return \"shop\" }\n"), 0o644); err != nil {
		t.Fatalf("write source: %v", err)
	}
	if failed := Failures(Verify(context.Background(), root, DetectChecks(root))); len(failed) != 0 {
		t.Fatalf("clean module must pass every check, got %v", failed)
	}
}
