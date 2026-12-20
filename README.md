# gsc-mcp

Read-only Google Search Console MCP server over Streamable HTTP. Originally designed
for [Pact](https://github.com/alexghr/pact) but generic enough to be deployed elsewhere.

## Tools

All tools hardcode the `https://www.googleapis.com/auth/webmasters.readonly`
scope and declare `readOnlyHint: true`. No write or destructive tools are
implemented.

| Tool | GSC API endpoint |
| --- | --- |
| `list_sites` | `GET /webmasters/v3/sites` |
| `get_site` | `GET /webmasters/v3/sites/{siteUrl}` |
| `query_search_analytics` | `POST /webmasters/v3/sites/{siteUrl}/searchAnalytics/query` |
| `list_sitemaps` | `GET /webmasters/v3/sites/{siteUrl}/sitemaps` |
| `get_sitemap` | `GET /webmasters/v3/sites/{siteUrl}/sitemaps/{feedpath}` |
| `inspect_url` | `POST /v1/urlInspection/index:inspect` |

## Endpoints

- `POST /mcp` — Stateless Streamable HTTP MCP endpoint. Requires `Authorization: Bearer <token>` verified with constant-time SHA-256 digest comparison.
- `GET /healthz` — Unauthenticated liveness probe returning `200 OK` (`ok\n`).

## Configuration

CLI flags override environment variables:

| Flag | Environment variable | Default | Description |
| --- | --- | --- | --- |
| `--listen` | `GSC_MCP_LISTEN` | `127.0.0.1:7825` | HTTP listen address |
| `--credentials-file` | `GSC_CREDENTIALS_FILE` | *(required)* | Path to Google credentials JSON (`service_account` or `authorized_user`) |
| `--token-file` | `GSC_MCP_TOKEN_FILE` | *(required unless `GSC_MCP_TOKEN` set)* | Path to bearer token file (re-read per request for rotation) |
| — | `GSC_MCP_TOKEN` | *(alternative to `--token-file`)* | Bearer token from environment (mutually exclusive with `--token-file`) |
| `--base-url` | `GSC_API_BASE_URL` | `https://searchconsole.googleapis.com` | Google Search Console API root URL |

## Google credentials setup

`gsc-mcp` accepts either a **Service Account** JSON key or an **OAuth 2.0 `authorized_user`** JSON file in `--credentials-file` / `GSC_CREDENTIALS_FILE`.

### Option A: Service account

> **Note:** Google Search Console has a known issue where adding newly created `@*.iam.gserviceaccount.com` accounts fails with *"Failed to add user: email not found"* ([thread 1](https://support.google.com/webmasters/thread/429020059/unable-to-add-service-account-email-to-google-search-console?hl=en), [thread 2](https://support.google.com/webmasters/thread/429294699/error-email-not-found-when-adding-a-service-account-to-google-search-console?hl=en)). If you hit this and do not have an older service account to reuse, use Option B instead.

1. In Google Cloud Console, enable the **Google Search Console API**.
2. Create a Service Account and download its JSON key (`"type": "service_account"`).
3. In Google Search Console → **Settings → Users and permissions → Add user**, add the service account email with **Restricted** permission for each property.
4. Store the JSON key in `agenix` and point `services.gsc-mcp.credentialsFile` at it.

### Option B: OAuth 2.0 user login (`gsc-mcp login`) (recommended)

1. In Google Cloud Console, enable the **Google Search Console API**, configure the OAuth consent screen, and create an OAuth 2.0 Client ID of type **Desktop app** (downloading `client_secret_....json`).
   - Note: Google expires refresh tokens after 7 days while an OAuth app is in **Testing** status. Fill in the Branding fields and publish the app to **Production** (no Google verification submission is required for `webmasters.readonly`; you click through the unverified-app prompt once during login) for long-lived credentials.
2. Run the interactive PKCE login helper (works locally or over headless SSH):

```sh
gsc-mcp login --client-file client_secret.json --out gsc-credentials.json
```

Open the printed authorization URL in any browser and approve read-only access. If running locally, the loopback callback finishes automatically; if running over SSH without port forwarding, pass `--no-listener` (or simply paste the final `http://127.0.0.1:.../callback?...` URL from the browser address bar into the terminal).

This writes a mode `0600` `authorized_user` JSON file suitable for `agenix` and `services.gsc-mcp.credentialsFile`.

## Nix package & NixOS module

Flake outputs:

- `packages.<system>.gsc-mcp` / `packages.<system>.default`
- `nixosModules.gsc-mcp` / `nixosModules.default`

Or without flakes:

- Package: `pkgs.callPackage ./nix/package.nix { }`
- Module: `import ./nix/module.nix`

### NixOS module example

```nix
{ config, ... }:
{
  age.secrets.gsc-mcp-credentials.file = ../secrets/gsc-mcp-credentials.age;
  age.secrets.gsc-mcp-token.file = ../secrets/gsc-mcp-token.age;

  services.gsc-mcp = {
    enable = true;
    listenAddress = "127.0.0.1:7825";
    credentialsFile = config.age.secrets.gsc-mcp-credentials.path;
    tokenFile = config.age.secrets.gsc-mcp-token.path;
  };
}
```

Both `credentialsFile` and `tokenFile` are loaded via systemd `LoadCredential` into the service's ephemeral `DynamicUser` sandbox (`ProtectSystem = "strict"`, `ProtectHome = true`, `NoNewPrivileges = true`). Alternatively, secrets can be passed via `services.gsc-mcp.environmentFile`.

### Pact client configuration

```yaml
mcp:
  gsc:
    url: https://gsc-mcp.example.com/mcp # change this
    tokenFile: gsc-mcp-token
    allowedTools:
      - '^list_sites$'
      - '^get_site$'
      - '^query_search_analytics$'
      - '^list_sitemaps$'
      - '^get_sitemap$'
      - '^inspect_url$'
```

## Development

Requires Nix. Use the repository's `devenv` wrapper (`./shell`):

```sh
./shell p-ci          # Run all checks (lint, build, test, deps, layout, cmd)
./shell p-build       # Build bin/gsc-mcp
./shell p-test        # Run unit tests
./shell p-lint        # Run formatting check, go vet, staticcheck, and gopls
./shell p-fmt         # Format Go and Nix files
nix build             # Build the Nix package and run tests in sandbox
```

The `./shell` wrapper selects the `dev` profile locally and the `ci` profile
when `CI=1` or `CI=true`.
