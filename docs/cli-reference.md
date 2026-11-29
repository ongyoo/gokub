# CLI Reference

Use `gokub help <command>` for the complete flags and examples shipped with your
installed version.

Build and platform metadata is available for diagnostics and automation:

```bash
gokub version
gokub version --json
```

Release builds include the source commit and build date. JSON mode also reports the
repository, Go toolchain, operating system, and architecture without printing the
logo.

Running `gokub` without arguments opens a context-aware arrow-key Command Center in
an interactive terminal. In pipes and CI it prints help and never waits for input.

## Shell Completion

Install completion for the shell in `$SHELL`:

```bash
gokub completion install
```

An explicit shell can be selected with `gokub completion install bash`, `zsh`, or
`fish`. Bash and Zsh installation adds one marked, idempotent block to the matching
shell rc file. Fish uses its native user completion directory. Open a new terminal
after installation.

To inspect or source a generated script without changing configuration:

```bash
gokub completion zsh
gokub completion bash
gokub completion fish
```

## Projects

```bash
gokub init
gokub init ./existing-api --provider all
gokub new
gokub new example-api --module github.com/example/example-api --go-version 1.26
gokub new api --framework fiber-v2 --database pgx --handler-style result
gokub new api --features redis,auth,email   # scaffold add-ons + their env vars
gokub status
gokub status --json
gokub context          # compact stack + domains + packages map (token-cheap for AI)
gokub context --routes # also list every route found in source
gokub context --json   # full map: every route with file:line
gokub doctor
gokub doctor --json
gokub score
gokub graph
gokub upgrade --check
```

`new` accepts `--handler-style explicit` (default) or `--handler-style result`.
The result style generates a `pkg/result` (a small `Result`/Either type) and
handlers written in railway style — `result.FlatMap(parseBody(c), …)` composed
into a single `respond`, with all errors funneled through one mapper
(`HTTPError`/`BadRequest` → 400, the not-found sentinel → 404, everything else a
generic 500). The choice is recorded as `handler_style` in `.gokub.yaml`, so
`gokub add crud` generates matching handlers. It applies to any framework.

`init` adopts an existing Go module without changing application source. It reads
`go.mod`, detects supported frameworks, databases, messaging libraries, project
style, and architecture, then creates `.gokub.yaml`, `gokub.init`, MCP config, and
portable skills. Existing `AGENTS.md`, `CLAUDE.md`, and agent config files are
preserved. Re-running the command installs missing files and refreshes the marker;
use `--force` only to refresh GOKUB-managed agent files.

Detection can be corrected explicitly:

```bash
gokub init --framework gin --database postgres --style monolith
```

`new` creates a project through the interactive wizard. Use `--go-version`
with a `major.minor` value for non-interactive creation; see the
[Go version policy](go-versions.md). `status` reads the project
manifest; JSON mode returns project metadata, features, recipes, and capability
provider state without reading environment files. `doctor` checks manifest readability, expected structure, configuration,
and generated project health. JSON output includes a stable summary and individual
checks, prints no logo, and exits unsuccessfully when any check fails.

Doctor also reports **warnings**: checks that do not fail the run but mean GOKUB
reads the project wrong. It warns when `go.mod` directly requires a library for a
capability that `.gokub.yaml` does not record (for example `go-redis` with cache
off; fix with `gokub enable cache redis --manifest-only`), and it repeats the
manifest findings of `upgrade --check` (old schema, deprecated `features:`
entries). `gokub doctor --strict` fails on warnings too; generated CI runs it
together with `gokub graph --check`.

`context` reads the code, not naming conventions. It lists every package under
`internal/` and `pkg/` with its package-doc summary, and every HTTP route traced
statically from where the router is created through `Group("/v1")` calls,
variables, and the functions the group is passed to (gin, echo, fiber, chi, and
net/http). A domain's route is the real one (`/api/v1/orders`, not a guess from
its name); a domain whose routes never reach the router is marked
`routes not mounted`, and a route whose group prefix cannot be traced is flagged
as partial instead of guessed. Entity fields come from the struct named like the
domain in any file of the package.

Doctor compares those routes with the OpenAPI document (`docs/swagger.json` or
another usual location) and warns about routes missing from the spec and spec
operations with no route. Health, metrics, and swagger routes are exempt.

