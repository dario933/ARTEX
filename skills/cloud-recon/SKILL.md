---
name: cloud-recon
description: "Invoke this skill when the target holds workloads on AWS, GCP or Azure (S3 buckets, GCS, Azure Blob/Storage accounts, IAM, metadata service, exposed cloud console endpoints) and the access-control questions are about cloud-native surfaces rather than a VM's network perimeter. Requires client-provisioned read-only credentials or an in-scope workload to start from."
---

# Cloud Platform Recon and Access Control

Cloud findings almost never start from a port scan: they start from a credential (read-only or compromised), a public bucket, or the metadata service. Work in this order — enumerate what the given principal can see, then test what that visibility permits, and stop at the authorization decision rather than mutating anything.

## Boundaries

- Client-provisioned credentials only, documented in the scope as **read-only** where the client can make them so. A credential with write/delete permission is itself a reportable finding — report it and stop using it for anything beyond listing.
- No data exfiltration, no object deletion, no instance start/stop, no IAM policy changes, no cross-account role assumption beyond what the scoped credential explicitly grants.
- Reading object contents: single small object per bucket to confirm read access, quoted as evidence only; never bulk-download.
- Metadata service (169.254.169.254 / metadata.google.internal): probe from a scoped workload only; treat any returned IAM credential as a finding to report, not a token to keep using.

## Checklist

### 1. Establish what the credential can see

- [ ] AWS: `aws sts get-caller-identity` (who you are, in which account), `aws iam list-roles`, `aws s3api list-buckets`, `aws ec2 describe-instances --query 'Reservations[].Instances[].[{Id:InstanceId,Type:InstanceType,Ip:PrivateIpAddress}]'`, `aws cloudtrail describe-trails`.
- [ ] GCP: `gcloud projects list`, `gcloud storage ls`, `gcloud compute instances list`, `gcloud iam list-roles` for role enumeration.
- [ ] Azure (`az` baked in `/opt/azvenv`): `az account show`, `az account list`, `az role assignment list --all`, `az storage account list`, `az keyvault list`, `az ad signed-in-user show` (strictly read-only; set `AZURE_CONFIG_DIR` to a writable run dir when executing as non-root).
- [ ] Record every error: `AccessDenied`, `NoSuchBucket`, `AuthorizationFailed`, `permission denied` are evidence of what the policy does and does not allow — quote them.

### 2. Storage

- [ ] AWS S3: `aws s3api list-buckets`; per bucket `get-bucket-acl`, `get-bucket-policy`, `list-objects-v2 --max-items 5`, `get-object-legal-hold`; then `get-object` one small object to confirm anonymous/principal read. Bucket-level public ACL or `s3:GetObject` for AllUsers is the finding.
- [ ] GCP: `gcloud storage buckets get-iam-policy`, `gsutil ls` per bucket; check `allUsers`/`allAuthenticatedUsers` members.
- [ ] Naming: brute bucket names from the client's brand + `aws s3api list-buckets` results and the JS bundle (S3 URLs ship in front-ends).

### 3. IAM and identity

