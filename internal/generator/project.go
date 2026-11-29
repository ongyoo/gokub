package generator

import (
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	gokub "github.com/ongyoo/gokub"
	"github.com/ongyoo/gokub/internal/agentskills"
	"github.com/ongyoo/gokub/internal/goversion"
	"github.com/ongyoo/gokub/internal/manifest"
	"github.com/ongyoo/gokub/internal/projectmeta"
	customtemplates "github.com/ongyoo/gokub/internal/templates"
)

var resourceNamePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)

func NewProject(root string, m manifest.Manifest) error {
	if m.SchemaVersion == 0 {
		m.SchemaVersion = manifest.CurrentSchemaVersion
	}
	if m.GeneratorVersion == "" {
		m.GeneratorVersion = gokub.Version
	}
	if m.GoVersion == "" {
		m.GoVersion = goversion.Recommended
	}
	if err := manifest.Validate(m); err != nil {
		return err
	}
	if source, custom, err := customtemplates.Resolve(m.Template); err != nil {
		return err
	} else if custom {
		if err := customtemplates.Generate(source, root, m); err != nil {
			return err
		}
		target := filepath.Join(root, m.Name)
		if err := addProjectTooling(target, m); err != nil {
			return err
		}
		if err := manifest.Write(filepath.Join(target, manifest.FileName), m); err != nil {
			return err
		}
		return projectmeta.WriteMarker(target, gokub.Version, m)
	}
	return newKitProject(root, m)
}

func addProjectTooling(target string, m manifest.Manifest) error {
	files := map[string]string{
		"AGENTS.md":           agentsFile(m),
		"CLAUDE.md":           claudeFile(m),
		".codex/config.toml":  codexConfigFile(),
		".mcp.json":           mcpConfigFile(),
		".vscode/launch.json": vscodeLaunchFile(m),
		".vscode/tasks.json":  vscodeTasksFile(),
		".run/GOKUB.run.xml":  jetbrainsRunFile(m),
	}
	for name, content := range files {
		if err := writeNew(filepath.Join(target, name), content); err != nil {
			return err
		}
	}
	if logo, err := gokub.Assets.ReadFile("gokub_logo.png"); err == nil {
		if err := writeNewBytes(filepath.Join(target, "docs", "gokub_logo.png"), logo); err != nil {
			return err
		}
	}
	_, err := agentskills.Install(target, "all", false)
	return err
}

func WriteAgentFiles(root, provider string) ([]string, error) {
	return writeAgentFiles(root, provider, true, false)
}

// InitializeAgentFiles installs agent context into an existing project. By
// default it preserves instruction/config files already owned by the project.
func InitializeAgentFiles(root, provider string, force bool) ([]string, error) {
	return writeAgentFiles(root, provider, force, force)
}

func writeAgentFiles(root, provider string, replaceFiles, forceSkills bool) ([]string, error) {
	m, err := manifest.Read(filepath.Join(root, manifest.FileName))
	if err != nil {
		return nil, err
	}
	files := map[string]string{}
	switch provider {
	case "codex":
		files["AGENTS.md"] = agentsFile(m)
		files[filepath.Join(".codex", "config.toml")] = codexConfigFile()
	case "claude":
		files["CLAUDE.md"] = claudeFile(m)
		files[".mcp.json"] = mcpConfigFile()
	case "all", "":
		files["AGENTS.md"] = agentsFile(m)
		files["CLAUDE.md"] = claudeFile(m)
		files[filepath.Join(".codex", "config.toml")] = codexConfigFile()
		files[".mcp.json"] = mcpConfigFile()
	case "copilot", "gemini", "portable":
		// Agent-specific skill and instruction files are installed below.
	default:
		return nil, fmt.Errorf("unknown agent provider %q", provider)
	}
	written := make([]string, 0, len(files))
	for name, content := range files {
		path := filepath.Join(root, name)
		if !replaceFiles {
			if _, err := os.Stat(path); err == nil {
				continue
			}
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			return nil, err
		}
		written = append(written, name)
	}
	installed, err := agentskills.Install(root, provider, forceSkills)
	if err != nil {
		return nil, err
	}
	written = append(written, installed...)
	return written, nil
}

// kitProvidedFeatures are wired by the kit generator itself (database,
// messaging, CI), so they must not be scaffolded again as standalone packages.
var kitProvidedFeatures = map[string]bool{
	"postgres": true, "pgx": true, "mongodb": true,
	"kafka": true, "rabbitmq": true, "nats": true,
	"docker": true, "github-actions": true,
}

