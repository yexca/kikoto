# Core Boundaries

## Unified Work Identity

A work exists once in the database. Local folders, remote sources, cache files,
and tracked state describe availability for that work; they do not create new
work identities.

The primary identity key is a normalized DLsite-style `primary_code`, such as
the synthetic example `RJ00000000`. A local folder without a catalog code can
be made a custom work with a Kikoto-assigned `KT` code that its folder name
then carries; see [ADR-0005](../decisions/ADR-0005-custom-work-codes.md).

## Metadata Sources

Metadata sources answer:

```text
What is this work?
```

Examples:

- DLsite metadata.
- Manual user overrides.

Metadata belongs in work, metadata snapshot, tag, party, person, credit, and
edition tables.

A code card describes a catalog code on a card where no work does, such as an
OpenList work folder. It is never a work's metadata and never creates a work;
its fields serve only the matching and ordering of the source tab that lists
the code, and never enter tags, people, recommendations, or library search.
A code a Library work describes uses the work's metadata there, as on its
card; see [File Availability](data-model/file-availability.md).

## File Sources

File sources answer:

```text
Where can this work be played, cached, or fetched?
```

Examples:

- Local folders.
- Kikoeru-compatible remote sources, which also describe works through
  their catalog.
- OpenList remote sources, which list the work folders below a configured
  root and describe nothing beyond their files. Their folder index never
  creates a work and never records presence; only a work check does.
- DLTree index sources, which only list which work codes their server has.
  Their mirrors never create a work and never record presence, because the
  source cannot provide the work.
- Cache files.

File availability belongs in source presence and media file location tables.

The independent record library is a separate local-media subsystem. Files below
the configured record root describe record folders and assets, not works or
audio media locations. They never receive a `primary_code` and are not imported
into the unified work model; their per-user playback state lives in record
tables.

## User State

User state is separate from provider metadata and file availability. Listening
marks, favorites, tags, notes, and playback progress should survive source
replacement and metadata refreshes.
