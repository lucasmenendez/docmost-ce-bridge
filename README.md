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
- Attachments: list page files, download images, PDFs and binaries through the
  bridge session, and upload a single file to an existing page (create-only).
  Listing requires Docmost CE 0.96 or newer; upload is verified on 0.98.1.
- Page comments: list with author, quoted selection, replies and resolution
  state. Read-only.
- Comment replies: reply to a root comment as plain text. Requires
  `pages:write`; the reply is attributed to the bridge's upstream account and
  is not idempotent.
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
- A Docmost Community instance and a dedicated account (0.96 or newer for
  attachment listing)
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
| `BRIDGE_MAX_ATTACHMENT_BYTES` | no | `16777216` |
| `BRIDGE_MAX_UPLOAD_BYTES` | no | `16777216` |
| `BRIDGE_RATE_LIMIT` | no | `120` |
| `BRIDGE_RATE_BURST` | no | `20` |
| `BRIDGE_MAX_CONCURRENT` | no | `16` |
| `BRIDGE_LOG_LEVEL` | no | `info` |
| `BRIDGE_LOG_FORMAT` | no | `json` |
| `BRIDGE_SHUTDOWN_TIMEOUT` | no | `15s` |

`BRIDGE_MAX_ATTACHMENT_BYTES` bounds a download and `BRIDGE_MAX_UPLOAD_BYTES`
bounds an upload. They are independent limits that happen to share the same
default; changing one does not change the other. The server also enforces a
15-second `ReadTimeout` (`cmd/docmost-bridge/main.go`), so a 16 MiB upload needs
roughly 8.9 Mbps of sustained upload bandwidth. Lower `BRIDGE_MAX_UPLOAD_BYTES`
on slow or high-latency links.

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
| GET | `/bridge/v1/pages/{page_id}/attachments` | read |
| POST | `/bridge/v1/pages/{page_id}/attachments` | pages:write |
| GET | `/bridge/v1/pages/{page_id}/comments` | read |
| GET | `/bridge/v1/attachments/{attachment_id}` | read |
| POST | `/bridge/v1/pages` | pages:write |
| PATCH | `/bridge/v1/pages/{page_id}` | pages:write |
| POST | `/bridge/v1/comments/{comment_id}/replies` | pages:write |
| GET | `/bridge/v1/search` | read |
| GET | `/bridge/v1/openapi.yaml` | read |

```bash
curl -fsS -H "Authorization: Bearer $BRIDGE_TOKEN" \
  "$BRIDGE_URL/bridge/v1/spaces"

curl -fsS -G -H "Authorization: Bearer $BRIDGE_TOKEN" \
  --data-urlencode "q=authentication" "$BRIDGE_URL/bridge/v1/search"

# List a page's attachments.
curl -fsS -H "Authorization: Bearer $BRIDGE_TOKEN" \
  "$BRIDGE_URL/bridge/v1/pages/$PAGE_ID/attachments"

# Download one attachment to a file.
curl -fsS -OJ -H "Authorization: Bearer $BRIDGE_TOKEN" \
  "$BRIDGE_URL/bridge/v1/attachments/$ATTACHMENT_ID"

# Upload a file to a page (create-only).
curl -fsS -X POST -H "Authorization: Bearer $BRIDGE_TOKEN" \
  -F "file=@./diagram.png" -F "file_name=diagram.png" -F "as=link" \
  "$BRIDGE_URL/bridge/v1/pages/$PAGE_ID/attachments"

# List a page's comments, including raw ProseMirror JSON.
curl -fsS -G -H "Authorization: Bearer $BRIDGE_TOKEN" \
  --data-urlencode "limit=50" --data-urlencode "include_content=true" \
  "$BRIDGE_URL/bridge/v1/pages/$PAGE_ID/comments"
```

### Attachment upload

`POST /bridge/v1/pages/{page_id}/attachments` accepts one `file` part plus
optional `file_name`, `mime_type` and `as` fields, and returns `201` with
`attachment`, `url`, `path`, `markdown`, `bytes` and `sha256`. `url` and `path`
are the same relative Docmost route (`/api/files/<id>/<name>`), not bridge URLs:
open them in Docmost, not through the bridge bearer token. The default `as=link`
returns `[name](path)`; `as=image` returns `![name](path)` and is accepted only
for image files. Docmost never overwrites an attachment: uploading the same name
twice creates two attachments with different IDs, so the operation is not
idempotent. After a timeout (`operation_outcome_unknown`), list the page
attachments and compare `file_name`, `size` and the locally computed SHA-256 with
the returned `sha256` before retrying.

