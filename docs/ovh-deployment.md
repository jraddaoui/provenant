<!-- SPDX-FileCopyrightText: 2026 Artefactual Systems Limited -->
<!-- SPDX-License-Identifier: CC-BY-4.0 -->

# OVH deployment alongside Provenant Passage

This overlay adds only the Provenant server and UI Deployments to the existing
`provenant` namespace. It uses Passage's MySQL, Redis, Temporal and SeaweedFS.
It does not install infrastructure, a namespace, a PVC, a new ingress controller,
or a second LoadBalancer. A separate, temporary Job registers a Temporal namespace.
All cluster commands below are human-operated, one phase at a time.

## Isolation and shared dependencies

| Resource | This application |
| --- | --- |
| Deployments / Services / pod `app` labels | `jraddaoui-provenant-server`, `jraddaoui-provenant-ui` |
| Public endpoint | `https://148.113.231.109:7443/` |
| Images | `ghcr.io/jraddaoui/provenant-server:0.2.0`, `ghcr.io/jraddaoui/provenant-ui:0.2.0` |
| MySQL database and user | `jraddaoui-provenant` |
| Runtime Secret | `jraddaoui-provenant-runtime` (database DSN only) |
| Temporal namespace | `jraddaoui-provenant` |
| Workflow queue | `jraddaoui-provenant-create-ocfl` |
| Activity/session queue | `jraddaoui-provenant-create-ocfl-sessions` |
| Redis Pub/Sub channel | `jraddaoui-provenant-events` |
| S3 bucket / prefix | `jraddaoui-provenant` / `jraddaoui-provenant/` |
| Traefik entrypoint / IngressRoute | `native` / `jraddaoui-provenant` |

Resource prefixes alone do not isolate Services: both pod labels and selectors
are explicitly changed so Passage cannot select these pods and vice versa.
Redis Pub/Sub is independent of database numbers; the distinct channel is the
event boundary. Temporal namespace isolation also separates workflow IDs.
Temporal's own SQL databases remain untouched. App schema migrations run against
the new application's database at server startup.

Existing `provenant-runtime` supplies the shared Redis connection. Existing
`seaweedfs-secret` supplies S3 access, and `demo-auth` supplies the existing demo
login. These references intentionally reuse the existing credentials without
printing or copying them. The namespace and infrastructure remain a shared trust
boundary; these are collision controls, not isolation from hostile workloads.

The new route uses `tls: {}` and the existing default TLSStore in `passage-edge`,
whose certificate Secret is `passage-ip-tls`. A certificate for the same IP works
on another port, so no additional Certificate, Issuer, TLSStore or authentication
Middleware is created. Existing HTTPS ports 443, 8443 and 9443 and ACME port 80
must remain present. The API stays behind the new UI's `/api` proxy.

The initial server budget is 500m CPU / 1 GiB memory requested, with limits of
2 CPU / 4 GiB; the UI requests 25m / 32 MiB. Scratch space is a 20 GiB emptyDir
within a 25 GiB ephemeral-storage limit. These are initial budgets, not measured
peak capacity guarantees. Both applications share the single worker and storage
services; a busy ingest can affect Passage. Review capacity before admitting work.

## 1. Read-only preflight

Requirements: kubectl, Helm, Python 3.11+ with PyYAML 6.x, curl and sha256sum.
Run from the repository root with the explicit OVH context already selected in
`OVH_CONTEXT` and its kubeconfig available. Do not change global context.

```sh
kubectl --context "$OVH_CONTEXT" --request-timeout=20s get nodes
kubectl --context "$OVH_CONTEXT" --request-timeout=20s -n provenant get deployments
helm --kube-context "$OVH_CONTEXT" -n passage-edge list
kubectl --context "$OVH_CONTEXT" --request-timeout=20s -n passage-edge get service,certificate
kubectl --context "$OVH_CONTEXT" --request-timeout=20s -n provenant get secret \
  mysql-secret seaweedfs-secret provenant-runtime demo-basic-auth -o name
kubectl --context "$OVH_CONTEXT" --request-timeout=20s -n provenant get middleware demo-auth
```

