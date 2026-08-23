---
name: gokub-add-domain
description: Add or extend a business domain in a GOKUB Go service. Scaffold the CRUD skeleton with GOKUB (never hand-write boilerplate), then add only the business logic. Use when creating CRUD resources, API modules, endpoints, repository methods, handlers, routes, or a new service-owned domain.
---

# Add A GOKUB Domain

Scaffold with GOKUB first, write only the logic. Generating a model, repository,
service, handler, router, test, and migration by hand wastes effort and drifts
from the project's conventions. GOKUB does that deterministically for the project's
detected framework and database; your job is the business rules on top.

## Process

1. Read `gokub.init`, `.gokub.yaml`, and the nearest existing domain package to
   learn the framework, database, and conventions.
2. **Scaffold the domain with GOKUB, giving the real fields up front:**
   - MCP: call `gokub_add_crud` with `name` and a `fields` spec.
   - CLI: `gokub add crud <name> --fields "<spec>"`.
   - Field spec: `name:type[:validate],...` — types `string,int,int64,float64,bool,time,uuid,json`;
     suffix `?` makes a field optional; a third segment is a go-playground/validator
     rule (`email`, `min=2`, `oneof=paid pending`, ...).
   - Belongs-to foreign key: `name:belongsTo=<table>` (alias `ref=<table>`) generates a
     `<name>_id` column that REFERENCES `<table>(id)` (indexed; skipped for MongoDB).
   - Add `--auth` (CLI) or `auth: true` (`gokub_add_crud` MCP tool) to guard the routes
     with a JWT bearer `RequireAuth` middleware; the printed wiring snippet includes it.
   - Add `--seed` (CLI) or `seed: true` (MCP) to generate a deterministic sample-data
     `Seed` helper and a `cmd/seed-<name>` runner (`go run ./cmd/seed-<name> -n 50`).
   - Example: `customer:belongsTo=customers,total:float64,status:string:oneof=paid pending,paidAt:time,note:string?`
   This generates model, request DTO (with validation), repository (matching gorm /
   pgx / mongo), service, handler (with swagger docs), router, an httptest, and a
   SQL migration — and returns the wiring snippet.
   - **Adopting an existing table?** Derive the fields from its schema instead of
     retyping them: `gokub add crud --from-sql schema.sql` (or `--sql "CREATE TABLE ..."`),
     or the `gokub_add_crud` MCP tool with a `sql` argument. `id`/`created_at`/
     `updated_at` are ignored and no migration is written (the table already exists).
     The resource name is derived from the table name when omitted.
3. **Wiring is automatic:** GOKUB inserts the domain's `Register` call and import
   into `cmd/*/main.go` at the `// gokub:register` marker. Only if the tool reports
   it could not wire (a hand-edited main without the marker) paste the returned
   snippet into the composition root where `deps` is built.
4. **Now add only what GOKUB cannot infer** — the business behavior: extra service
   methods, domain rules, validation beyond field tags, events, and non-CRUD routes.
   Keep HTTP/SQL/SDK types out of domain and repository interfaces.
5. For related resources or JSON contracts, use `gokub add model <name> --from <file.json>`
   (or inline `--json '{...}'`) to derive typed structs.

Only when GOKUB's scaffold genuinely does not fit (an unusual layout or a non-CRUD
module) create the package by hand, following the repository's existing structure.

## Microservices

- Keep domain state owned by one service.
- Put stable cross-service payloads in `pkg/contracts`, not shared business services.
- Add timeout, cancellation, retry, and idempotency for remote operations.
- Use an outbox when a state change and its event publication must be atomic.

## Completion

Run `gofmt`, `go test ./...`, `go test -race ./...`, `go vet ./...`, and
`gokub doctor`. The generated migration lives in `migrations/`; apply it with
`make migrate`. Confirm `gokub status` reflects the added domain.
