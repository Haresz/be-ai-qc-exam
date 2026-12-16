# ai-qc-exam backend

Go API for a teacher-facing exam grading assistant. It uses Supabase Postgres,
Supabase Auth (JWKS/ES256 by default), and Gemini in later phases.

## Setup

```sh
cp .env.example .env
# fill in the required values
make env-check
make run
```

`.env` is loaded automatically and never overrides variables already present in
the shell. If `make` is unavailable, use `go run ./cmd/env-check` and
`go run ./cmd/api`.

## Configuration

- **Phase 1:** `DATABASE_URL`, `SUPABASE_URL`, `ALLOWED_ORIGIN`, and
  exactly one of `SUPABASE_JWKS_URL` or `SUPABASE_JWT_SECRET`.
- **Phase 2:** adds the required `SUPABASE_SECRET_KEY` for server-side
  Storage/admin calls. It is sent only in the `apikey` header.
- **Phase 3:** adds required `GEMINI_API_KEY` and `GEMINI_MODEL`.
- **Phase 4:** the answer-key flow uses the Phase 2 and Phase 3 values.
- **Phase 5 (current):** the student-submission flow uses the same values;
  there are no additional environment variables.
- **Phase 6 (current):** hardening uses the same values as Phase 5. Permanent
  exam deletion removes DB rows and Storage objects. Upload/extract endpoints
  are per-teacher in-process rate-limited.

Optional defaults: `PORT=8080`, `LOG_LEVEL=info`, `GEMINI_THINKING_LEVEL=low`,
`AI_CONCURRENCY=2`, `RATE_LIMIT_UPLOADS_PER_MINUTE=60`,
`RATE_LIMIT_JOBS_PER_MINUTE=30`. `SUPABASE_PUBLISHABLE_KEY` is optional and
unused by the backend.

JWKS is the documented auth mode and verifies `ES256` tokens with audience
`authenticated`. HS256 is supported as an alternative when both `SUPABASE_URL`
and `SUPABASE_JWT_SECRET` are set. Never expose `SUPABASE_SECRET_KEY`,
`SUPABASE_JWT_SECRET`, or the value of `DATABASE_URL`.

## AI layer

`internal/ai` implements the Gemini-backed `ai.Client` for answer-key
extraction, submission extraction, and essay grading. It validates structured
output, retries only transient failures, caps concurrency, and keeps SDK types
out of services. Prompts and JSON schemas are embedded from
`internal/ai/prompts` and `internal/ai/schemas`; `ai.PromptVersion` identifies
the set.

The answer-key worker runs inside the API process. It claims queued jobs with
`FOR UPDATE SKIP LOCKED`, downloads private images from Supabase Storage, runs
extraction twice, and forces any disagreeing question to `ambiguous`. The API
exposes signed upload, extract (`202`), get, and confirm endpoints; confirmation
sets the exam to `key_confirmed` and is the only state grading may use.

The submission worker uses the same in-process claim loop for student answer
sheets. It downloads sheet images, extracts answers, grades essays, and applies
deterministic scoring against the confirmed key. The API exposes submission
upload, create (idempotent by `upload_id`), list, get, student update, finalize,
and retry endpoints. Raw AI output stays in `extracted`/`ai_result`; teacher
edits are stored only in `final_result`.

```sh
go test ./internal/ai
GEMINI_API_KEY=... GEMINI_MODEL=... go test -tags live ./internal/ai
```

Images are sent inline as base64. JPEG, PNG, and WEBP are accepted; empty or
oversized image sets return `payload_too_large`/`unreadable_image` until the
Files API is wired in. The live smoke test is opt-in, text-only, and uses no
student data.

The API uses pgx `QueryExecModeExec` (unnamed statements), so it works with the
Supabase shared pooler in transaction mode on port `6543` without adding
`default_query_exec_mode` to the connection string. Direct and session
connections on port `5432` remain supported.

## Development

```sh
make fmt
make vet
make lint
make test
CGO_ENABLED=1 CC="$HOME/.local/zig/zig cc" CXX="$HOME/.local/zig/zig c++" go test -race -count=1 ./...
make sqlc-check
go test ./e2e -run TestOpenAPISpecValid
```

API contract: [`openapi.yaml`](openapi.yaml). OpenAPI is validated in e2e
tests (`TestOpenAPISpecValid`, and the live contract test when a DB is
available). Schema migrations live in
[`supabase/migrations`](supabase/migrations).

End-to-end tests run against a real Postgres. Set `TEST_DATABASE_URL` to reuse
an existing database, or let the test harness start one with Docker. Set
`REQUIRE_E2E=1` to fail instead of skip when no database is available.

## Docker (optional)

```sh
docker build -t ai-qc-exam-api .
docker run --rm -p 8080:8080 --env-file .env ai-qc-exam-api
```