// ApplyAddOns scaffolds the standalone add-on features in the list (redis, auth,
// email, …), skipping kit-provided ones, and runs a single tidy afterwards so
// their new dependencies resolve.
func ApplyAddOns(root string, features []string) error {
	added := false
	for _, feature := range features {
		if kitProvidedFeatures[feature] {
			continue
		}
		if err := AddFeature(root, feature, ""); err != nil {
			return err
		}
		added = true
	}
	if added {
		return TidyModule(root)
	}
	return nil
}

func AddFeature(root, feature, name string) error {
	if name == "" {
		name = feature
	}
	switch feature {
	case "crud":
		return addCRUD(root, name, "", false, false)
	case "kafka", "rabbitmq", "nats":
		return wireMessaging(root, feature)
	case "auth", "redis", "postgres", "mongodb", "grpc", "cron", "email", "websocket", "otel", "outbox":
		if err := writeNew(filepath.Join(root, "internal", feature, feature+".go"), featureScaffold(feature)); err != nil {
			return err
		}
		return appendFeatureEnv(root, feature)
	case "resilience":
		return addResilience(root)
	case "docker":
		return writeNew(filepath.Join(root, "deployments", "docker.md"), "# Docker\n\nDocker support is enabled for this project.\n")
	case "github-actions":
		m, err := manifest.Read(filepath.Join(root, manifest.FileName))
		if err != nil {
			return fmt.Errorf("read project manifest: %w", err)
		}
		return writeNew(filepath.Join(root, ".github", "workflows", "ci.yml"), ciFile(ciGoVersion(m)))
	default:
		return fmt.Errorf("unknown feature %q", feature)
	}
}

// AutoWireDomain inserts a domain's Register call (and its import) into the
// service main.go at the `// gokub:register` marker, so `gokub add crud` needs
// no manual paste. It returns the main.go path when it wired the domain, or an
// empty string when no marked main was found (the caller then prints the
// snippet). It is idempotent.
func AutoWireDomain(root, name string, auth bool) (string, error) {
	m, err := manifest.Read(filepath.Join(root, manifest.FileName))
	if err != nil {
		return "", err
	}
	pkg := featureName(name)
	mains, _ := filepath.Glob(filepath.Join(root, "cmd", "*", "main.go"))
	for _, path := range mains {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		content := string(data)
		if !strings.Contains(content, "// gokub:register") {
			continue
		}
		if strings.Contains(content, pkg+".Register(") {
			return path, nil // already wired
		}
		// Prefer the shared api group variable when present so the domain
		// inherits any group-wide middleware; fall back to server.API().
		group := "server.API()"
		if strings.Contains(content, "\tapi :=") {
			group = "api"
		}
		call := pkg + ".Register(" + group + ", deps"
		if auth {
			call += ", middleware.RequireAuth()"
		}
		call += ")"
		block := fmt.Sprintf("if err := %s; err != nil {\n\t\tlogrus.Fatalf(\"register %s: %%v\", err)\n\t}\n\t// gokub:register", call, pkg)
		content = strings.Replace(content, "// gokub:register", block, 1)

		imports := "\t\"" + m.Module + "/internal/" + pkg + "\"\n"
		if auth && !strings.Contains(content, "/pkg/middleware/"+m.Framework+"\"") {
			imports += "\tmiddleware \"" + m.Module + "/pkg/middleware/" + m.Framework + "\"\n"
		}
		content = strings.Replace(content, "import (\n", "import (\n"+imports, 1)

		formatted, err := format.Source([]byte(content))
		if err != nil {
			return "", fmt.Errorf("wire %s: %w", filepath.Base(path), err)
		}
		if err := os.WriteFile(path, formatted, 0o644); err != nil {
			return "", err
		}
		return path, nil
	}
	return "", nil
}

// CRUDWiringSnippet returns Go the user pastes into their server setup to wire a
// generated domain (import, service, migration, routes). When auth is true the
// routes are guarded with the RequireAuth middleware. database selects the
// repository constructor (in-memory NewRepository() when "none").
func CRUDWiringSnippet(module, name, database string, auth bool) string {
	pkg := featureName(name)
	mwArg := ""
	if auth {
		mwArg = ", middleware.RequireAuth()"
	}
	return fmt.Sprintf("import %q\n\n"+
		"if err := %s.Register(api, deps%s); err != nil {\n"+
		"\tlogrus.Fatalf(\"register %s: %%v\", err)\n"+
		"}",
		module+"/internal/"+pkg, pkg, mwArg, pkg)
}

