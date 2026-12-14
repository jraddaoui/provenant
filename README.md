<!-- SPDX-FileCopyrightText: 2026 Artefactual Systems Limited -->
<!-- SPDX-License-Identifier: CC-BY-4.0 -->

# Provenant

**Provenant is a prototype/proof of concept for Provenant workflows.** Its first
capability creates an OCFL object from one uploaded package archive.
It preserves regular-file paths and bytes under an explicit extraction policy.
It does not establish authentic provenance, truthful history or production readiness.

## Scope

Upload one archive, follow its status, and browse or download the completed object or the
logical files of a selected version. New ingests create v1 only. Full-object ZIPs
retain all stored versions/history; version ZIPs contain that version's complete
logical state. The original source archive is retained indefinitely, including
on failure. Completed packages can be updated with one file at a time.
There are no conversion profiles.

This local PoC has no authentication or upload-size ceiling. Use disposable,
trusted test inputs. Extraction resource budgets, quotas, authorization, backups,
long-term operations and external-writer concurrency need further design.
Cryptographic digests are relative to the application's reference evidence;
they do not authenticate pre-ingest events or an officer's authority.

## Quick start

Requirements: Go 1.27.4, Node 26, npm, Python 3, Docker, kubectl, Kustomize and Tilt
0.35 or later. An existing `k3d-provenant` Kubernetes context is required. The
project does not create clusters or change the global Kubernetes context.

```sh
make tools
make build test
cd ui
npm ci
npm run check
cd ..
kubectl --context k3d-provenant get namespace provenant
tilt up --context k3d-provenant --port 10355
```

Review existing resources before starting; the local manifests use namespace
`provenant`. Tilt builds the server and UI images locally and deploys MySQL,
Redis, SeaweedFS and Temporal. Open http://localhost:8080. Application rebuilds
are manual in Tilt by default; use `tilt trigger --port 10355 provenant-server`
or `provenant-ui` after edits. Docker pruning is disabled.

## Configuration

For a human-operated deployment alongside Passage on the existing OVH cluster,
use the [OVH deployment guide](docs/ovh-deployment.md). Its application-only
overlay keeps database, Temporal, events, storage, Services and selectors separate
while sharing the existing infrastructure and HTTPS edge.

`provenant.toml` contains local development placeholders. Copy it to ignored
`provenant.local.toml` for overrides. Never commit real credentials. One physical
Go Cloud S3 bucket is shared by uploads and OCFL, under a required, nonempty
relative prefix ending in `/`. Defaults:

| Setting | Default |
| --- | --- |
| Bucket / application prefix | `provenant` / `provenant/` |
| Sources | `provenant/uploads/<uuid>/<filename>` |
| OCFL Storage Root | `provenant/ocfl/` |
| OCFL policy | 1.1, SHA-512, UUID URN, 0004 SHA-256 hashed n-tuple layout |
| Application DB / Temporal namespace | `provenant` / `provenant` |
| Workflow / session queues | `provenant-create-ocfl` / `provenant-create-ocfl-sessions` |
| Session capacity / heartbeat timeout | 1 / 20 seconds |
| UI / API / Tilt / MySQL | 8080 / 9000 / 10355 / 23306 |
| S3 / Temporal UI | 8333 / 7440 |

Use ignored `.tilt.env` for `UI_DEV=true`, `TRIGGER_MODE_AUTO=true`, and optional
`UI_PORT`, `API_PORT`, `MYSQL_PORT`, `S3_PORT`, `SEAWEED_PORT` or
`TEMPORAL_UI_PORT`. Set Tilt's own port on its command line. The UI dev target
supports source sync. AWS credentials use the SDK environment/config chain.
Only the existing context and local namespace are accepted by the reset script.

## Archive support

The pinned extractor accepts ZIP, TAR, 7z and RAR. Tested TAR compression is
Brotli (`.tar.br`), bzip2 (`.tar.bz2`, `.tbz2`), gzip (`.tar.gz`, `.tgz`),
LZ4 (`.tar.lz4`), Lzip (`.tar.lz`), MinLZ (`.tar.mz`), Snappy (`.tar.sz`),
S2 (`.tar.s2`), XZ (`.tar.xz`, `.txz`), zlib (`.tar.zz`) and Zstandard
(`.tar.zst`). Filename and byte detection are performed by the backend;
the UI does not impose a narrower extension list.

