<!-- SPDX-FileCopyrightText: 2026 Artefactual Systems Limited -->
<!-- SPDX-License-Identifier: CC-BY-4.0 -->

# Architecture

The API, workflow worker and session worker share one server process, with
separate registrations. MySQL stores application state; Temporal runs durable
workflows. Redis/SSE messages invalidate UI data. They are hints: reconnect and
periodic refresh read the authoritative API state.

## Ingest and failure boundaries

The upload endpoint streams exactly one multipart file into the one S3 bucket,
computing SHA-256 and length before inserting a queued Package.
Ambiguous DB/start outcomes retain recoverable source data; a stable
`create-ocfl-<uuid>` workflow ID prevents duplicate logical ingest. Reconciliation
can start stranded queued rows. Source filenames are validated and are never
trusted filesystem paths.

A Temporal session owns a unique scratch directory. It downloads the original
source through the shared bucketdownload activity, verifies the source digest,
preflights every archive entry, extracts with the pinned archiveextract activity,
and verifies extracted regular-file bytes. It then builds a local OCFL v1 object
through the application-owned `internal/ocfl` interface. Only `internal/ocfl/ocflgo`
imports ocfl-go. The library handles inventories, manifests, sidecars and layout.

The stable inputs are UUID URN, persisted creation time, original source bytes
and policy. The expected root inventory digest is persisted before S3 publication.
The destination uses extension 0004: SHA-256 of the object ID, three 3-character
tuples and the full digest leaf. New content preserves its original logical path
under `vN/content/`. When several logical paths share a new digest, the
lexicographically first path stores the bytes once; the inventory retains all
logical names. Later versions reuse existing manifest paths for unchanged bytes.

Publication compares any existing key against expected bytes. Content and version
metadata precede root inventory/sidecar, and the object declaration is last. A
final complete key/byte comparison precedes MySQL completion. Unexpected keys or
different bytes fail. No attempt deletes an existing destination before retry.
Sequential transfer bounds memory/concurrency. A raw bucket scan can see partial
output: only a finalized database reference makes an object downloadable.

Worker loss starts a new session and downloads/rebuilds again. Local paths are
never sent to another session owner. Retries must reproduce the expected digest.
Cooperative cancellation and identical immutable bytes make delayed attempts
harmless for this create-only pipeline. Version updates use the separate
reservation and conditional-publication boundaries described below. Arbitrary
external writers remain unsupported.

Cleanup runs with bounded disconnected cancellation on its owning session.
Failure is recorded separately as a cleanup warning. A dead pod's emptyDir is
removed by Kubernetes; a lost session whose process survives can leave scratch
for operator cleanup after quiescence. Source archives remain in S3. Partial
remote objects also remain until an explicit, quiescent reset/cleanup.

After failed terminal database writes, reconciliation inspects Temporal, verifies
the same expected v1 with content fixity, and finalizes that reference. It never
creates v2. Missing or invalid output does not complete; storage errors retain a
processing row for retry/operator diagnosis. Canceled executions remain canceled.

## Package updates

All four update intents use one `update-ocfl` workflow and the same activity
pipeline. Exactly one multipart file is streamed to a unique upload prefix with
its size and SHA-256. The selected path is relative to the latest logical state,
not a physical content path. The UI prefixes displayed paths with `content`;
this display root is excluded from API paths. Additions accept new or existing
directories and a new basename; replacements require an existing file and its
original basename. Addition paths are validated component by component before
joining: empty, dot, dot-dot, absolute, backslash, colon, control-character,
invalid UTF-8 and overlong components are rejected. Existing files cannot be
used as directory ancestors, and additions cannot overwrite files or directories.
The API and adapter both enforce this validation. New logical directories are
created with their file; empty directories are not stored. No archive extraction,
file-type filtering, metadata-directory classification or preservation event
generation occurs during an update.

The API verifies the current inventory, streams and validates the complete upload,
then atomically reserves the package by its completed status, version and inventory
digest. It persists the update UUID, kind, path, source evidence, base reference and
creation time. Reservation changes status to queued without creating a new package
row. The workflow ID includes the package and update UUIDs. Ambiguous starts retain
inputs for reconciliation; subsequent submissions with the old version cannot
create another update. Original source identity and size remain unchanged.

`created_at` remains the package creation time. Persisted `updated_at` starts at
that value and advances to the new version's stable creation time only when
publication or verified recovery completes. It is saved with the current version
and inventory reference. Status changes, failed updates, cleanup, identical
replacements and idempotent retries do not advance it. The API exposes both dates
in UTC.

A session downloads the immutable base version's inventory and all retained files,
verifies content digests, and downloads the new file with its SHA-256/size check.
It can reconstruct the base even after an interrupted root-inventory switch.
Every activity retry builds in fresh scratch. The ocfl-go adapter checks the base
inventory and head, stages the change, and creates the next version using stable
persisted time and the same original-content-path policy as ingest. After staging
hashes the uploaded bytes, the adapter compares the complete new and base logical
states. An identical replacement returns the base reference without finalizing
an inventory or creating a version directory. Adding another logical name or
changing a file to bytes stored elsewhere still changes state and creates a
version. Detection runs in the worker; the web upload request remains asynchronous.

