# Docmost internal API

> **Partial document.** Only the operations verified against a real instance are listed here.
> Docmost does not publish this API as a stable contract; verify against the exact release you
> deploy before relying on it. Routes, DTOs and envelopes may change between releases.

## Verified releases

- List page comments: `0.90.0`, `0.96.0`, `0.97.0`, `0.98.1` (source inspection).
- Upload page attachment: `0.98.1` (source inspection and runtime capture).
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

## Upload a page file

- **Method and route:** `POST /api/files/upload`
- **Auth:** authenticated workspace user (`authToken` cookie); the controller is declared
  `@HttpCode(200)`
- **Permission:** the user must be able to edit the page (`pageAccessService.validateCanEdit`).
  The space is derived from the page, never from the request.
- **Side effects:** stores the file, inserts an attachment row, and queues content indexing for
  `.pdf`, `.docx` and `.txt` files
- **Body:** `multipart/form-data` with a `pageId` field and a `file` part

Request parts:

| Part | Required | Notes |
|---|---|---|
| `pageId` | yes | UUID of an existing page in the workspace; must be sent **before** the file |
| `file` | yes | exactly one file; Docmost uses its `filename` and bytes |

`pageId` has to precede the file because the controller reads it from `file.fields`, which is
only populated once the file part starts; a `pageId` sent after the file is ignored and the
request fails with `400 "PageId is required"`.

The bridge never sends `attachmentId`, `templateId`, `type`, `draftId`, `publishId`,
`baseAttachmentId`, `previousAttachmentId` or `expectedCheckpointId`.

Response: the attachment row itself, not wrapped in `{"success":true,"data":...}`, plus an
absolute `url`:

```json
{
  "id": "0192f0c4-0000-7000-8000-000000000005",
  "fileName": "notes.txt",
  "fileExt": ".txt",
  "fileSize": "14",
  "mimeType": "text/plain; charset=utf-8",
  "pageId": "0192f0c4-0000-7000-8000-000000000000",
  "spaceId": "0192f0c4-0000-7000-8000-000000000002",
  "type": "file",
  "creatorId": "0192f0c4-0000-7000-8000-000000000003",
  "workspaceId": "0192f0c4-0000-7000-8000-000000000004",
  "createdAt": "2026-12-06T20:00:00.000Z",
  "updatedAt": "2026-12-06T20:00:00.000Z",
  "url": "https://docs.example.com/api/files/0192f0c4-0000-7000-8000-000000000005/notes.txt"
}
```

Field notes:

- `fileSize` is a PostgreSQL `int8`; depending on the driver it is serialized as a JSON number
  or as a decimal string. The bridge accepts both.
- `url` is absolute: `<workspace hostname>/api/files/<id>/<url-encoded fileName>`.
- `type` is `file` for a plain page attachment (the enum value, not the word "attachment").
- The file name is sanitized, not stored verbatim: `%XX` sequences are decoded, path
  separators and control characters are removed, spaces and `#` become `_`, and the result is
  truncated to 255 characters.
- `fileExt` and `mimeType` come from the original file name's extension, not from the
  `Content-Type` of the multipart part.
- `FILE_UPLOAD_SIZE_LIMIT` defaults to `50mb`; an oversized body returns `413`.

Errors:

- `400 "PageId is required"`: neither `pageId` nor `templateId` was received.
- `400 "Existing attachments cannot be overwritten"`: the request contains `attachmentId`.
- `400 "Invalid attachment type"`: `type` is present and is not a file, cover or diagram type.
- `400 "Error processing file upload."`: any other processing failure after parsing.
- `403`: the account cannot edit the page.
- `404 "Page not found"`: the page does not exist, is deleted, or belongs to another workspace.
- `413`: the file exceeds `FILE_UPLOAD_SIZE_LIMIT`.

Verification: `docmost/docmost:0.98.1`, source inspection of
`apps/server/src/core/attachment/attachment.controller.ts`,
`apps/server/src/core/attachment/services/attachment.service.ts`,
`apps/server/src/core/attachment/attachment.utils.ts`,
`apps/server/src/common/helpers/utils.ts`, `apps/server/src/common/helpers/file.helper.ts` and
`apps/server/src/integrations/environment/environment.service.ts`, plus the runtime capture
below.

### Serving (0.98.1)

Docmost serves only the extensions in its inline list — `jpg`, `png`, `jpeg`, `pdf`, `mp4`,
`mov`, `mp3`, `wav`, `ogg`, `m4a`, `webm` — inline. Every other extension, including HTML and
SVG, is sent by `sendFileResponse` in
`apps/server/src/core/attachment/attachment.controller.ts` with
`Content-Disposition: attachment`, so browsers download it instead of rendering it. HTML and
SVG are allowed for upload by the bridge; the bridge does not control Docmost's response
headers. The bridge's own `GET /bridge/v1/attachments/{id}` response carries its own headers
and CSP.

Verification: source inspection of
`apps/server/src/core/attachment/attachment.constants.ts` and
`apps/server/src/core/attachment/attachment.controller.ts` (`sendFileResponse`);
source-verified, runtime header capture not performed.

### Runtime capture (0.98.1)

Against `docmost/docmost:0.98.1`, PostgreSQL 18 and Redis 8, an authenticated
`POST /api/files/upload` with `pageId` sent before `file` returned `200` and a direct
attachment row (no `{"success":...}` envelope). The observed fields were `id`, `fileName`,
`fileExt`, `fileSize`, `mimeType`, `pageId`, `spaceId`, `type`, `filePath`, `creatorId`,
`workspaceId`, `templateId`, `diagramId`, `diagramType`, `diagramVersion`, `aiChatId`,
`createdAt`, `updatedAt`, `deletedAt` and the absolute `url`. In this capture `fileSize` was
a JSON number (`3`), not a decimal string. Sending `attachmentId` returned `400 "Existing
attachments cannot be overwritten"`; omitting `pageId` returned `400 "PageId is required"`.
The absolute `url` used the configured application URL.

## Other write endpoints

`/update` and `/delete` exist in the verified range but are out of scope for the bridge.
`POST /api/comments/resolve` exists only in `v0.98+`; it is also out of scope.
