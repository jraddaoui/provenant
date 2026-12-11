<!-- SPDX-FileCopyrightText: 2026 Artefactual Systems Limited -->
<!-- SPDX-License-Identifier: CC-BY-4.0 -->

# Enduro source reuse

[Enduro](https://github.com/artefactual-sdps/enduro) remains the upstream reference.
The inspected checkout is `61e991a845a3747b6c13a8f9b974c003843182ef`.
[The inventory](enduro-reuse.json) records per-file source SHA-256 values,
destinations, adaptations and licenses. Source hashes are authoritative for the
selected file bytes; a checkout revision alone does not describe working edits.

Selected Provenant Passage files supplied an intermediate scaffold and behavior
fixes, including upload compensation, ambiguous Temporal starts, session-loss
handling, cleanup, SSE reconnection and tooling. Its inspected checkout is
`c37c385b73a704fcee9900805499814cc30ef5a3`. Each reused file records the exact
intermediate path/hash as well. A null Enduro source means no direct per-file
Enduro mapping is claimed. Passage is not substituted as the upstream project.
Neither reference checkout is a build dependency; no sibling replace/go.work
coupling or upstream modification is needed.

## Retained and adapted

- Go service structure, Goa design/transport conventions, Ent/MySQL organization,
  Redis events, Temporal sessions and activity patterns.
- Vue shell, themes, accessible navigation, pager, UUID/copy controls and Uppy
  upload mechanics, adapted to InformationPackage and browser-native downloads.
- Make/generator, native Docker and local Tilt/Kustomize scaffolding. Application
  manifests are separated from infrastructure; no importer binary is built.
- Passage's exact-version GHCR release workflow, registry checks and tests,
  adapted for this repository without importer pinning. Releases build both
  runtime images and refuse existing destination versions.

OCFL creation/version reads, S3 hierarchy publication, file-state ZIP streaming,
archive safety/byte preflight, multi-version fixtures and recovery/fault tests
are application implementations. Code imports ocfl-go only through the dedicated
adapter. The durable layered-object SVG in `ui/src/components/Logo.vue` and
`ui/public/favicon.svg` is original Apache-2.0 artwork, not an OCFL project mark.

Generated Ent, Goa, enums, mocks and UI clients derive from this project's source
contracts and pinned generators. They are regenerated, not copied from upstream.
The same applies to the fresh initial migration. The inventory covers selected
reused files, not new files or generated output.

Preserve original copyright/license notices when updating these adaptations.
REUSE.toml covers formats without inline SPDX headers. Icon licenses and Tilt
extension notices remain intact; container builds collect dependency notices.
A human must review origin, licensing and the final diff before signing commits.
