# Project guidance

This repository implements `gsc-mcp`, a read-only Google Search Console MCP
server speaking Streamable HTTP for [Pact](https://forge.alexghr.me/ag/pact).

Prefer code a human can understand on the first read. Keep changes focused.
Every abstraction, dependency, and test should justify the complexity it adds.

## Development

Use the project's devenv environment:

- Run checks with `./shell p-ci`.
- Build the binary into `bin/` with `./shell p-build`.
- Format Nix and Go files with `./shell p-fmt`.

`p-ci` runs every check sequentially, continues after failures, and exits
nonzero if any check fails. `./shell p-ci --report FILE` also writes the
completed results as JSON. Checks are registered in `scripts/ci.sh`.

`p-test` uses Go's test cache. When `CI` is nonempty, it rejects output
containing `SKIP`.

Use Conventional Commits. Do not use scopes. Commit body should be empty.
Commit titles should be concise. Allowed commit types: "feat", "fix" and
"chore". Pull requests should contain a single reviewable commit.

## Implementation and Go style

Follow Pact's Go style:

- Prefer straightforward control flow: ordinary loops, early returns,
  and shallow nesting.
- Use the standard library before adding dependencies. `p-deps` flags new
  modules for review.
- Prefer concrete types. Introduce interfaces for actual consumers or
  multiple implementations, never solely to enable mocking.
- Use concise, meaningful names and explicit error handling. Add error
  context where it helps diagnose a failure; preserve error identity.
- Comments should explain intent, constraints, and non-obvious details.

## Testing

Test observable behavior and external contracts:

- Minimal protocol endpoints (e.g. an `httptest` server for Google Search
  Console responses) are fine; keep handlers to the requests and failures
  the test needs.
- Keep unit tests under `internal/`. Tests under `cmd/` need a concrete
  executable-boundary reason.
- Use `t.TempDir`, `t.Cleanup`, and `t.Context`. Avoid fixed sleeps.
- All retained tests must run in CI; remove tests that cannot run there
  instead of skipping them.

## Project conventions

- Keep implementation packages under `internal/` and executables under
  `cmd/`. Keep `cmd/` thin.
- Hardcode the read-only Google Search Console scope
  (`webmasters.readonly`); do not expose write or destructive tools.
- Authenticate `/mcp` with constant-time bearer token comparison and bind
  to loopback (`127.0.0.1`) by default.