`score` measures static project signals across Architecture, Security, Testing, and
Operations. It returns recommendations for every missed check. It checks what is
on disk, not what the code does: 100/100 means the hygiene is in place, not that
tests pass or the service behaves correctly. The report (and `--json`, under
`scope` and `not_measured`) says so explicitly. Do not use it as a release gate
on its own; pair it with `go test -race ./...`, integration tests, and checks
against a running environment. The Testing category counts integration tests only
when `_test.go` files exist under `tests/` or carry `//go:build integration`.

```bash
gokub score
gokub score --json
gokub score --fail-under 80
gokub score --with-tests            # also run go test ./...; failing tests fail the command
gokub score --with-tests --integration   # run with -tags integration
```

With `--with-tests` the report includes the test run (`tests` in JSON); any
failing package sets the grade to `Tests failing` and exits non-zero whatever
the static score.

The JSON mode does not print the terminal logo, so it can be consumed safely by CI
and automation. Scoring never executes project code. `--fail-under 80` exits with
an error when the score is lower than 80; it can be combined with `--json` without
changing the report schema.
Architecture scoring uses the same static cycle and boundary analysis as
`gokub graph --check`; `doctor` reports those violations as a failed check as well.

Generated projects expose the same gate through `make score`. The default minimum
is 80 and can be overridden without editing the Makefile:

```bash
make score SCORE_MIN=90
```

VS Code users can run **GOKUB: Quality Gate** and enter the minimum score.

`graph` parses imports between packages inside the project's Go module:

```bash
gokub graph
gokub graph --format mermaid
gokub graph --format json
gokub graph --include-tests
gokub graph --check
gokub graph --check --format json
```

Mermaid and JSON output do not print the logo. Test imports are excluded by default,
and the scanner never compiles or executes project code. `--check` fails on package
cycles and outward clean-architecture dependencies such as domain importing
platform or transport. Combined with JSON it returns the graph and typed violations.
Generated projects expose the gate through `make graph-check` and the VS Code task
**GOKUB: Architecture Check**.

## Features

```bash
gokub add auth
gokub add crud product
gokub add crud order --fields "customer:string,total:float64,paidAt:time,note:string?"
gokub add crud --from-sql schema.sql
gokub add endpoint order upsert --method POST --path /upsert
gokub add grpc
gokub add model user --from user.json
gokub remove auth
```

`gokub add crud` accepts `--fields "name:type[:validate],..."` (types:
string,int,int64,float64,bool,time,uuid,json; `?` marks optional; a third
segment is a go-playground/validator rule). `name:belongsTo=<table>` (alias
`ref=<table>`) adds a `<name>_id` foreign key that REFERENCES `<table>(id)`
(indexed; skipped for MongoDB). Add `--auth` to protect the generated routes
with a JWT bearer `RequireAuth` middleware (`pkg/auth`, `JWT_SECRET`). Add
`--seed` to generate a deterministic sample-data seeder plus a
`cmd/seed-<name>` runner (`go run ./cmd/seed-<name> -n 50`). To adopt
an existing table, pass
`--from-sql <file.sql>` or `--sql "CREATE TABLE ..."` to derive the fields from
its schema — `id`/`created_at`/`updated_at` are ignored, the resource name is
taken from the table name when omitted, and no migration is written.

Available feature scaffolds include authentication, CRUD, PostgreSQL, MongoDB,
Redis, Kafka, RabbitMQ, NATS, gRPC, cron, email, WebSocket, OpenTelemetry, Docker,
GitHub Actions, and transactional outbox.

`gokub add endpoint <domain> <name> [--method POST] [--path /name]` scaffolds a
non-CRUD endpoint on an existing domain — a handler method, a `Service` method
stub, and the route registration (inserted after the CRUD routes) — so you write
only the business logic. It works on domains generated by any version.

The model generator accepts sample JSON and JSON Schema. See the
[JSON model generator guide](json-model-generator.md) for type mapping, paths, and
overwrite controls.

## Capabilities

Capabilities describe what the project needs while providers describe how it is
implemented.

```bash
gokub enable messaging
gokub enable messaging kafka
gokub switch messaging rabbitmq
gokub disable messaging
```

| Capability | Providers |
|---|---|
| Authentication | auth |
| Cache | Redis |
| Database | PostgreSQL, MongoDB |
| Messaging | Kafka, RabbitMQ, NATS |
| Observability | OpenTelemetry |
| Resilience | resilience (stdlib only) |
| Infrastructure | Docker, GitHub Actions |