Confirm shared workloads are Ready, the LoadBalancer IP is `148.113.231.109`,
and `passage-ip` is Ready. Existing TLS must validate without curl `--insecure`.
Confirm that port 7443 and entrypoint `native` are unused. The shared edge version
expected by this procedure is chart `traefik-42.4.1`; if live state differs, stop
and adapt the edge review to that exact installed chart instead of upgrading it
incidentally. Also check for existing names before bootstrapping:

```sh
kubectl --context "$OVH_CONTEXT" -n provenant get deployment,service,configmap,secret,job,ingressroute,networkpolicy -o name
kubectl --context "$OVH_CONTEXT" -n provenant exec -i deploy/mysql -- \
  sh -c 'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" exec mysql --user=root --batch' <<'SQL'
SELECT SCHEMA_NAME FROM INFORMATION_SCHEMA.SCHEMATA WHERE SCHEMA_NAME = 'jraddaoui-provenant';
SELECT User, Host FROM mysql.user WHERE User = 'jraddaoui-provenant';
SQL
printf '%s\n' 's3.bucket.list' | \
  kubectl --context "$OVH_CONTEXT" -n provenant exec -i deploy/seaweedfs -- weed shell
```

If the database, user, Secret, or bucket already exists, inspect its ownership and
state before proceeding. The first-install credential/database procedure below
does not replace existing identities or data.

## 2. Prepare and review local manifests

```sh
python3 -B -m unittest discover -s hack -p test_ovh.py
kubectl kustomize hack/kube/overlays/ovh > /tmp/jraddaoui-provenant-app.yaml
```

The render contains two Deployments, two ClusterIP Services, a generated public
ConfigMap and one NetworkPolicy allowing Traefik to reach the new UI. It contains
no Secret values or infrastructure resources. Image tags are selected in the
Kustomization. They must be published and anonymously pullable before rollout.
The local overlay and local Tilt deployment are unaffected.

## 3. Bootstrap the dedicated application data

Create private files outside the checkout; the helper makes a 0700 directory and
0600 files, refuses regeneration over an existing directory, and never contacts
the cluster. Back up these files securely. Do not paste their contents into chat.

```sh
export NATIVE_OVH_SECRETS_DIR="$HOME/.config/jraddaoui-provenant/ovh-secrets"
python3 hack/ovh-credentials.py "$NATIVE_OVH_SECRETS_DIR"
```

The SQL creates only the new database and user, with privileges on that database.
The DSN Secret contains the same generated password. Use root only for this
one-time SQL, through the existing MySQL pod's environment; the application does
not receive root credentials. Run each command separately and stop on failure:

```sh
kubectl --context "$OVH_CONTEXT" -n provenant exec -i deploy/mysql -- \
  sh -c 'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" exec mysql --user=root --batch' \
  < "$NATIVE_OVH_SECRETS_DIR/database.sql"
kubectl --context "$OVH_CONTEXT" -n provenant create \
  -f "$NATIVE_OVH_SECRETS_DIR/runtime-secret.yaml"
```

SQL DDL is not atomic; inspect partial results before retrying a failed bootstrap.
Do not regenerate the password or drop a database to make a retry succeed.

Register the distinct Temporal namespace without changing the existing one:

```sh
kubectl --context "$OVH_CONTEXT" apply \
  -f hack/kube/overlays/ovh/bootstrap/temporal-namespace.yaml
kubectl --context "$OVH_CONTEXT" -n provenant wait --for=condition=complete \
  job/jraddaoui-provenant-namespace-v1 --timeout=5m
kubectl --context "$OVH_CONTEXT" -n provenant logs job/jraddaoui-provenant-namespace-v1
```

After confirming the new S3 bucket is absent in the preflight listing, create it
once and list again. Do not treat `weed shell` exit status alone as proof that the
bucket exists, and do not assume creating an existing bucket is harmless.

```sh
printf '%s\n' 's3.bucket.create -name=jraddaoui-provenant' | \
  kubectl --context "$OVH_CONTEXT" -n provenant exec -i deploy/seaweedfs -- weed shell
printf '%s\n' 's3.bucket.list' | \
  kubectl --context "$OVH_CONTEXT" -n provenant exec -i deploy/seaweedfs -- weed shell
```

