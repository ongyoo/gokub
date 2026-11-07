package aiagent

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// LearnedFile accumulates the rules GOKUB's runs discovered the hard way — the
// mistakes a check caught. It is fed to every later run, so the same mistake
// costs a repair round once rather than every time.
const LearnedFile = ".gokub/learned.md"

// ReadLearned returns the accumulated lessons, or "" when there are none.
func ReadLearned(root string) string {
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(LearnedFile)))
	if err != nil {
		return ""
	}
	return string(data)
}

// LearnPrompt asks the agent to distill a repaired failure into a durable rule.
// It is only worth a turn after a repair: a run that passed first time surprised
// nobody and has nothing to teach.
func LearnPrompt(request string, failed []CheckResult) string {
	var b strings.Builder
	b.WriteString("The change is green now. Before you stop, record what would have made it green the first time.\n\n")
	fmt.Fprintf(&b, "Request: %s\n", request)
	b.WriteString("Checks that failed on the first attempt: ")
	names := make([]string, len(failed))
	for i, result := range failed {
		names[i] = result.Name
	}
	b.WriteString(strings.Join(names, ", "))
	b.WriteString("\n\nAppend to " + LearnedFile + " (create it if absent, starting with `# Learned`):\n")
	b.WriteString("- At most 3 bullets, each a rule a future change in THIS repository must follow.\n")
	b.WriteString("- Write the rule, not the story: \"handlers must X\", not \"I forgot X\".\n")
	b.WriteString("- Name the file or package the rule applies to.\n")
	b.WriteString("- Merge into an existing bullet when one already covers it; never duplicate.\n")
	b.WriteString("- Keep the whole file under 50 lines; drop the least useful bullet if it would grow past that.\n")
	b.WriteString("- If the failure was a one-off typo that teaches nothing durable, write nothing and say so.\n")
	b.WriteString("\nEdit only " + LearnedFile + ". Do not touch any other file.")
	return b.String()
}

// LearnAllowedTools keeps the reflection step to the one file it writes.
var LearnAllowedTools = []string{"Read", "Write", "Edit", "Glob", "Grep"}
