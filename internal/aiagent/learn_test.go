package aiagent

import (
	"strings"
	"testing"
)

func TestLearnPromptNamesTheFailedChecksAndBoundsTheFile(t *testing.T) {
	prompt := LearnPrompt("add an orders resource", []CheckResult{
		{Check: Check{Name: "build", Args: []string{"go", "build", "./..."}}},
		{Check: Check{Name: "test", Args: []string{"go", "test", "./..."}}},
	})
	for _, want := range []string{"add an orders resource", "build, test", LearnedFile, "under 50 lines", "At most 3 bullets"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("learn prompt missing %q:\n%s", want, prompt)
		}
	}
}

func TestLearnedLessonsReachTheRules(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, LearnedFile, "# Learned\n- handlers in api/http must call writeError, never http.Error")
	rules := BuildRules(root)
	if !strings.Contains(rules, "never http.Error") {
		t.Fatalf("learned rules must be handed to the next run:\n%s", rules)
	}
	if !strings.Contains(rules, "Treat them as binding") {
		t.Fatal("learned rules must be framed as binding")
	}
}
