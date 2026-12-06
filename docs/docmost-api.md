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

## Write endpoints (not implemented by the bridge)

`POST /api/comments/create`, `/info`, `/update`, `/delete` exist in the verified range;
`POST /api/comments/resolve` exists only in `v0.98+`. They are out of scope for the bridge's
read-only phase. Note that `create` expects `content` as a JSON **string**.