One enclosing directory is stripped when the extractor identifies one. Nested,
hidden, zero-byte and non-ASCII regular files are preserved, including ordinary
metadata files; nested archives are files and are not recursively unpacked.
Empty directories, permissions, ownership, timestamps and archive-specific
attributes are not OCFL logical content. Symlinks, hardlinks, devices, duplicate
paths, file/directory collisions, absolute/traversing paths, corrupt archives,
password protection, multi-volume archives and bare compressed non-archives
are rejected. There are no password or multi-volume assembly controls.

## File browser and downloads

### Package updates

The Update button is available only on an individual completed package's detail
page. The three-step wizard defines the update type, selects its location in the
latest logical file tree, and uploads one file. It supports adding a preservation
object or metadata file, and replacing either kind of existing file. Both additions
select a directory (including the root) or enter a new nested directory path;
missing directories are created with the uploaded file. Displayed paths start
at `content`, including the editable addition path. Both replacements select an
existing file and require its original filename. All file types are accepted.
Preservation event files are not created. Update type labels
describe the user's intent; the application does not infer a metadata directory
or classify file contents.

`POST /packages/{uuid}/update?kind=<type>&path=<logical-path>&version=vN`
accepts exactly one multipart `file`. Types are `add-object`, `add-metadata`,
`edit-metadata` and `modify-object`; an empty path selects the logical root for
additions. Existing destinations cannot be overwritten by an addition. A
directory path with empty, `.` or `..` components, backslashes, colons, control
characters or a component over 255 bytes is rejected, as is a directory path
that conflicts with an existing file. Absolute paths are rejected. A stale
version or concurrent update returns HTTP 409. All types run the same
`update-ocfl` Temporal workflow. Changed logical content creates the next OCFL
version, retaining earlier versions and the original package identity. Identical
replacements finish without creating a version or changing Last updated. The
view page shows "No changes detected, a new version was not created" and retains
that warning after reload. The update source is retained in S3.

The detail page follows processing automatically. Browsing and downloading are
unavailable during the update and resume after verified publication. Storage must
support S3 conditional writes. Interrupted publication retains its expected
inventory reference for reconciliation; unresolved failures need operator review.
See [architecture](docs/architecture.md) for retry and publication boundaries.

Package details show Current version directly below the heading, with Created
and Last updated in the details panel.
Last updated starts at creation and records the latest successfully published
version's date. Current version uses the OCFL identifier, such as `v1` or `v2`,
and displays `-` before the first version is available.
Dates throughout the UI use `YYYY-MM-DD HH:mm:ss` in the browser's local timezone.
The API and HTML time attributes retain complete timestamps.

### Browsing and exporting

Completed package details include a file tree. The Browse selector starts at the
latest version's logical files and can switch to any stored version or the full
OCFL object. Expand all and Collapse all control every directory; arrow keys
navigate the tree. Version trees display a top-level `content` folder; the full
OCFL tree starts at `object`. Download this view exports the relative file paths,
rooted at `content/` for a version or `object/` for the full object. The tree lists paths;
it does not preview file contents or perform payload fixity verification.

New content keeps its original filename and directory path under `vN/content/`.
Identical content is stored once: the inventory preserves every logical name and
can point to content from an earlier version. The full view shows these physical
paths; a version view reconstructs all of that version's logical paths.

Size uses the full file-listing total and refreshes after a successful update.
It includes all versions and OCFL control files. Below it, Original size
(pre-ingest) records the archive bytes received at ingest. The browser
shows Selected version size for logical file bytes, counting each logical path
even when content is shared, or Stored package size for all physical object files,
including history, inventories, sidecars and extensions. These totals exclude
download ZIP packaging overhead.

Select a file, then choose Download selected file to save its bytes directly.
Directory selection does not download anything. The download uses the selected
version's logical name or the full object's physical name, as appropriate.
`GET /packages/{uuid}/download?path=<relative-file>` selects one
physical file; add `version=vN` for a logical version file. The path excludes
the display and ZIP roots `object/` and `content/`.
Omitting `path` retains ZIP export.
Individual downloads use attachment filenames, stream without buffering the
whole file and fail on digest/reference changes or interrupted reads.

`GET /packages/{uuid}/files` lists the full stored hierarchy.
Add `?version=vN` for logical paths in that version. The response contains the
ZIP `root`, sorted relative `files` and their total `size` in bytes; directories
are implicit. The existing
`/{uuid}/versions` endpoint supplies the selector. Both require completed objects
and the committed inventory reference. Missing content or storage failures are
errors, not empty successful listings.