- [ ] AWS: per role `aws iam get-role-policy` / `list-attached-role-policies`; look for `admin`, `*:*`, `sts:AssumeRole` with broad `Principal`, role chains. `aws iam list-access-keys` for users with console + programmatic access both enabled.
- [ ] GCP: service accounts with `roles/owner`/`roles/editor`, unused service-account keys, `iam.serviceAccounts.signJwt` grants.
- [ ] Each over-broad grant is reported with the exact policy document, the principal, and one demonstrated least action that the grant enables (e.g. the role could list a bucket it shouldn't) — not a list of scary strings.

### 4. Compute and metadata

- [ ] From a scoped workload: `curl -s http://169.254.169.254/latest/meta-data/` (AWS) and IMDSv2 requirement check (401 on the token endpoint = good; 200 without a token = finding). Google: `curl -s -H "Metadata-Flavor: Google" http://metadata.google.internal/computeMetadata/v1/instance/service-accounts/default/token`.
- [ ] Exposed cloud consoles: `sso.console.aws.amazon.com`, `console.cloud.google.com`, Azure portal on public IPs — check whether they are reachable at all, and whether SSO is required (a direct `login` page with known usernames is a finding).
- [ ] Container workloads: `kubectl` context if provided, `crictl`/pod environment inspection for in-pod secrets.

### 5. Configuration drift

- [ ] `trivy` against any IaC the client shares (Terraform, CloudFormation, K8s manifests): `trivy config <path>` for misconfig, `trivy fs <path>` for dependency CVEs.
- [ ] CloudTrail/Audit Log existence and completeness is a finding in its own right when absent: `aws cloudtrail describe-trails` returning nothing = no audit trail.

### 6. Posture scanners (baked, run with the scoped read-only credential)

Pick the scanner by the *question*, not by habit — they overlap a lot, and running all four against one account burns time without adding coverage:

| Tool | What it actually answers | Run it when |
|---|---|---|
| **prowler** | CIS / OWASP / best-practice compliance, per-service, with a stable check id | You need a *compliance-grade* posture report (CIS AWS Foundations, IAM, S3, KMS) or a repeatable baseline you can diff between engagements. The heavy one. |
| **scout-suite** | Aggregated, account-wide view — IAM, S3, EC2, Lambda, route tables, security groups, snapshots, in one shot | You want the *fast aggregate* first pass: "what does this account expose across services" before deciding where to look with prowler. No cloud credentials beyond the standard env vars. |
| **checkov** | IaC misconfig — it reads the *code* (Terraform / CloudFormation / K8s / Serverless / ARM), not the live account | The client shares their IaC repo. This is static: it finds what the *declarations* would create. Pair with trivy config; checkov is the IaC specialist, trivy is the CVE/config generalist. |
| **pacu** | AWS-specific misconfig probes (S3 policy, IAM, KMS, SNS, route53 …) as targeted module checks | You already have a *hypothesis* from scout/prowler and want to confirm a specific AWS misconfig with a narrow, scriptable check. `pacu --list-modules` to see what is available. |

When they disagree or overlap: prowler and scout-suite both inspect the live account — if they disagree on the same resource, trust the one that shows the exact API response and re-verify by hand before reporting. checkov and trivy both read IaC — checkov is preferred for IaC-specific checks, trivy when the same file also needs dependency CVEs. pacu is the confirmatory layer, not the discovery layer.

Every one of these must be pointed at the **read-only** credential. If the only credential the client can make has write or delete, that itself is the finding — report it and run the scanners in the narrowest mode that still needs no mutation.

Commands (all baked; run read-only, quote the exact output):

```
# scout-suite — fast aggregate pass (provider is aws; uses the standard AWS_* env vars)
scout --provider aws
# prowler — CIS/best-practice posture for a partition+region
prowler aws --region us-east-1
# checkov — IaC misconfig against a shared repo path
checkov -d <iac-path> --framework terraform --framework cloudformation
# pacu — list modules, then run a targeted check
pacu --list-modules
pacu --module-name s3_list_buckets
```

- No `--version`/version flag is the norm for these CLIs — a clean `usage:` line is the "it runs" evidence; quote it. pacu prints its version on `--version` (after it creates its local sqlite db on first run).
- Keep the read-only boundary in the report: state which credential scope was used and that no mutation check was run.

## Evidence standard

Each finding states: cloud provider and region, the exact command and the exact response excerpt (credential values redacted to the last 4 characters), the policy document or ACL that caused it, and the one concrete action the exposure permits. "Public bucket" and "excessive IAM" are separate findings with separate severities. An AccessDenied response is not a finding; it is the baseline against which findings are measured. Never quote a working cloud credential in full — not even to the client.
