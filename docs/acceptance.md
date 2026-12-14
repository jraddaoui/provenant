<!-- SPDX-FileCopyrightText: 2026 Artefactual Systems Limited -->
<!-- SPDX-License-Identifier: CC-BY-4.0 -->

# Acceptance and reproducible checks

The local prototype acceptance baseline includes updates through 2026-12-11. These checks cover the
implemented policy and disposable stack; they do not establish production
readiness, archive authenticity or historical truth. Remote CI is a later
human-controlled gate and has not run for this uncommitted implementation.

## Tested dependency policy

| Component | Version / policy |
| --- | --- |
| Go | 1.27.4; native CGO-disabled server build |
| ocfl-go | 0.13.0, isolated behind `internal/ocfl/ocflgo` |
| temporal-activities | `v0.0.0-20260824175558-e5c91dc26e57` |
| archives | 0.1.5 |
| OCFL | 1.1, SHA-512, UUID URN, extension 0004 defaults |
| Independent validator | rocfl 1.7.0, content fixity enabled |
| Goa / Ent / OpenAPI generator | 3.30.0 / 0.14.6 / 7.24.0 |
| Temporal SDK / server | 1.48.0 / 1.31.0 |
| MySQL / SeaweedFS | 8.4.8 / 4.38 |
| UI | Node 26, Vue 3.5; exact dependency graph in package-lock.json |
| File tree | Reka UI 2.12.0; controlled expansion with Bootstrap styling |

## Acceptance coverage