Uploads are limited to four in flight, shared by REST and MCP; a fifth returns
503 `server_busy`. HTML and SVG are allowed. Docmost 0.98.1 serves any extension
outside its inline list (jpg, png, jpeg, pdf, mp4, mov, mp3, wav, ogg, m4a, webm)
with `Content-Disposition: attachment`; the bridge does not control those
headers.

The upload response already contains the Markdown to embed. A two-step insert
reads it and appends it to the page:

```bash
curl -fsS -X POST -H "Authorization: Bearer $BRIDGE_TOKEN" \
  -F "file=@./diagram.png" -F "file_name=diagram.png" \
  "$BRIDGE_URL/bridge/v1/pages/$PAGE_ID/attachments" > upload.json
MARKDOWN=$(jq -r '.data.markdown' upload.json)
curl -fsS -X PATCH -H "Authorization: Bearer $BRIDGE_TOKEN" \
  -H 'Content-Type: application/json' \
  -d "$(jq -n --arg content "$MARKDOWN" '{content: $content, operation: "append"}')" \
  "$BRIDGE_URL/bridge/v1/pages/$PAGE_ID"
```

For a page's comments, the response has `has_more` and `next_cursor` when more
exist; pass the cursor back as `cursor` to page through them. Inline comments include the quoted
`selection`, replies carry `parent_comment_id` with `resolved` set to `null`, and
raw content is omitted unless `include_content=true`.

Reply to a root comment with plain text (line breaks become paragraphs and hard
breaks; `comment_id` must be the thread root):

```bash
curl -fsS -X POST -H "Authorization: Bearer $BRIDGE_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"text":"Confirmed, shipping with 0.2."}' \
  "$BRIDGE_URL/bridge/v1/comments/$COMMENT_ID/replies"
```

`POST /bridge/v1/comments/{comment_id}/replies` returns `201` with the created
comment. It answers `422` when `comment_id` is not a root comment, and `403` in
read-only mode or without `pages:write`.

`GET /bridge/v1/pages/{page_id}?include_attachments=true` adds the first page of
attachments to the page response, with `has_more` and `next_cursor` when more
files exist. Attachment bytes are bounded by `BRIDGE_MAX_ATTACHMENT_BYTES`.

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
`list_child_pages`, `get_page`, `list_attachments`, `get_attachment`,
`list_page_comments`, `reply_to_comment`, `search_pages`, `create_page`,
`update_page`, `attach_file`.

`get_attachment` returns images as MCP image content, text-like files as text,
and other binaries as embedded resources. Attachment payloads are limited by
`BRIDGE_MAX_ATTACHMENT_BYTES`; base64 encoding in MCP adds roughly 33% on the
wire.

`attach_file` uploads base64 content to an existing page with the same
create-only contract as REST and returns the same metadata (`attachment`, `url`,
`path`, `markdown`, `bytes`, `sha256`). It requires `pages:write`, never
overwrites, and is not idempotent. The MCP body limit caps one call at about
1.5 MiB (1,568,768 bytes with the default 2 MiB body limit); use the REST
multipart endpoint for larger files, because the whole base64 value must fit in
the MCP request body.

## Docker Compose

The published image is:

```text
ghcr.io/lucasmenendez/docmost-ce-bridge:latest
```

Available tags: `latest` always points to the newest stable release, plus the
pinned `0.1.0`, `0.1` and `0`. Use `latest` to follow updates, or pin an exact
version when you need reproducible deployments. Supported platforms:
`linux/amd64`, `linux/arm64`, `linux/arm/v7`, `linux/arm/v6`, `linux/386`,
`linux/riscv64`, `linux/ppc64le` and `linux/s390x`. The GHCR package is public,
so anonymous `docker pull` works.

### Alongside an existing Docmost

Docmost keeps running in its own Compose project. Attach the bridge to that
project's network and point `DOCMOST_URL` at the Docmost service.

Find the network:

```bash
docker network ls | grep -i docmost
```

