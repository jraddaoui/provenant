<!-- SPDX-FileCopyrightText: 2026 Artefactual Systems Limited -->
<!-- SPDX-License-Identifier: CC-BY-4.0 -->

# Development conventions

Use focused behavior tests before implementation, deterministic workflows,
explicit domain types, bounded cancellation and retry, and structured operational
logging. Run local automated and acceptance checks before review. CI is a later
human-triggered gate; publishing changes is not required for local acceptance.

Human-only commits and publication override historical Provenant conventions.
The maintainer owns DCO sign-off, authorship, origin and licensing. AI assistance
must be disclosed. Do not save prompts or development session histories.

Use ASCII in new prose and code comments. Code, configuration and build files
are Apache-2.0; prose is CC-BY-4.0. Preserve upstream copyright and dependency
notices; keep REUSE coverage complete. Generate artifacts from source definitions
with pinned tools, and keep source reuse inventory current.