| Area | Evidence and observed result |
| --- | --- |
| Format and source fidelity | `TestLiveFormatsStorageAndDownloads`: 18 archive/compressor/alias cases completed; original S3 archive bytes, extracted logical paths/bytes and downloads matched. Hidden, empty, nested, non-ASCII, wrapper and duplicate-content cases included. |
| Rejection | Extraction tests reject traversal, absolute/backslash paths, duplicate entries, file/directory conflicts, symlinks, hardlinks, devices/FIFOs and bare compressed files. Corrupt/unsupported, encrypted 7z/RAR and missing multipart RAR volumes failed visibly. |
| Independent OCFL validation | rocfl validated stored and full-export objects for every live format, both versions of the independent fixture, and rehydrated Storage Root/layout metadata. Content checks were enabled. |
| Version semantics | `TestVersionAndFullDownloads` and `TestLiveMultiVersion`: v2 reuses unchanged v1 bytes, renames content, replaces changed bytes and excludes deleted names. Versions are newest first; malformed/missing selectors fail. |
| Version ZIP roots (2026-12-14) | Version ZIPs and listing roots use `content`; attachment names end in `-vN-content.zip`. Download/listing regressions and live v1-v7 ZIP/listing/byte parity passed. A native browser Version 2 download saved five entries under `content/`, including the expected nested file. Full exports retain `object/`; individual downloads keep their paths and bytes. Go/race/lint/vet/workflow/build, generation, REUSE, UI checks and the local Tilt rebuild passed. |
| Publication failures | Memory/S3 tests cover partial transfer, writer-close failure, cancellation, resume/repeat, unexpected keys, conflicting bytes and a delayed earlier write completing after the later attempt. |
| Export failures | S3 read failure closes the body and does not finish a ZIP central directory. Disconnect/cancellation, pinned-inventory mutation and unfinished-object tests fail rather than emit a misleading successful export. No export ZIPs/reports are retained in storage. |
| Worker recovery | `hack/recovery` killed the owning pod separately during extraction, OCFL creation and S3 publication. Each resumed from source, finalized one v1, and streamed an exact 192 MiB snapshot of 1,536 files. |
| Durable status | Upload tests cover compensation and ambiguous starts. Workflow/reconciliation tests cover unavailable source, terminal DB failure, missing publication evidence and cleanup warnings. DB recovery finalizes the same verified v1 only. |
| Restart/events | Real pod replacement recovered work. With Redis stopped, API ingest completed and the open browser list refreshed. A package completed while the browser was offline and appeared after reconnect. |
| Browser | Actual upload/progress/detail navigation, native full/v1/v2 downloads, version ordering, arrow/Escape focus, light/dark and 375px layout, single-file restriction, pagination and no downloads outside details passed. Browser-saved ZIPs were unpacked and checked; full ZIP passed rocfl. |
| File browser (2026-12-11) | HTTP tests compare full/v1/v2 listings with ZIP paths, include extension files, isolate sibling objects, and reject unfinished objects, missing content, changed inventories and invalid/unknown versions. UI tests cover scope switching, nested expansion/collapse, keyboard expansion, retries and stale responses. Live SeaweedFS listings matched 12 full-object, 4 v1 and 3 v2 export entries. Browser version selection, expand/collapse, keyboard expansion, both themes and 375px layout passed; no horizontal overflow. Go/race/lint/vet/workflow/build/generation/REUSE and all 45 UI tests/checks passed; Tilt rebuilt healthy. |
| Scratch/reset | Worker scratch was empty after ordinary success/failure. Killed-pod emptyDir scratch was discarded. Real reset cleared application rows/prefix while preserving an unrelated key, 45 Temporal tables, both namespaces and existing execution records. |
| Individual downloads | HTTP tests cover logical reuse/rename/deletion, full physical/control/extension files, empty files, special filenames, unsafe paths and directory rejection. Stream tests cover digest and inventory failures, cancellation, read/close errors and disconnects while withholding the final chunk. Live individual responses matched all 19 full/v1/v2 ZIP entries; native browser downloads saved the expected v2/v1 changed-file bytes and root inventory. UI tests allow the action only for files, clear it on view changes, and expose reusable relative file/directory selection. All 48 UI tests/checks and Go/race/lint/vet/workflow/build/generation/REUSE checks passed. |
| View sizes | Listing totals match exported file bytes for full/v1/v2, including extensions and reused content. Tests cover duplicate logical paths, zero bytes, view changes and clearing stale/loading/failed totals. The live fixture reports 16 bytes for v2, 21 for v1 and 8,282 for the stored object; each matches its ZIP entry contents. Browser checks confirm Original size, switching totals and a 375px layout without horizontal overflow. All 50 UI tests/checks and Go/race/lint/vet/workflow/build/generation/REUSE checks passed locally. |
| Package updates | `TestLiveOCFLUpdates`: all four intents use one workflow, creating v2-v5 on the same package. All v1-v5 logical exports match expected bytes. Two simultaneous submissions produce one accepted v6 and one conflict; an older operation cannot acquire the package's publication guard. The complete v6 export passes rocfl 1.7.0. Multiple files, unsafe directory paths, wrong target kinds, replacement names and stale versions are rejected. |
| Original content paths (2026-12-11) | Adapter tests verify original physical paths, identical basenames in different directories, hidden/empty/Unicode files, deterministic retries and one stored copy per digest with every logical alias retained. Updates reuse earlier content and store changed bytes at the new version's original path. The live update test verifies physical v1-v5 paths and bytes, including a Unicode/punctuation filename and its individual download; the full v6 export passes rocfl 1.7.0 with fixity. The rebuilt browser shows original filenames under `object/vN/content/`. |
| Update recovery and publication | Adapter tests preserve v1 and reproduce the same v2 from stable changed inputs. Identical replacements retain the base version and inventory, including empty files and reused content. Activity tests verify idempotent no-change completion, preserved dates and stale-operation rejection. Workflow tests exercise session/publication retries. Storage tests recover an interrupted inventory switch and reject conflicts. `TestS3UpdateRejectsDelayedRootWrite` confirms SeaweedFS accepts a matching If-Match and rejects an older ETag without overwriting newer bytes. Reconciliation tests require the expected inventory, unchanged base and complete content; missing/conflicting evidence is unavailable, and cancellation stays canceled. |
| Update browser | Update appears only on package details. The three-step wizard uses existing styling, directory-only additions, file-only replacements and one unrestricted file. Browser checks cover both selection restrictions, arbitrary-extension upload, metadata replacement, automatic status navigation, light/dark themes and a 375px layout without horizontal overflow. Additions now also accept typed directory paths; no event-file generation is exposed. |
| Addition directories (2026-12-14) | Both addition types accept new nested directories. UI/domain/service/adapter regressions and the live update test cover safe creation, traversal/absolute/malformed path rejection and file-ancestor conflicts. Live v1-v6 history exports and rocfl validation passed. Browser checks verified a nested addition through v7, `content/...` in input/selection/confirmation, relative API paths, readonly replacement paths and a 375px layout without horizontal overflow. Go/race/lint/vet/workflow/build, generation, REUSE and UI checks passed locally. |
| Unchanged replacements (2026-12-14) | `TestLiveOCFLUpdates` verifies identical metadata and preservation-object replacements before and after changed uploads: asynchronous completion preserves version, date and every exported byte, and exposes `update_unchanged`. Changed uploads clear the flag. Browser uploads of both replacement kinds show the warning after completion and reload, preserve v6 and Last updated, and fit a 375px layout. Adapter tests include empty files and logical changes that reuse existing content; activity and recovery tests cover idempotence, stale operations and missing evidence. Go/race/lint/vet/workflow/build, generation, REUSE, UI checks and the local Tilt rebuild passed. |
| Package naming (2026-12-14) | API/UI routes, types, components, events and activity names use Package. The regenerated SQL schema is byte-identical and migration files are unchanged; all 13 pre-existing records match through the renamed API. Updated route, event and download checks failed before the rename and pass afterward. Go/race/lint/vet/workflow/build, generation, REUSE, UI checks and the local Tilt rebuild passed. The live update test verifies all four intents, unchanged replacements, history exports and rocfl validation. Browser checks cover navigation, upload, full/version downloads, update return navigation, warning text and a 375px layout. |
| Package dates and current version (2026-12-11) | `TestLiveOCFLUpdates` checks persisted `updated_at` against the latest version's date from v1 through v6, fixed `created_at`, unchanged dates after rejected requests and an idempotent database retry. Recovery tests date only verified completion. Browser checks confirm Created, Last updated and Current version in order, the `v6` identifier, dates retained after reload and a 375px layout without horizontal overflow. Go/race/lint/vet/workflow/build/generation/REUSE and UI checks passed; the local migration and both Tilt rebuilds succeeded. |
| Version below heading (2026-12-14) | Current version appears directly below the package heading; the duplicate details row is removed. The updated component check, complete UI checks/build and REUSE pass. Browser checks after the local Tilt rebuild confirm its position and no horizontal overflow at desktop and 375px widths. |
| Date and time display (2026-12-14) | Package list and detail dates use `YYYY-MM-DD HH:mm:ss`, preserving browser-local time and full HTML timestamps. The component regression failed before implementation and passes in Madrid and Honolulu timezones, including midnight boundaries. Complete UI checks/build and REUSE pass. Browser checks verify all 15 list dates and both detail timestamps against their full timestamps in both timezones, plus a 375px detail layout. |
| Detail object size (2026-12-11) | Four component tests cover full-object selection, exact/human-readable totals, completion/version refresh, stale-response rejection, zero values and failure/retry behavior. Browser checks confirm Total size below Original size, matching the API and full-browser total (36,959 bytes), independent of the selected browser version, and a 375px layout without overflow. UI checks/build, REUSE and the local Tilt rebuild passed. |
| Build/tooling | Go tests/race, lint, vet, deterministic workflow checks, native builds, repeatable generation/module tidy, REUSE source coverage, UI checks/build, both Docker images and healthy local Tilt resources passed. |