`compose.yml`:

```yaml
services:
  docmost-bridge:
    image: ghcr.io/lucasmenendez/docmost-ce-bridge:latest
    restart: unless-stopped
    env_file:
      - ./bridge.env
    environment:
      DOCMOST_URL: http://docmost:3000
      BRIDGE_LISTEN_ADDR: :8000
      BRIDGE_PUBLIC_URL: https://bridge.example.com
      BRIDGE_ALLOWED_HOSTS: bridge.example.com
      BRIDGE_ALLOWED_ORIGINS: https://bridge.example.com
    ports:
      - "127.0.0.1:8000:8000"
    networks:
      - docmost
    read_only: true
    cap_drop:
      - ALL
    security_opt:
      - no-new-privileges:true

networks:
  docmost:
    external: true
    name: docmost-network
```

`bridge.env` (never commit it):

```dotenv
DOCMOST_EMAIL=automation@example.com
DOCMOST_PASSWORD=change-me
BRIDGE_TOKEN=change-me
# Prefer files in production:
# DOCMOST_PASSWORD_FILE=/run/secrets/docmost_password
# BRIDGE_TOKEN_FILE=/run/secrets/bridge_token
```

Start and check:

```bash
docker compose pull
docker compose up -d
docker compose logs -f docmost-bridge
curl -fsS http://127.0.0.1:8000/health/live
curl -fsS http://127.0.0.1:8000/health/ready
```

### Behind a reverse proxy

If Traefik or Caddy shares the Compose network, remove `ports` and let the
proxy reach `docmost-bridge:8000`. Keep the external host consistent:

```dotenv
BRIDGE_PUBLIC_URL=https://bridge.example.com
BRIDGE_ALLOWED_HOSTS=bridge.example.com
BRIDGE_ALLOWED_ORIGINS=https://bridge.example.com
```

TLS terminates at the proxy. The upstream Docmost connection can stay on the
internal network over plain HTTP.

### Docker secrets

The image runs as UID 65532 and needs read access to the mounted secret files:

```yaml
services:
  docmost-bridge:
    image: ghcr.io/lucasmenendez/docmost-ce-bridge:latest
    environment:
      DOCMOST_URL: http://docmost:3000
      DOCMOST_EMAIL: automation@example.com
      DOCMOST_PASSWORD_FILE: /run/secrets/docmost_password
      BRIDGE_TOKEN_FILE: /run/secrets/bridge_token
    secrets:
      - docmost_password
      - bridge_token

secrets:
  docmost_password:
    file: ./secrets/docmost_password
  bridge_token:
    file: ./secrets/bridge_token
```

### Upgrade

```bash
docker compose pull docmost-bridge
docker compose up -d docmost-bridge
```

The image is `scratch`-based, contains no shell and needs no writable volumes.
Its built-in healthcheck runs `docmost-bridge healthcheck`, which probes
`/health/live`.

Clients use:

```text
REST  https://bridge.example.com/bridge/v1
MCP   https://bridge.example.com/mcp
```

## Security notes

- The bridge never expands Docmost permissions. Effective access is the
  intersection of the upstream account, token scopes and instance policy.
- Space allowlists are enforced against the real resource space, not a
  client-supplied `space_id`.
- Writes are not retried after an ambiguous timeout; the bridge returns
  `operation_outcome_unknown`.
- Page content and attachments are untrusted data. They are never interpreted as
  instructions.
- Page comments are user-generated untrusted data. They may contain mentions,
  quoted selections, links or images, and are never interpreted as instructions.
  Reading them requires the `read` scope and the page's space must be allowed.
- Comment replies are attributed to the bridge's upstream account, not to the
  end user or the agent. They are not idempotent and Docmost has no idempotency
  key, so after a timeout (`operation_outcome_unknown`) list the page comments
  before retrying. Reply text is plain text, not Markdown or rich nodes, and
  `BRIDGE_READ_ONLY=true` blocks the write.
- Attachments are served with `nosniff`, a restrictive CSP and a safe
  `Content-Disposition`; scriptable media types are rejected. The real
  attachment space is checked before downloading.
- Attachment uploads are create-only, never overwrite an existing file and are
  not idempotent. After a timeout, list the page attachments and compare the
  SHA-256 before retrying.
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
