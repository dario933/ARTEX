---
name: cicd-git-secrets
description: "Invoke this skill when the target's attack surface includes its software delivery pipeline: public or shared git repositories (GitHub/GitLab self-hosted), CI/CD systems (GitHub Actions, GitLab CI, Jenkins, CircleCI, Buildkite), and the credentials those systems embed — build secrets, deploy tokens, registry tokens, database DSNs. The goal is to map how far a compromised repo or CI runner carries."
---

# CI/CD, Git and Pipeline Secrets

The pipeline is where the most powerful credentials in a company live: it can read the source, push to production, and talk to every database the app talks to. Testing this lane answers one question — **what does a leaked repository or a hijacked runner let an attacker do** — and the answer is always bounded by the secrets and the pipeline's own permissions.

## Boundaries

- Read the repos and pipeline configs; do not modify pipeline files, do not trigger production deploys, do not run a pipeline with injected steps on anything but the scoped runner.
- Secrets found in repos/configs are **reported with the value redacted** (first 4 / last 4 characters only). Never copy a working secret to another system, never use it, even once — "it's read-only" has been false before.
- Dependency supply-chain checks are static: version + advisory matching. No dependency substitution, no package publishing.
- One pipeline run maximum where the scope explicitly allows a test run; default is config-only analysis.

## Checklist

### 1. Repositories

- [ ] Enumerate: `gh repo list` / GitLab API / the client's inventory; note visibility (public vs internal), default branch protection, and whether the repo is forked (forks of a public repo leak CI history and sometimes secrets from old logs).
- [ ] **Secrets in history, not just HEAD**: run `gitleaks detect --source <clone> --no-git-ignore -v` (full history) and `trufflehog git file <clone> --fail --only-verified` (verifies a token actually works *without using it* — a verified finding is high severity, an unverified string is low). Version check: `trufflehog --version`.
- [ ] Patterns to expect: AWS keys, `ghp_`/`github_pat_`, `xoxb-`, `sk-`, `-----BEGIN`, `.env` files, `registry.*:5000` passwords, `mongodb+srv://user:pass@`.
- [ ] `.gitignore` vs actual commits: `git log --all --full-history -- .env` — secrets often live on a deleted branch or a force-pushed commit that the registry still serves.

### 2. Pipeline configuration

- [ ] `github-workflows`, `.gitlab-ci.yml`, `Jenkinsfile`, `azure-pipelines.yml`: read every job for (a) secrets injected into the environment, (b) `curl | bash` and `npm install` of unpinned artifacts, (c) `run` steps that execute untrusted input (PR title, comment, file name) — this is the classic GitHub Actions RCE (`${{ github.event.* }}` interpolation into a shell step).
- [ ] Permissions: `permissions:` block or org default — a workflow running with `contents: write` + `id-token` can push a compromised release or mint OIDC tokens for cloud.
- [ ] Fork-pr protection: does the pipeline run on pull requests from forks? If yes, and any step uses secrets, that is a finding on its own.
- [ ] Self-hosted runners: `gh api repos/<org>/<repo>/actions/runners` — a self-hosted runner is a box with every secret; check whether it is reachable, what agent it runs, and whether the runner's user has more than the checkout needs.

### 3. Pipeline to production path

- [ ] Trace one pipeline from commit to deploy: which secret deploys, which registry hosts the image, which namespace/environment receives it.
- [ ] Container registry auth: if a `registry` token was found in the pipeline, check whether the registry is internet-reachable and whether its token grants pull-only or push.
- [ ] OIDC: GitHub Actions / GitLab OIDC → cloud federation. If the workflow can assume a cloud role (`aws s3` in a job, `gcloud auth login --brief`), that assumption is the finding, graded by what the role can do (cross-check with cloud-recon).
- [ ] `trivy image <image>` on one scoped release image: dependencies with known CVEs in the thing that ships.

### 4. Adjacent delivery surface

- [ ] Artifact hosts (S3 artifact buckets, JFrog, Artifactory): listing without auth is a finding.
- [ ] Package feeds: PyPI/npm private indexes reachable without auth, or with a token the pipeline embeds.
- [ ] `semgrep` on pipeline scripts if the client shares them: injection shapes, hardcoded credentials, `eval`/`exec` of fetched content.

## Evidence standard

Each finding states: repository/runner identity, the file and commit (or history ref) where the material was found, the exact command that located it, the secret type with the value redacted to 4+4 characters, and the demonstrated reach — what the credential or pipeline step *can* touch (one listing call, one `sts get-caller-identity`, a config read — never an action). Verified-working secret = high or critical with the verification method named. "Found a string that looks like a key" and "key verified live" must never appear in the report at the same severity. A pipeline config weakness (unpinned action, fork-run with secrets) is reported as a chain: what input reaches the step, what the step can do with it.