Fault injection in automated tests is distinct from live pod/Redis/browser/reset
checks. Rehydration checks used local SeaweedFS's S3 API, not an external provider.
Other S3 services, hostile workloads/resource limits, external concurrent writers,
production deployment and cryptographic provenance workflows remain untested.

## Automated checks

```sh
make tools fmt lint test test-race vet workflowcheck build
make check-generated check-reuse
cd ui
npm ci --ignore-scripts
npm run check
```

Generation compares hashes including enums, Ent, Goa, mocks, UI client, migration
checksum and Go module files; it requires Docker. Test Redis uses local sockets.
Live tests are opt-in and skip in the ordinary suite. REUSE checks the source view,
including untracked files, without staging them or copying ignored dependencies.

## Live S3/API acceptance

Start the local Tilt stack and put rocfl 1.7.0 on PATH. The following credentials
are the checked-in disposable development placeholders only:

```sh
export AWS_ACCESS_KEY_ID=provenant-dev
export AWS_SECRET_ACCESS_KEY=provenant-dev-secret
export AWS_EC2_METADATA_DISABLED=true
export PROVENANT_S3_URL='s3://provenant?region=us-east-1&endpoint=http://127.0.0.1:8333&use_path_style=true&disable_https=true&awssdk=v2'
export PROVENANT_ACCEPTANCE_URL=http://127.0.0.1:8080/api
export PROVENANT_ACCEPTANCE_DSN='provenant:provenant-dev@tcp(127.0.0.1:23306)/provenant'
go test ./internal/acceptance -run 'TestLiveFormatsStorageAndDownloads|TestLiveMultiVersion|TestLiveOCFLUpdates' -count=1 -v
go test ./internal/storage -run 'TestS3InterruptedAndDelayedPublication|TestS3UpdateRejectsDelayedRootWrite' -count=1 -v
go test ./internal/packages -run TestS3DownloadReadFailureAndDisconnect -count=1 -v
```

