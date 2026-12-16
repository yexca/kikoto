# Work Index API

The contract between a DLTree index server and Kikoto's DLTree source. This
page is the authoritative version: a server implements it, and Kikoto's client
(`internal/dltree`) reads exactly this. The transport rules Kikoto applies to
every request are in
[Outbound Requests](outbound-requests.md); what Kikoto does with
the mirror is in [DLTree Discovery](dltree-discovery.md).

A work index only lists which work codes a server has, with a few display
fields. It has no files, download links, covers, ratings, or catalog, and
Kikoto never asks it for any.

## Requests

Every resource sits below `{base}/work-index/v1/`, where `{base}` is the
address the administrator saved. An address saved with `/work-index/v1` at its
end names the same server. Requests and answers are JSON. A server that needs
a token reads it from `Authorization: Bearer <token>`; Kikoto sends no header
when the source has no token.

| Request | Answer |
| --- | --- |
| `GET /health` | The server's state (see [Health](#health)). |
| `GET /entries?limit=&since=&cursor=` | One page of a snapshot or of the changes after a revision (see [Entries](#entries)). |
| `POST /lookup` with `{"codes": [...]}` | The asked codes the server lists now (see [Lookup](#lookup)). |

### Health

```json
{
  "api": "work-index",
  "version": 1,
  "revision": 42,
  "entryCount": 80000,
  "updatedAt": "2026-01-01T00:00:00Z",
  "serverName": "Example Index",
  "fields": ["voiceActors", "saleDate", "workType", "listedRevision"]
}
```

`revision` is a non-negative number that grows whenever the listing changes.
`updatedAt` and `serverName` are optional. `fields` names the optional entry
fields the server sends (see [Optional Fields](#optional-fields)); a server
that sends none omits it or sends `[]`. Kikoto refuses a server whose `api` or
`version` differ, whose revision is negative, or whose health answers 404 or
something other than JSON, such as a web page.

### Entries

`limit` is the page size; Kikoto asks for 1,000. Without `since` the listing is
a snapshot: every code the server lists at its current revision, without
tombstones. With `since` it is the changes after that revision: every entry
whose `changedRevision` is above it, tombstones included.

```json
{
  "revision": 42,
  "entries": [
    {
      "code": "RJ00000001",
      "title": "Example Work",
      "circle": "Example Circle",
      "sizeBytes": 123456789,
      "changedRevision": 41,
      "deleted": false
    }
  ],
  "nextCursor": "42:1000"
}
```

`nextCursor` is null on the last page. A cursor belongs to the revision it was
issued at: a server whose revision moved since answers `409` with
`revision_changed`, and Kikoto reads the listing again from its first page, at
most three times. A server that can no longer answer the changes after `since`,
such as one that pruned its history, answers `410` with `since_expired`, and
Kikoto reads a snapshot instead.

### Lookup

`codes` holds 1 to 200 codes. The answer names each asked code once, in
`found` as an entry or in `missing`:

```json
{ "revision": 42, "found": [{ "code": "RJ00000001", "changedRevision": 41 }], "missing": ["RJ00000002"] }
```

### Entry

| Field | Type | Meaning |
| --- | --- | --- |
| `code` | string | The work code. Kikoto normalizes it as a catalog code and skips, and counts, an entry whose code is not one. |
| `title` | string or null | Display title. |
| `circle` | string or null | Display circle, as one text. |
| `sizeBytes` | number or null | Total size of the work's files. |
| `changedRevision` | number | The revision at which any field of the entry, or its deletion, last changed. |
| `deleted` | boolean | A tombstone; only in a change listing. |

Kikoto keeps at most 512 characters of each text.

### Optional Fields

A server sends an optional field on every entry, of `/entries` and `/lookup`,
once it declares it in the health's `fields`; a field it does not declare is
absent or null. A change of an optional field's value moves the entry's
`changedRevision` like any other field, so a change listing carries it.

| Field | Type | Meaning | Kikoto keeps |
| --- | --- | --- | --- |
| `voiceActors` | string array | The credited voice actors, in credit order. | Each name trimmed and clipped; blank and repeated names dropped; at most 32. |
| `saleDate` | string or null | The sale date as `YYYY-MM-DD`; null when the server cannot parse one. | Only a valid `YYYY-MM-DD` date. |
| `workType` | string or null | The work's type as the server names it. | The text, clipped. |
| `listedRevision` | number or null | The revision at which the server first listed the code. | A non-negative value. |

Kikoto ignores field names it does not read. It records the fields a server
declared at its last sync; when they differ at the next sync, it reads a
snapshot rather than the changes, so every listed code carries the fields the
server now sends and none keeps one the server stopped sending. A server that
declares no fields is read exactly as the fields above did not exist.

### Errors

A non-2xx answer carries
`{"error": {"code": "<code>", "message": "<text>"}}`. Kikoto acts on
`revision_changed` and `since_expired` as above, records the status and code
of any other error as the sync's failure, and never keeps the message.
