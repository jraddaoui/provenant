<!-- SPDX-FileCopyrightText: 2026 Artefactual Systems Limited -->
<!-- SPDX-License-Identifier: CC-BY-4.0 -->

# Provenant

Prototype workflows for information packages. Read README.md and
docs/architecture.md for scope and operation. Planning and research live outside
this project; do not record prompts, session history or activity diaries here.

## Development

- Follow development-conventions.md. Write focused failing behavior tests before
  production changes. Local acceptance and future human-triggered CI are distinct.
- Enduro is the upstream reference. Track source hashes, adaptations and any
  Passage intermediate provenance in docs/enduro-reuse.json. Do not change
  sibling checkouts or introduce replace/go.work dependencies.
- Generate enums, Ent, Goa, UI client and mocks with Make. Never edit generated
  files. Disable VCS stamping. Keep generator and runtime versions aligned.
- Keep Temporal workflows deterministic. Local files belong to one session;
  session loss starts from download in a new workspace. Publication is create-only,
  byte-verified and repeatable. Missing evidence is never success.
- Use one S3 bucket and validated prefixes; disk is temporary scratch only.
  Whole-view downloads stream as ZIP exports; individual files as attachments.
  Never persist download artifacts.
- Use only context k3d-provenant, namespace provenant for local deployment.
  Reset is explicit and scoped to application data, preserving other prefixes
  and Temporal databases. Do not create clusters or change global context.
- Run make fmt lint test test-race vet workflowcheck check-generated, REUSE,
  UI checks/build, Tilt and browser acceptance for relevant changes.
- Code/config/build: Apache-2.0; prose: CC-BY-4.0. Preserve upstream notices.
  New project text is ASCII. OCFL integrity does not prove historical truth.

## Commit, PR, And Security

- All commits, amendments, pushes, PR submissions and publication are human-only.
  Leave local changes uncommitted. Read-only Git inspection is allowed.
- Human commits require a DCO sign-off matching the author; disclose AI assistance.
  Never invent human attribution or sign on a human's behalf.
- Requested commit messages follow Chris Beams' seven rules: blank line before
  body, capitalized imperative subject of at most 50 characters without a final
  period, body wrapped at 72 characters explaining what and why. Inspect staged
  changes for these requests; describe the final change, not session history.
- Human PRs link an issue and include screenshots for visible UI changes.
  Generated artifacts accompany the source change requiring regeneration.
- Keep credentials, local configuration and Kubernetes secrets out of commits.
  Checked-in examples contain development placeholders only. Report vulnerabilities
  to the maintainer; do not copy unrelated upstream security contacts.
