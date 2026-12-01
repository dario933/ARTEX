---
name: k8s-cluster-audit
description: "Invoke this skill when the target runs containers on Kubernetes (in-cluster or from a scoped node) and the questions are cluster-level: API-server reachability, RBAC escalation, service-account token abuse, privileged pods, secrets in the etcd-backed API, node-level escape paths and misconfigured admission. Requires a scoped kubeconfig or an in-cluster workload."
---

# Kubernetes Cluster Audit

A Kubernetes finding is a *path*, not a fact: service account → role binding → escalation → node → host. The audit answers **how far does the credential or workload you were given carry**, and every step of the path must be demonstrated, not inferred.

## Boundaries

- Read and *attempt* only, and stop at the decision: `kubectl get`/`auth can-i` are the tools; no `delete`, no `exec` into a production pod beyond the scoped one, no `create` of roles/bindings/sa, no node drain/reboot, no `etcd` writes.
- Secrets read from the API: quoted redacted (name, key, value 4+4), never copied out of the cluster to another system.
- One scoped workload or kubeconfig. No lateral movement into other namespaces unless the scope lists them.
- No load on the API server; batch reads only, and slow down on throttling (429) — it is a signal, not an obstacle to push through.

## Checklist

### 1. Establish identity and blast radius

- [ ] `kubectl auth can-i --list` (or `kubectl auth can-i --list -A` across all namespaces, and `kubectl auth can-i <verb> <resource> --subresource=<subresource>` for specific subresources): the complete set of allowed verbs. This is the baseline; every later finding is measured against it.
- [ ] In-cluster: `curl -sk -H "Authorization: Bearer $(cat /var/run/secrets/kubernetes.io/serviceaccount/token)" https://kubernetes.default/api/v1/...` — the same questions the agent could ask with the pod's own service account.
- [ ] `whoami`-equivalent: which SA, which namespace; is a token-requestable SA (can request a new token for a *different* SA)?

### 2. RBAC escalation paths

- [ ] Read all `ClusterRole`/`Role` and `ClusterRoleBinding`/`RoleBinding`; map the chain: your SA → bound roles → verbs on sensitive resources.
- [ ] The classic escapes, tested with `auth can-i`: `create pods` (then a privileged pod = node access), `get secrets` cluster-wide, `bind`/`escalate` on roles, `impersonate` any user, `create sa` + `get` the token (token auto-provisioning).
- [ ] `auth can-i impersonate user:system:serviceaccount:default:admin` — impersonation is the single highest-value check.
- [ ] Aggregator: `kube-apiserver` service annotations and the `--authorization-mode` visible in error messages.

### 3. Secrets and config

- [ ] `kubectl get secrets -A` (where allowed): names, types; `get secret <n> -o jsonpath='{.data.token}' | base64 -d` on the scoped ones, redacted.
- [ ] ConfigMaps with credentials (a very common pattern): `get configmaps -A`, grep for `password`, `dsn`, `key`.
- [ ] Service-account tokens embedded in pod specs (the pre-1.21 default): `get pods -o json | jq '.spec.serviceAccountName'` plus token volumes.

### 4. Pods and runtime

- [ ] Privileged pods: `get pods -A -o json | jq '.items[] | select(.spec.containers[].securityContext.privileged==true)'` — each one is a host-escape candidate and is its own finding.
- [ ] Host mounts (`hostPath`, `hostNetwork`, `hostPID`), `runAsUser: 0`, `allowPrivilegeEscalation: true`.
- [ ] Ingress to the node: `get nodes -o wide` for internal IPs; from a scoped node, check the container runtime socket (`/var/run/docker.sock`, `/run/containerd/containerd.sock`) — a writable socket = cluster root.
- [ ] `kubectl exec` into the scoped pod: what user, what capabilities (`capsh --print`), what's on the filesystem.

### 5. Admission and API surface

- [ ] `kubectl get mutatingwebhookconfigurations,validatingwebhookconfigurations -A` — what enforces policy; an empty set on a cluster with production workloads is a finding.
- [ ] API server: `get --raw /version`, `get --raw /healthz`; is the API reachable from the network scope (kube-hunter from a scoped external vantage if the scope allows)?
- [ ] `kube-proxy`, service mesh sidecars (envoy annotations), and the network policy set: `get networkpolicies -A` — none at all = pods talk to each other freely.

## Evidence standard

Each finding is a path, stated as steps: starting identity → each hop (verb on resource) → destination (node, secret, user, cloud role). Every hop carries the exact `kubectl` command and the response excerpt. `auth can-i` = yes is a *capability*; a demonstrated hop (a real read, a real token request that was refused after, a real pod spec read) is the *finding*. The report distinguishes "can do X" from "did X and stopped" — and the report's last section lists every thing the agent deliberately did **not** attempt, because that list is what makes the next aggressive run safe to authorize.
