# gsc-mcp

Read-only Google Search Console MCP server over Streamable HTTP, designed for
[Pact](https://forge.alexghr.me/ag/pact) on `trip`.

## Status

Initial repository and `devenv` scaffolding (Stage 1). The MCP tools, Google
Search Console client, bearer auth, and Nix package are planned for the next
stage.

## Development

Requires Nix. Use the repository's `devenv` wrapper (`./shell`):

```sh
./shell p-ci          # Run all checks (lint, build, test, deps, layout, cmd)
./shell p-build       # Build bin/gsc-mcp
./shell p-test        # Run unit tests
./shell p-lint        # Run formatting check, go vet, staticcheck, and gopls
./shell p-fmt         # Format Go and Nix files
```

The `./shell` wrapper selects the `dev` profile locally and the `ci` profile
when `CI=1` or `CI=true`.