The expected inventory digest is persisted before completion. For an unchanged
replacement, it equals the base digest and acts as a durable no-change marker.
The completion activity rechecks that reference under the existing operation
lock, writes no OCFL files and preserves the version and dates. The API derives
`update_unchanged` from the completed operation and pinned base; the view renders
the warning after events or reload. A subsequent reservation clears it while
processing, and a changed update completes normally. Upload sources remain
retained under the existing policy.

Publication and finalization hold the package's MySQL row lock and check its
update UUID. Delayed attempts from older updates cannot mutate a newly reserved
operation. Old version files are byte-checked and never replaced. New version
files precede the root inventory and sidecar, whose replacements use S3 If-Match
against the ETags observed during verification. Conditional writes also reject
stale requests that outlive a lost database connection. Only the recorded base or
expected target root is accepted. A complete key/byte comparison precedes the
transaction's completion reference. External writers and nonconforming S3
providers are not supported.

While queued or processing, the package's existing read/download guards withhold
access to a potentially partial object. A failure before an expected digest is
recorded becomes error. Once publication may have begun, failed attempts retain
processing status, expected evidence and diagnostic text. Reconciliation checks
stopped workflows and can finalize only the exact expected complete object,
including content and base inventory verification. An expected base digest can
recover an unchanged replacement without advancing the version or date; it is
not a valid completion marker for additions. Missing or conflicting evidence
leaves the package unavailable for operator review; it is not automatically deleted
or rolled back. Canceled executions remain canceled. The latest update request is
stored on the package; this is operational recovery data, not a provenance ledger.

## Read and export contracts

The committed inventory digest pins object reads. The adapter verifies the ID,
SHA-512 policy, declaration, root sidecar and each version inventory/sidecar.
Versions are newest first. Version exports resolve logical state through the
content manifest, so reused content is independent of its physical version path.
Their ZIP root and files-listing root are `content`; download filenames end in
`-vN-content.zip`. Full-object exports use `object/` and `-ocfl.zip`.

The file browser and exports share file selection. The existing OCFL adapter's
`Files(version)` resolves logical state; object-scoped bucket listing supplies
physical keys for the full view, including control and extension files absent
from the content manifest. No new OCFL interface method is needed. The files API
checks path safety, file/directory collisions and selected content presence, and
rechecks the pinned inventory before returning. It reads no payload bytes and
does not claim payload fixity. The tree uses Reka UI with controlled expansion
and keyboard navigation, styled with the existing Bootstrap theme. View changes
cancel pending requests and discard stale responses.

The listing's `size` sums stored lengths returned by the same bucket listing,
without extra per-file reads. Version totals count each logical path, including
aliases and content reused from earlier versions. Full totals count each stored
file once, including OCFL metadata, extensions and retained history. These are
file bytes, excluding ZIP overhead and storage-provider replication or allocation.
The immutable `source_size` remains the original uploaded archive's byte count;
the UI labels it Original upload size separately from the browser's view total.

`FileTree` is independent of package loading and download actions. Its controlled
selection exposes a file/directory kind and a relative path, with an empty path
for the root; the ZIP display root is only a label. An action slot lets a caller
use the same tree for other operations. `FileBrowser` owns version selection,
API requests and the explicit Download selected file action. This separates
selection from download activation. The update wizard reuses the same tree with
directory-only or file-only selection, including keyboard activation.

Full exports enumerate the object's physical keys, including all version history
and extensions. Both exports preflight paths/existence, stream ZIP entries from
S3, check each file's digest and recheck the pinned inventory before finishing.
The ZIP central directory is written only on success. A post-header failure
aborts the HTTP response. Request cancellation closes the pipe and S3 readers;
there is no export table, stored ZIP or server export scratch file. Proxy buffering
is disabled. Memory grows with inventory metadata, not content byte size.

The download endpoint's optional `path` selects a single file from that same
resolved view. It never accepts a bucket key directly. Payload digests come from
the inventory; control/extension files absent from the manifest are pinned by
hashing their bytes for the request, as in ZIP exports. Attachments use
`application/octet-stream` and an encoded basename. The stream retains its final
chunk until the digest and committed inventory checks succeed; failures abort
the response. It uses two 32 KiB buffers, closes the source on failure or cancel,
and stores no temporary files. This is digest/reference consistency, not a
historical-authenticity claim.

## Boundaries

The initial migration creates only `information_package`, with immutable source
identity and guarded expected/final inventory references. The update migration
adds an operation ID and persisted JSON request to that table. Temporal has independent
`temporal` and `temporal_visibility` databases. Local reset clears only the
application database and configured nonempty prefix after workers stop and
application workflows terminate.

Application types, API routes, events and UI labels use Package. Ent uses
`PackageRecord` because a schema named Package would conflict with a Go keyword.
Its table annotation and explicit index storage keys retain the existing SQL
names, so this terminology change requires no migration.

Infrastructure and application manifests are separate under `hack/kube/base`.
This supports later endpoint substitution; no remote provisioning, ingress, TLS,
DNS, registry publication or hosted deployment is provided.

Fixity establishes correspondence to reference evidence. It does not establish
who created a record, whether asserted events happened, completeness of historical
records, or production fitness. Trust anchors and verification policy remain
external inputs for later provenance workflows.