Optional `PROVENANT_ACCEPTANCE_ARTIFACTS` retains rehydrated objects/full ZIPs and
rocfl output outside the project. Without it, test temporary directories are
removed. `PROVENANT_ACCEPTANCE_PREFIX` defaults to `provenant/`. The synthetic
multi-version fixture is explicitly inserted into the disposable DB/storage;
it tests read semantics independently of updates. `TestLiveOCFLUpdates` instead
uploads and updates a package through the product API. S3 fault tests use unique
`acceptance/` prefixes and clear only those prefixes afterward.

## Worker loss and reset

Worker-loss checks create retained 192 MiB source archives. They force-delete only
`app=provenant-server` pods in `k3d-provenant/provenant`. Run each independently
with the application healthy; keep the Temporal port forward in a separate shell.

```sh
kubectl --context k3d-provenant -n provenant port-forward service/temporal-frontend 17233:7233
go run ./hack/recovery --confirm-worker-loss --stage extract-package
go run ./hack/recovery --confirm-worker-loss --stage create-ocfl-object
go run ./hack/recovery --confirm-worker-loss --stage publish-ocfl-object
```

Reset deletes disposable application data. Stop active browser uploads and wait
for any Tilt rebuild to finish first. With the S3 settings above:

```sh
export PROVENANT_ACCEPTANCE_ROOT_DSN='root:provenant-root-dev@tcp(127.0.0.1:23306)/'
PROVENANT_ACCEPTANCE_RESET=1 go test ./internal/acceptance -run TestLiveReset -timeout 20m -count=1 -v
```

`TestLiveReset` runs the real reset script and verifies prefix/Temporal isolation.
Afterward upload a new package to verify normal use. See [operations](operations.md)
for orphan scratch, source retention and unresolved processing-state diagnosis.

## Browser checklist

Use the local UI. Upload one supported archive; select two files and verify only
one can be submitted. Follow the queued/processing/completed status. On details,
use the keyboard to open and dismiss Download and download each scope. Check the
saved files, not just HTTP status. Download menu links must not underline on
hover/focus; retain their background highlighting. Test the synthetic two-version fixture before
reset. Verify light/dark and narrow layouts, disabled/loading/error version states,
pagination and that home/upload/list have no download control. Stop/restore Redis,
and disconnect/reconnect the browser while another upload completes; verify the
visible data catches up. Keep screenshots and browser downloads outside the project.