Only a completed detail page has the Download dropdown. Full package (OCFL) exports
`object/` with the exact stored hierarchy and all history. Version N content
exports `content/` with logical paths resolved from that version's inventory state,
including content reused from earlier physical versions. Neither includes the
original source archive, other objects or Storage Root configuration. Downloads
stream through the browser; interrupted or changed content aborts the ZIP.

## Development and checks

```sh
make tools fmt lint test test-race vet workflowcheck build
make check-generated
make check-reuse
cd ui
npm ci
npm run check
```

See [architecture](docs/architecture.md), [operations](docs/operations.md),
[acceptance](docs/acceptance.md) and [source reuse](docs/enduro-reuse.md).
Generators are pinned; generated files accompany source edits. No sibling Go
checkout, `replace` directive or workspace is needed. CI runs after a human
publishes changes; local acceptance does not depend on publication.

## Container releases

[Publish container images](.github/workflows/publish.yml) follows Provenant
Passage's release process. Pushing a new tag such as `v0.1.0` publishes:

- `ghcr.io/jraddaoui/provenant-server:0.1.0`
- `ghcr.io/jraddaoui/provenant-ui:0.1.0`

Tags must be `vMAJOR.MINOR.PATCH`, optionally with a SemVer prerelease such as
`v0.2.0-rc.1`. Only the leading `v` is removed; build metadata (`+...`) and image
tags longer than 128 characters are rejected. There are no `latest`, major or
minor aliases. Branch pushes, tag updates and tag deletions do not publish.
Names derive from the repository's lowercase `owner/name`, with `-server` and
`-ui` suffixes.

The workflow builds both runtime images on the `linux/amd64` GitHub runner
before pushing either. It uses the existing Docker build helper and records
the published digest references in the run summary. No importer is required.
Base image tags and OS repositories can change; this is not a claim of
byte-reproducible builds.

Both destination tags are checked before building and again before publishing.
An existing image, authentication failure, registry outage or uncertain response
stops publication. Runs for the same Git tag are serialized. These checks do not
provide an atomic lock against other registry writers. If only one image is
published before a failure, keep it and use a new version after investigating;
do not replace a released version. Use the recorded digests to pin deployments
to exact image content.

### GitHub and registry setup

1. Enable GitHub Actions for the repository and allow `actions/checkout@v6` and
   `docker/login-action@v4` if an Actions allowlist is configured.
2. No PAT, repository secret or advance package creation is needed. The workflow
   grants its built-in `GITHUB_TOKEN` `contents: read` and `packages: write`.
   There is no need to broaden the repository's default token permissions.
3. If either GHCR package already exists, ensure `jraddaoui/provenant` has
   **Write** access under the package's **Settings > Manage Actions access**, or
   inherits access from this repository. Both Dockerfiles already carry the
   repository's `org.opencontainers.image.source` label.
4. After the first successful publication, set both packages to **Public** in
   **Package settings > Change visibility** if deployments should pull without
   credentials. New packages default to private, even for a public repository.

See GitHub's [registry authentication and package creation documentation](https://docs.github.com/en/packages/working-with-a-github-packages-registry/working-with-the-container-registry),
[package access and visibility settings](https://docs.github.com/en/packages/learn-github-packages/configuring-a-packages-access-control-and-visibility),
and [workflow token permissions](https://docs.github.com/en/actions/tutorials/authenticate-with-github_token#modifying-the-permissions-for-the-github_token).

Commit the workflow and helpers before tagging. Publication does not wait for
the separate Build and test workflow, so select a revision whose checks have
passed. The human maintainer creates and pushes each new release tag, for example:

```sh
git tag v0.1.0
git push origin v0.1.0
```

## AI assistance

OpenAI Codex assisted with implementation, documentation and checks. AI assistance
must be disclosed. Human review remains necessary; no AI claims a human sign-off.
Planning, research and development-session records do not belong in this project.

## Licensing and contributions

Code, configuration, build files and the original SVG identity are Apache-2.0;
prose is CC-BY-4.0. Preserve upstream notices and the canonical texts in LICENSES.
Dependency notices accompany container distributions. See NOTICE and REUSE.toml.

The initial contribution policy is maintainer-only; pull requests are not accepted.
The human signer is responsible for origin and licensing. Every commit reaching
main requires a human DCO sign-off matching its author. All commits, pushes and
publication are human-controlled. See [CONTRIBUTING.md](CONTRIBUTING.md) and
[the repository](https://github.com/jraddaoui/provenant).
