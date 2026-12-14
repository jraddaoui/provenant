<!-- SPDX-FileCopyrightText: 2026 Artefactual Systems Limited -->
<!-- SPDX-License-Identifier: CC-BY-4.0 -->

# Local operations

Use context `k3d-provenant` explicitly and namespace `provenant`. Inspect existing
resources and port listeners before starting Tilt. Do not change global context
or reuse a namespace containing unrelated workloads.

```sh
kubectl --context k3d-provenant -n provenant get pods,services,jobs
tilt up --context k3d-provenant --port 10355
tilt trigger --port 10355 provenant-server
tilt trigger --port 10355 provenant-ui
```

The initial MySQL migration runs before the server. Temporal schema and namespace
initialization jobs are independent. Health endpoints are `/healthz` and `/readyz`
on port 9001; readiness checks the application database. The API listens on 9000;
the UI proxy exposes it under `/api` on 8080. Temporal UI is on 7440. Persistent
local data belongs to the dedicated stack PVCs. Stopping Tilt is not a data reset.

## Package naming upgrade

The Package rename changes API and UI routes to `/packages`, generated client
names, SSE event types, the default Redis channel and Temporal activity names.
Update API consumers and deploy the UI and server together. Let queued and
running workflows finish before upgrading workers; their recorded activity names
belong to the previous version. Do not replay old histories with renamed workers.
Existing package rows, OCFL objects and database migrations are unchanged.

## Diagnose incomplete work

Check the package failure/cleanup warning, scoped pod logs and its
`create-ocfl-<uuid>` Temporal workflow. Queued and processing rows are reconciled
at startup and every 15 seconds. Redis outages do not invalidate completed OCFL
content; the UI also polls and refreshes on SSE reconnect. Redis is required at
server startup. Restore Redis before restarting the application.

A worker restart abandons local emptyDir scratch; Kubernetes removes it with the
pod. Session loss without pod deletion can leave scratch on that worker. Stop
workers, confirm no live owning activity, then remove only identified abandoned
scratch. Do not automatically sweep another package's path or delete incomplete
S3 prefixes while a late writer may still run. There is no general orphan sweeper.

Original archives are retained indefinitely. There is no user retry/update API;
Temporal retries/reconciliation recover eligible work. Conflicts, malformed input
and unrecoverable missing sources need operator investigation. A processing row
with a terminal workflow and expected digest may remain processing when validation
fails; inspect storage and logs rather than asserting completion.

## Explicit disposable-data reset

This command deletes all application rows and all keys under the configured
prefix. It stops application pods, terminates its create-ocfl workflows, runs a
named reset Job, and restarts the server only after success. It leaves Temporal
databases and other bucket prefixes intact. Failure leaves the application stopped.

```sh
bash hack/reset.sh --confirm-reset-provenant
```

The equivalent Tilt button requires confirmation. The tool rejects other cluster
contexts, unexpected database/Temporal names, missing S3 endpoints and invalid or
empty prefixes. It never drops the physical bucket. Inspect `provenant-reset`
Job logs if it fails. There is no automatic reset on startup.

## Generation and distributions

Use `make gen-enums gen-ent gen-goa gen-ui-client gen-mock atlas-hash mod-tidy`
after source changes, then `make check-generated`. Goa runtime/generator and Ent
runtime/generator versions are aligned. VCS stamping is disabled, so an uncommitted
checkout builds without inventing a revision. `make build` builds native server,
migration and reset binaries; Docker collects Go and UI dependency notices.

The migration is an initial schema for a new application. `hack/schema` generates
migration SQL against a disposable MySQL database; it is not a production migration
or a Passage-data conversion. Never point schema generation at retained data.

Human-only commits require DCO sign-off and AI disclosure. No local acceptance
command needs a push, release, registry or online publication.

`make check-reuse` checks the distributable source view, including untracked
files and excluding ignored caches/build outputs. It does not stage files or
change Git state. This avoids REUSE/Git ignored-directory discovery differences
in a new, entirely untracked checkout.