In File browser, check that the latest logical version is selected initially.
Check that Original size (pre-ingest) remains the ingest archive size, while Selected
version size follows logical files and Stored package size includes every physical
file. The detail summary's Size sits above Original size (pre-ingest) and must
match Stored package size in the full browser view. Switching the
browser version must not change this total. It refreshes after an update and
offers Retry size if its listing fails; unfinished packages show `-`.
Sizes use the upload widget's human-readable formatter (B, KB, MB, etc.); hover
to inspect exact byte counts. Compare those counts with file bytes in the
matching ZIP, excluding ZIP overhead. Zero-byte views must display "0 B".
Switch to an older version and Full package (OCFL); compare the listed paths with
Download this view. Expand all should expose every directory; Collapse all should
leave only the display root: `content` for a version, `object` for the full OCFL
view. The update wizard also uses `content`. Use arrow keys to navigate and expand individual nodes.
Check long filenames on narrow screens and retry after a failed listing.
In newly created objects, verify original paths under `vN/content/`, including
Unicode names. Duplicate content may share one physical path while all logical
names remain available in version views. A listing is structural evidence, not
payload fixity verification.

Select a regular file and use Download selected file in each scope. Verify its
saved bytes and basename, including v2 content reused from v1 and a physical
inventory in Full package (OCFL). Selecting any directory, including the display
root, must remove that action. Full-object and version ZIP controls remain
separate. Changing scope must clear the prior selection and download link.

The header breadcrumb starts with "Packages". Directory labels and
the selected display root have no trailing slash. The file count, selection
restriction, empty-view notice and "Selected:" path share one footer line,
wrapping on narrow screens. In the update wizard, verify "Only directories can
be selected" or "Only files can be selected" for the chosen operation. The
upload step identifies the selected directory or file and says "Only one file
can be uploaded". For replacements, the required-filename reminder follows in
the same paragraph. Show the selected-file/edit instruction once. Selected paths and the required filename reminder use inline
code styling distinct from their surrounding text.
Version labels use "Version 1", "Version 2", etc. throughout the browser,
download menu and update wizard. Actual OCFL paths and API version identifiers
retain the `v` prefix.
The detail summary places Last updated below Created, followed by Current
version with its `v` prefix (or `-` before a version is available). Verify that
creation time stays fixed, Last updated matches the latest successfully
published version and both dates survive a reload. Rejected updates and retries
must not advance Last updated.
Version options in Browse and Download say "Version N content". Version ZIPs
and file listings use the root `content`, and ZIP filenames end in
`-vN-content.zip`. Full-object ZIPs retain `object/`. Individual file download
paths remain relative to the selected view without its root label.

Open Update from a completed package's detail page; the list has no update
control. Check all three steps and Help. For both additions select an existing
directory, including the logical root, or type a new nested directory path.
Verify `content` prefixes the input, selected path and upload summary; only the
relative path is sent to the API. Reject `../..`, absolute paths, empty path
components, backslashes and file ancestors before allowing Next. For both replacements
only existing files can be selected. Download current file appears in the
step-two file-browser toolbar after selecting a replacement file; the upload
step has no duplicate download action. Upload one file of any type, using the original filename for replacements;
verify rejection of a second file. Apply the update and follow automatic status
changes back to completed. Check the new version and unchanged earlier exports.
New directories appear with their uploaded file in the next version. No
preservation event-file output is part of this flow.

For Edit metadata and Modify preservation object, upload the unchanged current
file. The request returns 202 and the worker finishes without a new version.
Verify the warning "No changes detected, a new version was not created", unchanged
Current version/Last updated/OCFL files and warning persistence after reload.
Changed files and added logical names must still create versions, including when
the bytes can reuse existing physical content.

Attempt an addition with an existing destination filename. The server must return
400 without creating a version, and the uploader must display the API reason
with an initial capital (for example, `Destination "metadata/more.json" already
exists`). A rejected response must not trigger an automatic upload retry.
Upload tests also cover stale-version errors and fallback text for unusable
error responses. Validation and version-conflict errors must not append
status-check advice. Interrupted requests, server failures and unusable accepted
responses retain that advice because the update's acceptance is uncertain.