Confirm `jraddaoui-provenant` exists and Passage's `am-aips` and `ocfl-objects`
remain. On a subsequent deployment, reuse the existing bucket and skip creation.

## 4. Deploy the two application components

```sh
kubectl --context "$OVH_CONTEXT" apply -k hack/kube/overlays/ovh
kubectl --context "$OVH_CONTEXT" -n provenant rollout status \
  deployment/jraddaoui-provenant-server --timeout=5m
kubectl --context "$OVH_CONTEXT" -n provenant rollout status \
  deployment/jraddaoui-provenant-ui --timeout=5m
```

Stop if either fails. Check these new pods' logs, without restarting Passage or
shared infrastructure. The new server migrates its own database. Before opening
the public port, use a localhost-only port forward to check its UI and API:

```sh
kubectl --context "$OVH_CONTEXT" -n provenant port-forward \
  service/jraddaoui-provenant-ui 18081:80
```

Open `http://127.0.0.1:18081/` and inspect the empty package list. This direct
diagnostic path bypasses edge authentication; keep the default localhost binding.

## 5. Add HTTPS port 7443 to the existing edge

This is the only shared Deployment/Service change. Updating Traefik may briefly
interrupt all three existing UIs because there is one worker and one Traefik
replica. Preserve the existing Service, public IP, chart version and Helm values.
Do not uninstall the release or create a new LoadBalancer.

After verifying the installed chart is 42.4.1, fetch that exact chart:

```sh
mkdir -p .cache/ovh-charts
curl -fL https://traefik.github.io/charts/traefik/traefik-42.4.1.tgz \
  -o .cache/ovh-charts/traefik-42.4.1.tgz
printf '%s\n' '80ea7246b74d5bcd1f86ac598feca6ba516a110dc0ad9e95dfda28d933b4acdb  .cache/ovh-charts/traefik-42.4.1.tgz' | sha256sum --check
```

Save the current Helm revision, values and manifest privately for review and
rollback. The credential directory created earlier is already private:

```sh
helm --kube-context "$OVH_CONTEXT" -n passage-edge history passage-edge
helm --kube-context "$OVH_CONTEXT" -n passage-edge get values passage-edge \
  -o yaml > "$NATIVE_OVH_SECRETS_DIR/edge-values-before.yaml"
helm --kube-context "$OVH_CONTEXT" -n passage-edge get manifest passage-edge \
  > "$NATIVE_OVH_SECRETS_DIR/edge-manifest-before.yaml"
helm template passage-edge .cache/ovh-charts/traefik-42.4.1.tgz \
  --namespace passage-edge \
  --values "$NATIVE_OVH_SECRETS_DIR/edge-values-before.yaml" \
  --values hack/kube/overlays/ovh/edge/traefik-values.yaml \
  > "$NATIVE_OVH_SECRETS_DIR/edge-manifest-after.yaml"
diff -u "$NATIVE_OVH_SECRETS_DIR/edge-manifest-before.yaml" \
  "$NATIVE_OVH_SECRETS_DIR/edge-manifest-after.yaml"
```

Review the difference: the intended functional change is the `native` entrypoint,
container port and Service port 7443. Old ports, provider namespaces, middleware,
TLS settings, Service identity and LoadBalancer annotations must remain intact.
Then perform the human-reviewed update:

```sh
helm upgrade passage-edge .cache/ovh-charts/traefik-42.4.1.tgz \
  --kube-context "$OVH_CONTEXT" --namespace passage-edge \
  --reuse-values --values hack/kube/overlays/ovh/edge/traefik-values.yaml \
  --wait --timeout 10m
kubectl --context "$OVH_CONTEXT" -n passage-edge get service passage-edge
kubectl --context "$OVH_CONTEXT" -n passage-edge get certificate passage-ip
```

OVH reconciles the added Service port into the existing Octavia load balancer.
Verify the IP remains the same and all old ports plus 7443 are present. Then
apply the new TLS-enabled route before testing HTTPS on this entrypoint. Use the
actual Service IP if it differs from the documented endpoint. Do not disable
TLS validation to send credentials.

