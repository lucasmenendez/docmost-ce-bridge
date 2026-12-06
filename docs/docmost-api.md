# Docmost internal API

> **Partial document.** Only the operations verified against a real instance are listed here.
> Docmost does not publish this API as a stable contract; verify against the exact release you
> deploy before relying on it. Routes, DTOs and envelopes may change between releases.

## Verified releases

- List page comments: `0.90.0`, `0.96.0`, `0.97.0`, `0.98.1` (source inspection).
- Runtime capture: `docmost/docmost:0.98.1`, PostgreSQL 18, Redis 8.

## List page comments

- **Method and route:** `POST /api/comments`
- **Auth:** authenticated workspace user (`authToken` cookie)
- **Permission:** the user must be able to view the page (`validateCanView`). No edit
  permission is required. `allowViewerComments` only affects writing as a viewer.
- **Side effects:** none.
- **Pagination:** cursor; `limit` 1–100 (upstream default 20), ordered by `id` ascending.

Request:

```json
{
  "pageId": "0192f0c4-0000-7000-8000-000000000000",
  "limit": 50,
  "cursor": "<opaque cursor from meta.nextCursor>"
}
```

Response (the application wraps it in `{"success":true,"status":200,"data":...}`; this document
shows the unwrapped payload):

```json
{
  "items": [
    {
      "id": "0192f0c4-0000-7000-8000-000000000001",
      "pageId": "0192f0c4-0000-7000-8000-000000000000",
      "spaceId": "0192f0c4-0000-7000-8000-000000000002",
      "parentCommentId": null,
      "type": "inline",
      "content": {"type": "doc", "content": []},
      "selection": "Authentication",
      "creatorId": "0192f0c4-0000-7000-8000-000000000003",
      "creator": {"id": "0192f0c4-0000-7000-8000-000000000003", "name": "Ada", "avatarUrl": null},
      "resolvedAt": null,
      "resolvedById": null,
      "resolvedBy": null,
      "createdAt": "2026-12-06T20:00:00.000Z",
      "editedAt": null,
      "updatedAt": "2026-12-06T20:00:00.000Z",
      "deletedAt": null,
      "lastEditedById": null,
      "workspaceId": "0192f0c4-0000-7000-8000-000000000004"
    }
  ],
  "meta": {
    "limit": 50,
    "hasNextPage": false,
    "hasPrevPage": false,
    "nextCursor": null,
    "prevCursor": null
  }
}
```

Field notes:

- `content` is a ProseMirror/Tiptap JSON object. It is not Markdown.
- `selection` is the quoted inline text (upstream truncates it to 250 characters on create).
- `parentCommentId` marks a reply. Replies are one level deep and have no resolution state of
  their own; `resolvedAt`/`resolvedBy` belong to the root comment.
- `type` is `inline` or `page`; the create endpoint defaults to `page`.
- `creator`/`resolvedBy` may be `null` if the user no longer exists.
- The exact inline position lives in the collaborative Yjs document, not in this table. Only
  `selection` can be recovered from this API.

Errors:

- `403`: the user cannot view the page.
- `404`: the page does not exist, belongs to another workspace, or is deleted.
- `400/422`: invalid cursor or payload.

## Get one comment

- **Method and route:** `POST /api/comments/info`
- **Auth:** authenticated workspace user (`authToken` cookie)
- **Permission:** the user must be able to view the comment's page (`validateCanView`)
- **Side effects:** none

Request:

```json
{"commentId": "0192f0c4-0000-7000-8000-000000000001"}
```

Response (unwrapped from `{"success":true,"status":200,"data":...}`):

```json
{
  "id": "0192f0c4-0000-7000-8000-000000000001",
  "pageId": "0192f0c4-0000-7000-8000-000000000000",
  "spaceId": "0192f0c4-0000-7000-8000-000000000002",
  "parentCommentId": null,
  "type": "page",
  "content": {"type": "doc", "content": []},
  "selection": null,
  "creator": {"id": "0192f0c4-0000-7000-8000-000000000003", "name": "Ada", "avatarUrl": null},
  "resolvedAt": null,
  "resolvedBy": null,
  "createdAt": "2026-12-06T20:00:00.000Z",
  "editedAt": null
}
```

A missing comment returns `404`.

## Create a comment or reply

- **Method and route:** `POST /api/comments/create`
- **Auth:** authenticated workspace user (`authToken` cookie)
- **Permission:** `validateCanComment` (editors, or viewers when the space enables
  `allowViewerComments`)
- **Side effects:** creates the comment, notifies watchers and mentioned users, and emits a
  realtime event
- **Author:** the authenticated upstream account, not the end user or the agent

Request:

```json
{
  "pageId": "0192f0c4-0000-7000-8000-000000000000",
  "parentCommentId": "0192f0c4-0000-7000-8000-000000000001",
  "type": "page",
  "content": "{\"type\":\"doc\",\"content\":[{\"type\":\"paragraph\",\"content\":[{\"type\":\"text\",\"text\":\"Hello\"}]}]}"
}
```

Field notes:

- `content` is a ProseMirror document as a JSON **string**, not an object. The DTO uses
  `@IsJSON` and the service calls `JSON.parse`.
- `type` is optional and defaults to `page`.
- `parentCommentId` is optional. It must reference a **root** comment on the same page;
  replies are one level deep and `You cannot reply to a reply` is returned with `400`.
- There is no idempotency key: every accepted request creates a new comment, so a retried
  call duplicates the reply.
- For inline comments the create accepts `selection` and an optional `yjsSelection`. Without
  `yjsSelection` the comment is stored but the editor cannot anchor the inline highlight.
- The response is the created comment, including `creator` and `resolvedBy`.

Errors:

- `400/422`: invalid payload, parent from another page, or a parent that is a reply.
- `403`: the user cannot comment on this page.
- `404`: the page or parent comment does not exist.

## Other write endpoints

`/update` and `/delete` exist in the verified range but are out of scope for the bridge.
`POST /api/comments/resolve` exists only in `v0.98+`; it is also out of scope.
