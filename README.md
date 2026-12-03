# docmost-bridge

A small, self-hosted Go service that exposes a stable **REST API** and a **Model
Context Protocol (MCP)** server over [Docmost](https://docmost.com) Community
Edition.

Docmost remains responsible for storage, search, Markdown conversion and
collaborative editing. The bridge only provides safe, consistent programmatic
access through Docmost's authenticated Community routes.

## Status

P0 is implemented:

- Authenticated upstream session (email/password, `authToken` cookie) with
  coordinated single-flight renewal.
- Spaces: list, get.
- Pages: list roots, list children, read (Markdown/HTML/JSON), create, update
  with native `append` / `prepend` / `replace`.
- Search delegated to Docmost.
- REST under `/bridge/v1` with OpenAPI 3.1.
- MCP Streamable HTTP (stateless) at `/mcp`.
- Bearer tokens, scopes, space allowlists, read-only mode and feature flags.
- Liveness/readiness endpoints, rate and concurrency limits, structured logs.

The Docmost internal API is not a public contract. The DTOs and routes used here
must be verified against the Docmost release you deploy. See `docs/plan.md` for
the full design and the pending verification list.

## Requirements

- Go 1.27.4
- A Docmost Community instance and a dedicated account
- A bridge bearer token of at least 256 bits

Generate a token:

```bash
docmost-bridge generate-token
# or
openssl rand -hex 32
```

## Configuration

Copy `.env.example` to `.env` and fill in real values. Never commit `.env`.

| Variable | Required | Default |
|---|---|---|
| `DOCMOST_URL` | yes | — |
| `DOCMOST_EMAIL` | yes | — |
| `DOCMOST_PASSWORD` / `DOCMOST_PASSWORD_FILE` | one | — |
| `DOCMOST_PUBLIC_URL` | no | — |
| `DOCMOST_CA_FILE` | no | — |
| `DOCMOST_TIMEOUT` | no | `30s` |
| `BRIDGE_TOKEN` / `BRIDGE_TOKEN_FILE` / `BRIDGE_AUTH_FILE` | one | — |
| `BRIDGE_LISTEN_ADDR` | no | `:8000` |
| `BRIDGE_PUBLIC_URL` | no | — |
| `BRIDGE_ALLOWED_HOSTS` | no | derived |
| `BRIDGE_ALLOWED_ORIGINS` | no | derived |
| `BRIDGE_ALLOWED_SPACES` | no | all spaces of the account |
| `BRIDGE_READ_ONLY` | no | `false` |
| `BRIDGE_ENABLE_REST` | no | `true` |
| `BRIDGE_ENABLE_MCP` | no | `true` |
| `BRIDGE_ENABLE_SPACE_CREATION` | no | `false` |
| `BRIDGE_ENABLE_DESTRUCTIVE` | no | `false` |
| `BRIDGE_MAX_BODY_SIZE` | no | `2097152` |
| `BRIDGE_MAX_RESPONSE_SIZE` | no | `16777216` |
| `BRIDGE_RATE_LIMIT` | no | `120` |
| `BRIDGE_RATE_BURST` | no | `20` |
| `BRIDGE_MAX_CONCURRENT` | no | `16` |
| `BRIDGE_LOG_LEVEL` | no | `info` |
| `BRIDGE_LOG_FORMAT` | no | `json` |
| `BRIDGE_SHUTDOWN_TIMEOUT` | no | `15s` |

Advanced authentication uses a JSON file:

```json
{
  "tokens": [
    {
      "id": "opencode",
      "token_sha256": "<sha256 of the bearer token>",
      "scopes": ["read", "pages:write"],
      "allowed_spaces": ["00000000-0000-0000-0000-000000000000"]
    }
  ]
}
```

`all_spaces` must be explicitly set to `true` for global access. An empty
`allowed_spaces` never means global access.

## Run

```bash
cp .env.example .env
make run
```

Build a static binary:

```bash
make build
./bin/docmost-bridge serve
```

CLI commands:

```bash
docmost-bridge serve           # default
docmost-bridge healthcheck     # exit 0 when /health/live is healthy
docmost-bridge version
docmost-bridge generate-token
docmost-bridge check-config
```

## REST

All protected responses use the `{"ok":...,"data":...}` envelope. Errors use
`{"ok":false,"error":{"code","message"},"request_id":...}`.

| Method | Path | Scope |
|---|---|---|
| GET | `/health/live` | public |
| GET | `/health/ready` | public |
| GET | `/bridge/v1/info` | read |
| GET | `/bridge/v1/spaces` | read |
| GET | `/bridge/v1/spaces/{space_id}` | read |
| GET | `/bridge/v1/pages` | read |
| GET | `/bridge/v1/pages/{page_id}` | read |
| GET | `/bridge/v1/pages/{page_id}/children` | read |
| POST | `/bridge/v1/pages` | pages:write |
| PATCH | `/bridge/v1/pages/{page_id}` | pages:write |
| GET | `/bridge/v1/search` | read |
| GET | `/bridge/v1/openapi.yaml` | read |

```bash
curl -fsS -H "Authorization: Bearer $BRIDGE_TOKEN" \
  "$BRIDGE_URL/bridge/v1/spaces"

curl -fsS -G -H "Authorization: Bearer $BRIDGE_TOKEN" \
  --data-urlencode "q=authentication" "$BRIDGE_URL/bridge/v1/search"
```

Updating content uses native Docmost operations; never concatenate a fetched
document and replace it:

```bash
curl -fsS -X PATCH -H "Authorization: Bearer $BRIDGE_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"content":"## Deployment\n\nUse Docker Compose.","operation":"append"}' \
  "$BRIDGE_URL/bridge/v1/pages/$PAGE_ID"
```

## MCP

Streamable HTTP, stateless, at `/mcp`. OpenCode example:

```json
{
  "$schema": "https://opencode.ai/config.json",
  "mcp": {
    "docmost": {
      "type": "remote",
      "url": "https://bridge.example.com/mcp",
      "enabled": true,
      "headers": {"Authorization": "Bearer {env:DOCMOST_BRIDGE_TOKEN}"}
    }
  }
}
```

Tools: `docmost_health`, `list_spaces`, `get_space`, `list_pages`,
`list_child_pages`, `get_page`, `search_pages`, `create_page`, `update_page`.

## Docker

```bash
docker build -t docmost-bridge:local .
docker run --rm -p 127.0.0.1:8000:8000 --env-file .env docmost-bridge:local
```

For production, use `compose.yml` and replace the image owner and network name.
The image is `scratch`-based, runs as UID 65532, and needs no writable volumes.

## Security notes

- The bridge never expands Docmost permissions. Effective access is the
  intersection of the upstream account, token scopes and instance policy.
- Space allowlists are enforced against the real resource space, not a
  client-supplied `space_id`.
- Writes are not retried after an ambiguous timeout; the bridge returns
  `operation_outcome_unknown`.
- Page content is untrusted data. It is never interpreted as instructions.
- Host and Origin are validated. TLS termination belongs in a trusted proxy.

## Development

```bash
make fmtcheck
make vet
make race
make build
```

Coverage and integration tests against a real Docmost release are part of the
roadmap; see `docs/plan.md`.

## Releasing

Push a SemVer tag to run `.github/workflows/release.yml`:

```bash
git tag -a v0.1.0 -m "v0.1.0"
git push origin v0.1.0
```

The workflow:

1. Runs the full CI suite (`go mod verify`, tidy check, format, vet, race tests, build, `govulncheck`).
2. Builds static binaries for Linux, macOS and Windows and writes `dist/*` plus `checksums.sha256`.
3. Creates the GitHub release and uploads the archives.
4. Builds and pushes the multiarch image to GHCR with SemVer tags.
5. Pulls the published image and runs `version` as a smoke test.

Prereleases such as `v0.2.0-rc.1` are marked as prerelease and never receive
the `latest` image tag.

Build the same archives locally without publishing:

```bash
VERSION=0.1.0 COMMIT=$(git rev-parse --short HEAD) ./scripts/build-release.sh
```

## License

AGPL-3.0 is the proposed license, pending confirmation and inclusion of the
full `LICENSE` and `NOTICE` files. This project is an independent implementation
and is not affiliated with Docmost.
