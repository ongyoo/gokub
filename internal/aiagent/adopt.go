package aiagent

import "strings"

// AdoptPrompt is the task given to Claude Code by `gokub ai adopt`: survey a
// repository GOKUB did not generate and write down how it is really built, so
// every later `gokub ai` run generates code that fits it.
func AdoptPrompt() string {
	return strings.TrimSpace(`
Survey this repository and record how it is actually built, then write ` + ConventionsFile + `.

Investigate, using the code as the only source of truth:
1. Entrypoints: every main package, how the process starts, and how it shuts down.
2. HTTP layer: the framework in use, where handlers live, how a route is registered,
   the request/response and error shapes, how validation happens, which middleware runs.
3. Persistence: the driver or ORM, where queries live, how transactions are handled,
   how migrations are applied, how models map to tables.
4. Composition: where dependencies are wired, how configuration is loaded, how secrets are read.
5. Messaging, jobs, or schedulers if present.
6. Tests: the style, the helpers, the fixtures, and the command that runs them.
7. The naming and package conventions a new module is expected to follow.

Then write ` + ConventionsFile + ` with these sections, each stating FILE PATHS from this
repository, not generic advice:

# GOKUB conventions
## Layout            — the directory map and what belongs in each place
## Adding a resource — the exact, ordered steps to add a new resource here, naming the file
                       each step creates or edits, written so it can be followed literally
## HTTP              — handler signature, route registration point, request/response/error shape
## Persistence       — where queries live, transaction handling, migration workflow
## Wiring            — where a new dependency must be registered
## Testing           — how to test a new resource here, and the command that runs the suite
## Verification      — the checks that must pass before a change is done
## Do not            — the GOKUB defaults that do NOT apply to this repository

Rules for this task:
- Do not change any application source file. The only file you create is ` + ConventionsFile + `.
- Describe what the repository does today, not what it should do. Where the repository is
  inconsistent, say so and name the variant that is dominant.
- Be concrete and short. Every line should help a later agent put a file in the right place.
`)
}

// AdoptAllowedTools keeps the survey read-only apart from writing the
// conventions file itself.
var AdoptAllowedTools = []string{
	"Read", "Glob", "Grep", "TodoWrite", "Skill", "Write", "Edit",
	"Bash(gokub:*)", "Bash(go list:*)", "Bash(go vet:*)", "Bash(git log:*)", "Bash(git status:*)",
}