When a provider is omitted in an interactive terminal, GOKUB asks you to choose
with Up/Down and Enter.

Every capability command reports the files it created, modified, or removed.
Preview first on a project with existing code:

```bash
gokub enable cache redis --dry-run        # print the diff, write nothing
gokub enable cache redis --manifest-only  # already wired Redis by hand: record it only
```

`--dry-run` works on `enable`, `switch`, `disable`, and `recipe add`. It runs the
change on a scratch copy of the project, so the diff is exact; `go mod tidy` is
skipped and noted. Generated scaffolds never overwrite an existing file.

Database and messaging providers are recorded in the `database:` and
`messaging:` fields, never as `features:` entries.

## Resilience

```bash
gokub add resilience        # or: gokub enable resilience --dry-run
```

Writes `pkg/resilience` (standard library only, with its own tests) and, in
framework projects, `RateLimit`/`Shed` middleware in `pkg/middleware/<framework>`:

- `Breaker`: circuit breaker for outbound calls. Half-open admits a bounded
  number of probes and every probe frees its slot even when it panics or is
  canceled, so the breaker cannot stick in half-open. Results from calls that
  started before a state change are ignored.
- `RateLimiter`: keyed token bucket (per client IP by default) with 429 and
  `Retry-After`. Per process; it never holds state that matters for money.
- `Shedder`: caps in-flight requests and answers 503 immediately past the cap.
- `Readiness`: runs every dependency check concurrently with its own timeout;
  `server.RegisterHealth(ready.Ready)` makes `/health/ready` cover them all.
  Optional checks are reported without failing readiness.
- `Heartbeat`: background workers call `Beat()`; its `Check` fails readiness
  when a worker stops looping.

Existing files are never overwritten. Wiring is left to you on purpose; the
snippet is in `pkg/resilience/doc.go`.

## Recipes

```bash
gokub recipe list
gokub recipe add api
gokub recipe add event-driven
```

| Recipe | Adds |
|---|---|
| `api` | Auth, PostgreSQL, Redis, Docker, and GitHub Actions |
| `event-driven` | PostgreSQL, Kafka, outbox, OpenTelemetry, Docker, and GitHub Actions |

Recipes update `.gokub.yaml` and generate only missing feature scaffolds.
Preview with `gokub recipe add <name> --dry-run`.

## AI Build

```bash
gokub ai adopt                                   # map an existing repository into .gokub/conventions.md
gokub ai "add an orders resource with a total"   # plan, confirm, then build
gokub ai --yes "add pagination to products"      # build without the plan step
gokub ai rules                                   # print the rules handed to the agent
gokub ai checks --run                            # run the verification suite detected for this project
gokub ai adopt --check                           # are the recorded conventions still current?
```

Runs the Claude Code CLI headlessly with GOKUB's rules and skill packs loaded. Requires
`npm install -g @anthropic-ai/claude-code`. See [AI build](ai-build.md).

## Templates And Agents

```bash
gokub template add ./my-template
gokub template search api --install
gokub template install owner/go-service-template --ref v1.0.0
gokub template list
gokub skill install
gokub agent init
gokub mcp serve
gokub plugin list
```

See [Custom templates](custom-templates.md) and [Integrations](integrations.md) for
the full workflows. See [Plugins](plugins.md) for the executable plugin contract and
security model.

## Maintenance

```bash
gokub update --check
gokub update
gokub upgrade
gokub uninstall
gokub uninstall --yes
gokub uninstall --purge
```

Normal uninstall removes the active CLI binary. `--purge` also removes custom
templates and local GOKUB data. Homebrew installations must be removed with
`brew uninstall gokub` so Homebrew's package state remains consistent.

`update` checks the latest GitHub release, selects the current platform archive,
verifies it against `checksums.txt`, asks for confirmation, and atomically replaces
a standalone macOS/Linux binary. Use `--check` for read-only checks, `--yes` for
controlled automation, and `--json` for a machine-readable plan. Homebrew-managed
installations must use `brew upgrade gokub`.

`upgrade` versions and migrates `.gokub.yaml` after showing a plan and creating a
backup. See [Project upgrades](project-upgrades.md) for interactive, CI, JSON, and
rollback behavior.

## Roadmap Commands

Signed remote plugin publishing is not exposed by the current release. It requires
artifact signing, provenance, compatibility metadata, revocation, and a trusted
registry policy before remote installation can be enabled safely.