```sh
kubectl --context "$OVH_CONTEXT" apply -f hack/kube/overlays/ovh/edge/route.yaml
curl --connect-timeout 5 --max-time 15 --silent --show-error \
  --output /dev/null --write-out '%{http_code}\n' https://148.113.231.109:7443/
```

The unauthenticated request should return 401. Log in using the existing
demo credentials and verify the new application. Keep ports 80, 443, 8443 and
9443 unchanged. Include this additive values fragment in future shared edge
upgrades; a later upgrade using only Passage's original values could remove 7443.

## 6. Coexistence acceptance and rollback

Before and after a small test upload to the new application, check that Passage
still lists its original records and all three existing UIs remain reachable.
Verify the new workflow appears under Temporal namespace `jraddaoui-provenant`,
uses its own queue, and new objects appear only in the new S3 bucket/prefix.
Confirm the new UI receives completion events and its download opens correctly.
Record the resolved server/UI image IDs. Pod readiness alone is not acceptance.

For exposure rollback, delete only `ingressroute/jraddaoui-provenant` in namespace
`provenant`. If the shared edge change itself caused a regression, use
`helm rollback passage-edge PREVIOUS_REVISION --kube-context "$OVH_CONTEXT"
--namespace passage-edge --wait --timeout 10m`, replacing the placeholder with
the revision recorded before this update. Do not roll back across unrelated later
changes. New application Deployments can be scaled to zero independently.
Retain the new database, Secret, bucket and Temporal namespace for diagnosis;
do not reset or delete shared infrastructure or use the local reset helper on OVH.

## Updating only application images

For an existing installation, publish both selected image tags before starting.
Keep the OVH Kustomization's two image tags aligned with the release being
deployed. Wait for active ingests to finish. The server uses a Recreate rollout,
so the new application will briefly be unavailable during its restart.

Record the current images, then patch the two named containers. These commands
update only the existing new application's image fields. Preserve its live
configuration, Secrets and data; skip all bootstrap and shared-edge procedures.

```sh
kubectl --context "$OVH_CONTEXT" --request-timeout=20s -n provenant \
  get deployment jraddaoui-provenant-server jraddaoui-provenant-ui \
  -o 'custom-columns=NAME:.metadata.name,IMAGE:.spec.template.spec.containers[*].image'

kubectl --context "$OVH_CONTEXT" --request-timeout=20s -n provenant \
  set image deployment/jraddaoui-provenant-server \
  provenant-server=ghcr.io/jraddaoui/provenant-server:0.2.0

kubectl --context "$OVH_CONTEXT" --request-timeout=20s -n provenant \
  set image deployment/jraddaoui-provenant-ui \
  provenant-ui=ghcr.io/jraddaoui/provenant-ui:0.2.0

kubectl --context "$OVH_CONTEXT" -n provenant rollout status \
  deployment/jraddaoui-provenant-server --timeout=5m
kubectl --context "$OVH_CONTEXT" -n provenant rollout status \
  deployment/jraddaoui-provenant-ui --timeout=5m
```

Run each command separately and stop on error. Update both components: version
0.2.0 uses `/packages` for its API and UI routes. After rollout, reload
`https://148.113.231.109:7443/`, check existing packages and use
`/api/packages?limit=1` for the API check through the UI proxy. Confirm Passage
still responds and record the two new pods' resolved image IDs.

## References

- [Redis Pub/Sub scope](https://redis.io/docs/latest/develop/pubsub/).
- [Temporal namespace CLI](https://docs.temporal.io/cli/command-reference/operator#namespace-create).
- [Traefik default TLSStore](https://doc.traefik.io/traefik/reference/routing-configuration/kubernetes/crd/tls/tlsstore/).
- [Traefik chart 42.4.1 values](https://github.com/traefik/traefik-helm-chart/blob/v42.4.1/traefik/values.yaml).
- [OVH Kubernetes LoadBalancer integration](https://docs.ovhcloud.com/en/guides/public-cloud/containers-orchestration/managed-kubernetes/expose-applications-using-load-balancer).