// AddCRUD generates a domain module for name. fieldsSpec is an optional
// "name:type[:validate],..." list; empty uses the default Name/Price fields.
// When auth is true the domain's routes are protected with RequireAuth. When
// seed is true a deterministic sample-data seeder and a cmd/seed-<name> runner
// are generated.
func AddCRUD(root, name, fieldsSpec string, auth, seed bool) error {
	return addCRUD(root, name, fieldsSpec, auth, seed)
}

func addCRUD(root, name, fieldsSpec string, auth, seed bool) error {
	fields, err := parseFields(fieldsSpec)
	if err != nil {
		return err
	}
	return addCRUDFields(root, name, fields, true, auth, seed)
}

// AddCRUDFromSQL derives a domain from a CREATE TABLE statement and generates
// its module. When name is empty it is derived from the table name. No
// migration is written because the source table already exists. It returns the
// resolved resource name for wiring output.
func AddCRUDFromSQL(root, name, sqlText string, auth, seed bool) (string, error) {
	table, fields, err := parseCreateTable(sqlText)
	if err != nil {
		return "", err
	}
	if name == "" {
		name = singularize(table)
	}
	return name, addCRUDFields(root, name, fields, false, auth, seed)
}

func addCRUDFields(root, name string, fields []Field, writeMigration, auth, seed bool) error {
	if !resourceNamePattern.MatchString(name) {
		return fmt.Errorf("resource name %q must contain only letters, numbers, hyphens, or underscores", name)
	}
	m, err := manifest.Read(filepath.Join(root, manifest.FileName))
	if err != nil {
		return fmt.Errorf("read project manifest: %w", err)
	}
	framework := m.Framework
	if !containsString(supportedFrameworks, framework) {
		return fmt.Errorf("CRUD generation requires gin, fiber, fiber-v2, or echo; run `gokub init --framework <name>` to set the existing project's framework")
	}
	database := normalizeDatabase(m.Database)
	pkg := featureName(name)
	typeName := exported(name)

	// Ensure the shared packages the generated domain depends on exist. writeNew
	// skips files already present, so adopted projects get them once and kit
	// projects are left untouched.
	shared := map[string]string{
		filepath.Join(root, "pkg", "api", "response.go"):                 kitAPIResponseFile(),
		filepath.Join(root, "pkg", "utils", "utils.go"):                  kitUtilsFile(),
		filepath.Join(root, "pkg", "validator", "validator.go"):          kitValidatorFile(),
		filepath.Join(root, "internal", "app", "events", "publisher.go"): kitEventsPublisherFile(),
		filepath.Join(root, "internal", "app", "events", "contracts.go"): kitEventsContractsFile(),
		filepath.Join(root, "internal", "app", "deps.go"):                kitDepsFile(m.Module, database),
	}

	dir := filepath.Join(root, "internal", pkg)
	files := map[string]string{
		filepath.Join(dir, "model.go"):        kitModelFile(pkg, typeName, database, fields),
		filepath.Join(dir, "repository.go"):   kitRepositoryFile(pkg, typeName, database, fields),
		filepath.Join(dir, "service.go"):      kitServiceFile(m.Module, pkg, typeName),
		filepath.Join(dir, "service_test.go"): kitServiceTestFile(pkg, typeName),
		filepath.Join(dir, "handler.go"):      kitHandlerFile(m.Module, framework, pkg, typeName, m.HandlerStyle, fields),
		filepath.Join(dir, "handler_test.go"): kitHandlerTestFile(framework, pkg, fields),
		filepath.Join(dir, "router.go"):       kitRouterFile(framework, pkg),
		filepath.Join(dir, "wire.go"):         kitWireFile(m.Module, framework, pkg, typeName, database),
	}
	if auth {
		shared[filepath.Join(root, "pkg", "auth", "auth.go")] = kitAuthCoreFile()
		shared[filepath.Join(root, "pkg", "middleware", framework, "auth.go")] = kitAuthMiddlewareFile(m.Module, framework)
	}
	if m.HandlerStyle == "result" {
		shared[filepath.Join(root, "pkg", "result", "result.go")] = kitResultFile()
	}
	if seed {
		if database == "postgres" || database == "pgx" || database == "mongodb" {
			files[filepath.Join(dir, "seed.go")] = kitSeedFile(pkg, typeName, fields)
			files[filepath.Join(root, "cmd", "seed-"+pkg, "main.go")] = kitSeedCmdFile(m.Module, pkg, database)
		} else {
			return fmt.Errorf("--seed requires a database (postgres, pgx, or mongodb)")
		}
	}
	for path, content := range shared {
		if err := writeNew(path, content); err != nil {
			return err
		}
	}
	for path, content := range files {
		if err := writeNew(path, content); err != nil {
			return err
		}
	}
	if !writeMigration {
		return nil
	}
	return writeCRUDMigration(root, database, name, fields)
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func writeNew(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	if strings.HasSuffix(path, ".go") {
		if formatted, err := format.Source([]byte(content)); err == nil {
			content = string(formatted)
		}
	}
	return os.WriteFile(path, []byte(content), 0o644)
}

func writeNewBytes(path string, content []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	return os.WriteFile(path, content, 0o644)
}

func moduleFile(module, goVersion string) string {
	return "module " + module + "\n\ngo " + goversion.GoModVersion(goVersion) + "\n"
}

func vscodeLaunchFile(m manifest.Manifest) string {
	return fmt.Sprintf(`{
  "version": "0.2.0",
  "configurations": [
    {
      "name": "GOKUB: Run service",
      "type": "go",
      "request": "launch",
      "mode": "debug",
      "program": "${workspaceFolder}/cmd/%s",
      "cwd": "${workspaceFolder}",
      "env": {
        "APP_ENV": "local",
        "PORT": "8080"
      }
    },
    {
      "name": "GOKUB: Debug current test",
      "type": "go",
      "request": "launch",
      "mode": "test",
      "program": "${fileDirname}"
    }
  ]
}
`, m.Name)
}

func vscodeTasksFile() string {
	return `{
  "version": "2.0.0",
  "tasks": [
    {
      "label": "GOKUB: Test",
      "type": "shell",
      "command": "go test ./...",
      "group": { "kind": "test", "isDefault": true },
      "problemMatcher": "$go"
    },
    {
      "label": "GOKUB: Build",
      "type": "shell",
      "command": "go build ./...",
      "group": { "kind": "build", "isDefault": true },
      "problemMatcher": "$go"
    },
    {
      "label": "GOKUB: Quality Gate",
      "type": "shell",
      "command": "gokub score --fail-under ${input:gokubScoreMin}",
      "problemMatcher": []
    },
    {
      "label": "GOKUB: Architecture Check",
      "type": "shell",
      "command": "gokub graph --check",
      "problemMatcher": []
    }
  ],
  "inputs": [
    {
      "id": "gokubScoreMin",
      "type": "promptString",
      "description": "Minimum GOKUB project score",
      "default": "80"
    }
  ]
}
`
}

func jetbrainsRunFile(m manifest.Manifest) string {
	return fmt.Sprintf(`<component name="ProjectRunConfigurationManager">
  <configuration default="false" name="GOKUB: Run service" type="GoApplicationRunConfiguration" factoryName="Go Application">
    <module name="%s" />
    <working_directory value="$PROJECT_DIR$" />
    <envs>
      <env name="APP_ENV" value="local" />
      <env name="PORT" value="8080" />
    </envs>
    <kind value="PACKAGE" />
    <package value="%s/cmd/%s" />
    <directory value="$PROJECT_DIR$" />
    <filePath value="$PROJECT_DIR$" />
    <method v="2" />
  </configuration>
</component>
`, m.Name, m.Module, m.Name)
}

func codexConfigFile() string {
	return `[mcp_servers.gokub]
command = "gokub"
args = ["mcp", "serve"]
`
}

func mcpConfigFile() string {
	return `{
  "mcpServers": {
    "gokub": {
      "command": "gokub",
      "args": ["mcp", "serve"]
    }
  }
}
`
}

func agentsFile(m manifest.Manifest) string {
	if m.Template == "existing" {
		return fmt.Sprintf(`# AGENTS.md

This existing Go project is initialized for GOKUB-assisted development.

## Project

- Name: %[1]s
- Module: %[2]s
- HTTP framework: %[3]s
- Database: %[4]s
- Messaging: %[5]s

## Workflow

- Read `+"`gokub.init`"+`, `+"`.gokub.yaml`"+`, and the relevant skill under `+"`.agents/skills`"+` before changing code.
- Preserve the repository's existing architecture and conventions.
- Scaffold new domains with GOKUB, giving the real fields, then write only the business logic: `+"`gokub add crud <name> --fields \"customer:string,total:float64,paidAt:time,note:string?\"`"+` (or the `+"`gokub_add_crud`"+` MCP tool). Types: string,int,int64,float64,bool,time,uuid,json; `+"`belongsTo=<table>`"+` (alias `+"`ref=<table>`"+`) adds a foreign key; suffix ? = optional; a third `+"`:rule`"+` is a validator.
- Adopting an existing table? Derive fields from its schema: `+"`gokub add crud --from-sql schema.sql`"+` (or `+"`--sql \"CREATE TABLE ...\"`"+`, or the `+"`gokub_add_crud`"+` MCP tool with a `+"`sql`"+` argument). No migration is written since the table exists.
- Use `+"`gokub add <feature>`"+` or GOKUB MCP tools for other supported scaffolds, then integrate generated code with existing application wiring.
- Keep `+"`.gokub.yaml`"+` in sync with enabled capabilities.
- Run the repository's tests, `+"`go vet ./...`"+`, and `+"`gokub doctor`"+` before delivery.
- Never edit secrets or commit `+"`.env`"+` files.

`, m.Name, m.Module, m.Framework, m.Database, m.Messaging)
	}
	return fmt.Sprintf(`# AGENTS.md

You are working in a GOKUB-generated Go service.

## Project

- Name: %[1]s
- Module: %[2]s
- HTTP framework: %[3]s
- Database: %[4]s (gorm)
- Messaging: %[5]s

## Layout

- `+"`cmd/%[1]s-service/`"+` service entrypoint and wiring
- `+"`config/`"+` environment configuration (envconfig)
- `+"`internal/<domain>/`"+` model, repository, service, handler, router
- `+"`internal/app/`"+` composition and event contracts
- `+"`pkg/`"+` shared api, database, error, httpserver, middleware, utils

## Commands

`+"```bash"+`
go test ./...
go run ./cmd/%[1]s-service
gokub doctor
gokub score
gokub graph
`+"```"+`

## Workflow Rules

- Orient first with `+"`gokub context`"+` (or the `+"`gokub_context`"+` MCP tool): one compact call returns the framework, database, handler style, and every domain with its route and fields — cheaper than reading the tree.
- Prefer GOKUB commands for generated structure changes.
- Scaffold a domain with real fields, then write only business logic: `+"`gokub add crud <name> --fields \"customer:string,total:float64,paidAt:time,note:string?\"`"+` (or the `+"`gokub_add_crud`"+` MCP tool). Paste the printed wiring snippet into the cmd/*/main.go server setup.
- Adopt an existing table by deriving fields from its schema: `+"`gokub add crud --from-sql schema.sql`"+` (or `+"`--sql \"CREATE TABLE ...\"`"+`).
- Add a non-CRUD endpoint (upsert, aggregate, callback) with `+"`gokub add endpoint <domain> <name> --method POST --path /name`"+`: it scaffolds the handler, a Service method stub, and the route — write only the business logic.
- Use `+"`gokub add <feature>`"+` for capabilities such as auth, redis, kafka, rabbitmq, grpc, cron, email, websocket.
- Use `+"`gokub recipe add <name>`"+` for multi-capability installs.
- Keep `+"`.gokub.yaml`"+` in sync when generated capabilities change.
- Do not hand-edit generated wiring if a GOKUB command can perform the change.
- Run `+"`gokub doctor`"+` after structural changes.
- Run `+"`gokub score`"+` before delivery and review its recommendations.
- Use `+"`gokub graph`"+` to inspect package dependencies before changing boundaries.
- Prefer GOKUB MCP tools for project status, health checks, scoring, dependency graphs, features, and recipes when available.
- Use the relevant skill under `+"`.agents/skills`"+` for project, domain, and verification workflows.
- Never edit secrets or commit `+"`.env`"+` files.
- Never run an unreviewed GOKUB plugin; plugin execution is an explicit trust decision.

`, m.Name, m.Module, m.Framework, m.Database, m.Messaging)
}

func claudeFile(m manifest.Manifest) string {
	if m.Template == "existing" {
		return fmt.Sprintf(`# CLAUDE.md

This existing Go project is initialized for GOKUB-assisted development.

- Read `+"`gokub.init`"+`, `+"`.gokub.yaml`"+`, and the matching skill under `+"`.claude/skills`"+` before working.
- Preserve the existing architecture and use GOKUB commands or MCP tools for supported project changes.
- Integrate generated feature code with the repository's existing application wiring.
- Verify changes with the repository's tests, `+"`go vet ./...`"+`, and `+"`gokub doctor`"+`.

Project: %s
`, m.Name)
	}
	return fmt.Sprintf(`# CLAUDE.md

This repository is a GOKUB-generated Go service.

## Development

`+"```bash"+`
go test ./...
go run ./cmd/%s-service
gokub doctor
gokub score
gokub graph
`+"```"+`

## GOKUB Context

- Read `+"`.gokub.yaml`"+` before adding or removing capabilities.
- Use `+"`gokub help`"+` and `+"`gokub help <command>`"+` for CLI behavior.
- Generate domains with `+"`gokub add crud <name> --fields \"...\"`"+` or the `+"`gokub_add_crud`"+` MCP tool, then write only the business logic. Never hand-write CRUD boilerplate.
- Keep each domain self-contained under `+"`internal/<domain>/`"+` (model, repository, service, handler, router) and shared adapters under `+"`pkg/`"+`.
- Use the GOKUB MCP tools exposed by `+"`gokub mcp serve`"+` for repeatable project changes.
- Load the matching GOKUB skill under `+"`.claude/skills`"+` for detailed workflows.

`, m.Name)
}

func ciFile(goVersion string) string {
	return fmt.Sprintf(`name: ci

on:
  push:
  pull_request:

permissions:
  contents: read

jobs:
  test:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version: "%s.x"
          cache: true
      - run: gofmt -l . | tee /tmp/gofmt.out && test ! -s /tmp/gofmt.out
      - run: go vet ./...
      - run: go test -race -coverprofile=coverage.out ./...
      - run: go build ./...
      - run: go run golang.org/x/vuln/cmd/govulncheck@latest ./...
      # Structure guard: package boundaries, manifest vs go.mod drift, stale
      # manifest entries. It checks structure only; tests above check behavior.
%s      - run: go run github.com/ongyoo/gokub/cmd/gokub@%s graph --check
      - run: go run github.com/ongyoo/gokub/cmd/gokub@%s doctor --strict
`, goVersion, ciPinNote(), ciGokubVersion(), ciGokubVersion())
}

// ciPinNote flags an unpinned GOKUB in the generated workflow so it is not
// mistaken for a pinned one.
func ciPinNote() string {
	if ciGokubVersion() == "latest" {
		return "      # TODO: pin gokub to a release tag (generated by a dev build, so no version was known)\n"
	}
	return ""
}

// ciGokubVersion pins the generated CI to the GOKUB release that wrote it, so
// a new release cannot change a project's CI verdict; dev builds use latest.
func ciGokubVersion() string {
	v := strings.TrimPrefix(gokub.Version, "v")
	if v == "" || v == "0.1.0" || strings.ContainsAny(v, "+-") || strings.Contains(v, "devel") {
		return "latest"
	}
	return "v" + v
}

func ciGoVersion(m manifest.Manifest) string {
	if m.GoVersion == "" {
		return goversion.Recommended
	}
	return m.GoVersion
}

func gitignore() string {
	return `.env
.env.*
!.env.example
dist/
*.log
tmp/
coverage.out
.idea/
.DS_Store
.gokub.yaml*.bak
`
}

func dockerignore() string {
	return `.git
.github
.idea
.vscode
.run
.env*
coverage.out
dist
tmp
*.log
`
}

// FeatureName returns the normalized package/directory name for a resource.
func FeatureName(name string) string { return featureName(name) }

// Pluralize returns the route path segment for a resource name: a trailing "s"
// is kept as-is (already plural) instead of doubled, so "settings" stays
// "settings" rather than "settingss".
func Pluralize(name string) string {
	if strings.HasSuffix(name, "s") {
		return name
	}
	return name + "s"
}

func featureName(name string) string {
	name = strings.ReplaceAll(name, "-", "")
	name = strings.ReplaceAll(name, "_", "")
	return strings.ToLower(name)
}

func exported(name string) string {
	parts := strings.FieldsFunc(name, func(r rune) bool { return r == '-' || r == '_' || r == ' ' })
	for i, part := range parts {
		if part == "" {
			continue
		}
		parts[i] = strings.ToUpper(part[:1]) + strings.ToLower(part[1:])
	}
	if len(parts) == 0 {
		return "Resource"
	}
	return strings.Join(parts, "")
}
