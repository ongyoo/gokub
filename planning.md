# GOKUB — Roadmap & Planning

> **North-star:** cut the time from *"I want a new endpoint"* to a *running, tested,
> documented endpoint* down to **one command, under 60 seconds**.

## Guiding principles

1. **Ship daily.** Each day produces one tagged, releasable increment.
2. **Highest leverage first.** Do the thing that removes the most manual work per user.
3. **Reuse patterns.** A change should thread through existing template/detection code, not reinvent it.
4. **Deterministic core, AI at the edges** (see architecture below).

---

## Architecture decision: deterministic generation + AI for logic

GOKUB should **not** delegate structural code generation to an LLM. Boilerplate is
the same every time — generating it deterministically is free, instant, reproducible,
offline, and testable. Asking an agent to regenerate a Fiber server or CRUD scaffold
on every run burns tokens re-deriving identical code and invites drift/hallucination.

| Concern | Deterministic (kit) | AI agent |
|---|---|---|
| Tokens per run | **0** | N (costly) |
| Speed | instant | LLM round-trip |
| Reproducible | yes | no (drift) |
| Offline / no API key | yes | no |
| Testable | yes | hard |
| Best for | **structure, wiring, CRUD, migrations, tests, docs** | **business logic, custom adaptation** |

**Token-smart flow:**

```
GOKUB (0 tokens)                      AI agent (tokens only where needed)
├─ domain / wiring / migrations   →   fills business logic in marked blocks
├─ tests / swagger docs               // gokub: implement rule here
└─ MCP tools exposed              ←   agent calls `gokub add crud --fields ...` (free)
```

The agent orchestrates GOKUB for ~90% (structure, free) and writes only the ~10%
custom logic. That is the real token saver — not replacing templates with an LLM.

**Action:** keep building deterministic templates; invest AI effort in the
**MCP tools + agent skill** that teach agents *"use GOKUB for structure, write only logic."*

---

## Week plan (5 working days)

### Day 1 — `add crud --fields` (real domain models) 🔥 [P0]

Today every generated model is a fixed `Name/Price` demo. Real use requires custom
fields, so users hand-edit six files. This is the single biggest lever.

- `gokub add crud order --fields "customer:string,total:float64,status:string,paidAt:time,note:string?"`
  - types: `string,int,int64,float64,bool,time,uuid,json`; suffix `?` = nullable / `omitempty`
  - inline validation: `--fields "email:string:email,age:int:min=0"`
- One **field-spec parser** feeds every template: model tags (gorm/bson/plain),
  request struct + `validate` tags, pgx SQL columns + `Scan`, gorm `AutoMigrate`,
  mongo bson, handler mapping.
- No `--fields` → interactive field builder (ask name/type/required per field).

**Deliverable:** `add crud` produces a domain you can actually use. Root of everything
below (and of the agent flow — the agent calls this).

### Day 2 — Auto-wire + zero-friction add ⚡ [P0]

A generated domain still isn't registered in `main`. Close the loop.

- **Auto-wire:** locate the composition root (`cmd/*/main.go` with `httpserver`) and
  insert `<pkg>.SetRoutes(api.Group("/orders"), <pkg>.NewHandler(...))` idempotently
  (AST-aware or a `// gokub:routes` marker).
- If auto-wire can't be done safely, print the exact snippet + file:line to paste.
- After add, run `go build` and report green/red immediately.
- `gokub add crud order --fields ... --wire` (default on in kit projects).

**Deliverable:** one command → domain + wired + build-checked. ~5 min → ~20 s.

### Day 3 — Real migrations (retire AutoMigrate) ⚙️ [P1]

`AutoMigrate` risks schema drift and is unsafe for production.

- Generate `migrations/0001_<domain>.(up|down).sql` from the Day-1 field spec.
- Support **golang-migrate** (default) and **goose** (auto-detected from an adopted
  project's `go.mod`).
- `make migrate` / `make migrate-down` / `make migrate-new name=x`.
- Keep `service.AutoMigrate` for dev only; production uses migration files.

**Deliverable:** a production-grade DB workflow that matches the user's existing stack.

### Day 4 — Swagger UI + integration tests 📖✅ [P1]

Annotations exist but there's no UI, and only a service unit test ships.

- Wire `swag init` → `docs/` and serve `/swagger` (gin-swagger / fiber-swagger / echo-swagger).
- `make docs`; run it as part of `make dev`.
- Generate a per-framework **handler integration test** (httptest) from the field spec:
  List/Create/Get covering 200/400/404.
- `add crud` emits `handler_test.go` too.

**Deliverable:** every endpoint self-documents and self-tests. The API is visible in a browser instantly.

### Day 5 — Adopted-project polish + hardening + release 🧹🚀 [P1/P2]

- `doctor` / `score` / `graph` run cleanly on adopted projects (fiber-v2 / pgx / goose)
  without false failures.
- `add crud` handles non-kit layouts (e.g. `cmd/api` instead of `cmd/<name>-service`).
- New recipe `crud-api` = add crud + migration + swagger + test in one go.
- Refresh README/docs for the week's features.
- Full matrix test (4 frameworks × 3 databases × field types) + `make verify` + tag release.

**Deliverable:** stable, fully tested, works in any project. One release closes the week.

---

## AI / agent track (interleaved with Day 4–5)

- MCP tool `gokub_add_crud(name, fields)` so agents drive deterministic generation.
- Agent skill: *"scaffold with GOKUB first, then write only the business logic."*
- Mark generated logic seams with `// gokub: implement <X> here` so agents know where to work.

**Result:** a user types a vibe prompt → the agent calls GOKUB (free, instant) for
structure and writes only the custom logic (few tokens) → fast and cheap.

---

## Leverage summary

| Day | What the user gets | Speed / effort gain |
|---|---|---|
| 1 | real model fields | stop editing 6 files by hand |
| 2 | one command: domain + wire + build | ~5 min → ~20 s |
| 3 | migrations matching their stack | production-safe DB changes |
| 4 | auto docs + tests | instant confidence & visibility |
| 5 | works in every project | usable everywhere |

**End state:**
`gokub add crud order --fields "customer:string,total:float64,status:oneof=paid|pending"`
→ domain + wired + migration + swagger + test + build ✅ — one command, < 60 s.

**If time is short:** Day 1 + Day 2 deliver ~80% of the value (real fields + one-command).
Start there.

---

## Backlog (P2/P3, beyond the week)

- gRPC and worker (non-HTTP) templates.
- `doctor`/`score` deeper checks for adopted layouts.
- More recipes (auth-service, event-driven-api).
- Community template marketplace; signed plugin publishing.
- `add crud --soft-delete`, `--audit`, pagination cursors, filtering DSL.
