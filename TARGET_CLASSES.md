# Target-Class Catalog

The attack-surface classes ARTEX can engage, the lane that covers each, and what "ready" means.
Update the Status column when a lane earns a live receipt. A lane is only **verified** after a live
run against an authorized target with the evidence in the report; until then it is **built** (tools
baked, playbook shipped, parse-tested) or **installed** (tool present, no playbook yet).

## How a class gets added

1. **Playbook** — drop `skills/<lane>/SKILL.md` (frontmatter name+description, Boundaries, Checklist,
   Evidence standard). Skills are bind-mounted live (`./skills:/app/skills`) — a new lane is usable in a
   running deployment without a rebuild, and `server/shipped_skills_test.go` parse-gates every shipped
   skill so a broken frontmatter fails CI, not the engagement.
2. **Tools** — if the lane needs a binary, add it to the Dockerfile tool blocks (SHA-256 pinned,
   fail-closed on checksum mismatch, version ARG). Rebuild with buildx (~15 min).
3. **Status** — flip the row to verified only after a live run. Built ≠ verified.

## Catalog

| Class | Lane (skills/) | Tools | Status (2026-11-29) |
|---|---|---|---|
| Web apps / APIs | api-recon, api-security, web-authz-session | nuclei 89K+ templates + `/opt/nuclei-custom/` high-signal pack, httpx, subfinder, katana, ffuf, dalfox, sqlmap, nikto, whatweb, semgrep, zap 2.17.0, schemathesis 4.34.4, gql-audit, spa-recon (Playwright→proxy) | live-run 2026-11-27 (dmeomaha.com, task #4) + Track 4 arsenal 2026-12-01 |
| WordPress | wordpress-recon | 89K Wordfence nuclei templates, nuclei, wpscan 3.8.28 (built 2026-11-27) | live-run 2026-11-27 (dmeomaha.com, task #4) |
| BaaS backends (Base44/Supabase/Firebase) | baas-platform-recon | `spa-recon` (Playwright→proxy bundle/JWT/XHR harvester), `/opt/nuclei-custom/` BaaS pack, PostgREST probes | live-run 2026-11-27 (dmeomaha.com, task #4) + Track 4 arsenal 2026-12-01 |
| TLS / browser-facing config | tls-config-baseline | testssl.sh, nmap ssl scripts | live-run 2026-11-27 (dmeomaha.com, task #4) + offline drill 2026-11-29 (loopback TLS, grade T, 7 findings — P3 matrix) |
| LLM jailbreak / prompt injection | (runbook) | garak (vendored), Strix 1.7.1 (scanbox, verified running) | tool-verified; no target run yet |
| Agent toolchain (MCP client configuration) | [mcp-config-review](skills/mcp-config-review/SKILL.md) | Offline checker for HTTP URLs and wildcard tool approvals in operator-supplied redacted exports; no server connections. Separate vendor tools: agentshield, mcp-shodan (not invoked). | Offline only; runtime permissions not assessed |
| Agent playbooks / skill files | skill-audit | SkillSpector, semgrep | built (used on ARTEX's own skills) |
| Cloud (AWS/GCP/Azure) | **cloud-recon** (new) | aws cli v2 2.42.4, gcloud 594.0.1, **azure-cli (`az`) 2.94.0** (baked 2026-12-01), trivy config, prowler 5.52.0, scout-suite 5.14.0, checkov 3.4.11, pacu 1.7.0 | built 2026-11-27 + IaC drill 2026-11-29 + `az` baked 2026-12-01 |
| CI/CD + git + pipeline secrets | **cicd-git-secrets** (new) | gitleaks 8.30.1, trufflehog 3.100.1, trivy, semgrep (gh referenced by playbook but NOT baked) | built 2026-11-26 + offline drill 2026-11-29 (gitleaks caught planted slack-bot-token) |
| Kubernetes / containers | **k8s-cluster-audit** (new) | helm 3.18.6, kube-hunter 0.6.8, trivy image, K8s API, kubectl v1.37.3 (baked 2026-11-29) | built 2026-11-26; kubectl added 2026-11-29 (offline drill: refused loopback cleanly — P3 matrix) |
| Mobile (APK/IPA) | **mobile-app-testing** (new) | apktool 3.0.3, jadx 1.5.7, OpenJDK 17, strings/xxd | built 2026-11-26 + tool-present 2026-11-29 (apktool 3.0.3/smali 3.0.9; needs a real signed APK to drill) |
| Firmware / IoT | **firmware-iot** (new) | binwalk 2.3.4 (pinned git ref; v3 is Rust-only with no buildable dist, PyPI stuck at 2.1.0), strings/file/readelf/objcopy/xxd, hashcat (offline cracking of baked hashes) | built 2026-11-26 + offline drill 2026-11-29 (binwalk signature + `--run-as=root` extract of planted rootfs tgz; baked secrets recovered) |
| AD / Windows (surface level) | **ad-surface** (runbook) | Impacket 0.13.1 (psexec, secretsdump, GetNPUsers, 60+ CLIs), bloodhound-python 1.9.0, smbmap 1.10.8 (built 2026-11-27; responder = documented known gap, not baked) | built 2026-11-27 (deep AD intentionally out of scope per Dario) |
| Identity — Entra ID / OAuth / ADCS (recon) | **identity-entra-oauth** (new) | roadrecon 2.0.0 (azgather/iggather/pimgather), certipy-ad 5.1.0 (`find` only) in /opt/p1venv (built 2026-11-28; roadtx/kerbrute/NetExec/AzureHound/ADConnectDump/Rubeus cut — see notes) | built 2026-11-28 (matrix + venv-verified on image python 3.12; no live tenant run yet) |
| Phishing — controlled local drills | **phishing-gophish** | Gophish 0.12.1 behind `phishctl` | Local-sink drill only. External delivery is outside accepted scope, including with an approval file. |
| **Gated exploit (v1)** | **gated-exploit** | exploitctl (gate + registry=http-probe) + gxmock loopback drill sink, baked in image | 21/21 tests 2026-11-29 (baked tools, live container + fresh image). Off-box needs SHA-256-bound owner approval; STOP refuses before child born. Not a fire-and-forget lane. |
| Recon orchestration | bbot-recon, scopesentry | bbot 3.0.2, amass, httpx, subfinder | built + tool-present 2026-11-29 (bbot 3.0.2; subdomain/takeover modules need an authorized domain) |
| Source code / third-party | codeaudit, third-party-code-review, patch-diff | semgrep, trivy, skill-audit | built + offline drill 2026-11-29 (semgrep local pack + custom rule → 1 blocking on planted os.system injection) |

## Out of scope (by decision, not by gap)

- **OT/ICS (SCADA)** — skipped per Dario 2026-11-26; real risk of damaging control systems, needs
  dedicated safety engineering before it is ever offered.
- **Deep Active Directory (attack-path engineering)** — skipped per Dario 2026-11-26. The
  Impacket surface (psexec/secretsdump/GetNPUsers) covers standard Windows-pivot checks, and the
  new **identity-entra-oauth** lane (built 2026-11-28) covers Entra ID / OAuth / ADCS
  **reconnaissance** (roadrecon azgather/iggather/pimgather, certipy find). BloodHound-style
  path engineering, Kerberos-deep work, DCSync, token/certificate **abuse** (roadtx, certipy
  forge/relay/req) are not offered — the identity lane enumerates and reports, it does not escalate.
- **External phishing delivery, social engineering and physical intrusion** — out of scope.
  The accepted phishing drill uses a local sink. An approval file does not bring external
  delivery into scope; see the restriction in the lane itself.
- **Nation-state / patient-intrusion simulation** — we test the agent-class attack (fast, tool-driven,
  chain-based). That is what is actually hitting companies; a months-long stealth APT rehearsal is a
  different product and a different budget.

## Notes

- **gh (GitHub CLI)**: retracted 2026-11-29 — no lane invokes `gh` as a binary (grep for command-form usage found zero hits; earlier "references" were `github`/`github_pat_`/`github-workflows` substrings). `git` is baked; no gap.
- **kubectl v1.37.3 is baked** (2026-11-29, image rebuild). Source: `dl.k8s.io/v1.37.3/kubernetes-client-linux-amd64.tar.gz` — the versioned path works (only the old flat path 404s). Integrity: pinned to `458a4f0b…ca3a0`, the hash of the served `.sha256` sidecar, verified at build time (fail-closed). OPEN NOTE: the kubernetes master CHANGELOG line for v1.37.3 lists `50a0fed9…` — a changelog-vs-CDN discrepancy I could not resolve (the CDN is now the only binary source; GitHub releases no longer ship the client tarball). If that hash ever matters, re-verify against the changelog before trusting the binary for anything beyond read-only client use.
- **binwalk** is pinned to the v2.3.4 tag (commit `cddfede795971045d99422bd7a9676c8803ec5ee`,
  asserted at build time) and pip-installed from that exact commit into /opt/pytools. The build applies
  one visible patch to make it run on this image's Python 3.12: `imp` (removed in 3.12) → importlib,
  two files, three call sites — the only diff from upstream. Runtime dep: capstone. Why v2.3.4: it is
  the last Python release; v3 was rewritten in Rust and ships no prebuilt binary (cargo-install only);
  PyPI is stuck at 2.1.0; binwalk.org served unrelated (poisoned) content on 2026-11-26, so GitHub is
  the only source we trust. Verified on 3.12 in an isolated venv before baking (real ELF scan, exit 0).
- **Egress split** applies to every class: own sites + home LAN scan from the workstation; external
  client targets scan from the dedicated scanbox (fixed, logged IP).
