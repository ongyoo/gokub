# AI Build (`gokub ai`)

`gokub ai` runs the [Claude Code](https://claude.com/claude-code) CLI headlessly with
GOKUB supplying the two things a coding agent normally lacks in a Go service: **rules**
(what this project is and what may not be broken) and **skills** (the GOKUB workflow
packs). GOKUB owns the conventions; the agent owns the adaptation.

It exists mainly for projects GOKUB did **not** generate. There, `gokub add crud`
writes files in GOKUB's layout, which rarely matches a codebase that already has its
own. `gokub ai` closes that gap: it records the repository's real structure once, then
generates into that structure.

## Requirements

```bash
npm install -g @anthropic-ai/claude-code
claude --version
```

## First run on an existing project

```bash
gokub init            # record the stack in .gokub.yaml
gokub ai adopt        # survey the repository, write .gokub/conventions.md
```

`gokub ai adopt` reads the repository — entrypoints, HTTP layer, persistence, wiring,
tests — and writes `.gokub/conventions.md` describing where code actually lives, the
ordered steps to add a resource *here*, and which GOKUB defaults do not apply. It
changes no application source: the conventions file is the only file it writes.

Commit `.gokub/conventions.md` and `.gokub/conventions.lock`. Every later `gokub ai` run is handed it, and it outranks
GOKUB's own generated layout.

## Building

```bash
gokub ai "add an orders resource with total, status, and a customer relation"
```

The run happens in two steps:

1. **plan** — Claude reads the project and proposes a change; nothing is edited.
2. **apply** — after you confirm, the same session implements the plan.
3. **verify** — GOKUB then runs the project's own verification suite **itself** and
   prints each result. A failing check is handed back to the same session to repair,
   once by default (`--repair <n>`).
4. **learn** — when a repair was needed and the tree is green again, GOKUB spends one
   short turn asking the agent to write the rule that would have avoided the failure
   into `.gokub/learned.md`. That file is handed to every later run. A change that
   passed first time skips this step: it surprised nobody.

When the run ends, GOKUB asks for the next request and keeps the same Claude session —
so a follow-up costs no re-reading of the project. Enter, `exit`, or `--once` ends it.
Piped and non-interactive runs never prompt.

GOKUB runs the checks rather than trusting the agent's own report: a headless agent's
shell can be rewritten or denied by the host's hooks and permissions, so only the CLI's
own run counts as evidence.

`--yes` skips the plan step. Use it on a clean working tree.

## Flags

| Flag | Effect |
|---|---|
| `--path <dir>` | Project directory, default the current one |
| `--yes` | Skip the plan step and apply directly |
| `--model <name>` | Claude model, e.g. `opus` or `sonnet` |
| `--continue` | Continue the previous Claude session in this directory |
| `--dry-run` | Print the `claude` command instead of running it |
| `--raw` | Stream Claude's own output instead of the GOKUB transcript |
| `--no-skills` | Do not install or refresh the GOKUB agent skills |
| `--no-verify` | Skip the checks GOKUB runs after applying |
| `--no-learn` | Do not record what a repaired failure taught |
| `--once` | Stop after one request instead of asking for the next |
| `--repair <n>` | How many times the agent may retry after a failed check, default 1 |
| `-- <flags>` | Everything after `--` is passed to `claude` untouched |

## Verification is derived, not assumed

```bash
gokub ai checks          # show the suite and why each check applies
gokub ai checks --run    # run it now
```

GOKUB builds the suite from what the project contains: `gofmt`, `go build`, `go vet`,
and `go test` for a Go module; `golangci-lint run` when a `.golangci.*` config is
present and the linter is installed, or `make lint` when that is how the project lints;
`staticcheck`, `sqlc diff`, `buf lint` when those are configured and installed; and
`gokub doctor` when the project has a `.gokub.yaml`. A tool that is configured but not
installed is left out rather than reported as a failure.

To decide for yourself, write `.gokub/checks` — one command per line, `#` for comments:

```text
# .gokub/checks
make verify
go test -race ./...
```

That file replaces detection entirely. An empty one turns verification off.

## Conventions go stale

```bash
gokub ai adopt --check   # fresh, stale, or missing — and what moved
```

`gokub ai adopt` records a fingerprint of the repository's shape in
`.gokub/conventions.lock`: the module declaration and the set of Go packages. Editing
inside an existing package leaves it fresh; adding, moving, or deleting a package makes
it stale, and `gokub ai` says so — naming the packages that appeared — before building
against a map that no longer describes the project. On an interactive terminal it offers
to re-survey first.

## What the agent is allowed to do

Headless runs auto-deny anything not explicitly allowed, so the allow-list is the real
capability boundary: file reads and edits, read-only `git`, `gokub`, the Go toolchain,
and exactly the binaries this project's detected checks run — the allow-list and the
verification suite come from the same detection, so they cannot drift apart. It cannot push, deploy, install packages, or reach the network
through a shell. `gokub ai adopt` is narrower still — read-only apart from writing the
conventions file.

## Inspecting the rules

```bash
gokub ai rules
```

Prints exactly what GOKUB appends to the agent's system prompt: the manifest summary,
the domain map, the behavioral rules, the command vocabulary, the lessons in
`.gokub/learned.md`, and the recorded conventions. Read it when the agent does something you did not expect — the answer is
usually in there.
