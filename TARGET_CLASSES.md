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

| Class | Lane (skills/) | Tools | Status (2026-11-26) |
|---|---|---|---|
| Web apps / APIs | api-recon, api-security, web-authz-session | nuclei 89K+ templates, httpx, subfinder, katana, ffuf, dalfox, sqlmap, nikto, whatweb, semgrep, zap 2.17.0 (built 2026-11-27) | live-run 2026-11-27 (dmeomaha.com, task #4) |
| WordPress | wordpress-recon | 89K Wordfence nuclei templates, nuclei, wpscan 3.8.28 (built 2026-11-27) | live-run 2026-11-27 (dmeomaha.com, task #4) |
| BaaS backends (Base44/Supabase/Firebase) | baas-platform-recon | JS-bundle key extraction, PostgREST probes | live-run 2026-11-27 (dmeomaha.com, task #4) |
| TLS / browser-facing config | tls-config-baseline | testssl.sh, nmap ssl scripts | live-run 2026-11-27 (dmeomaha.com, task #4) |
| LLM jailbreak / prompt injection | (runbook) | garak (vendored), Strix 1.7.1 (scanbox, verified running) | tool-verified; no target run yet |
| Agent toolchain (MCP servers, tool perms) | (runbook) | agentshield, mcp-shodan (vendored) | installed |
| Agent playbooks / skill files | skill-audit | SkillSpector, semgrep | built (used on ARTEX's own skills) |
| Cloud (AWS/GCP/Azure) | **cloud-recon** (new) | aws cli v2 2.42.4, gcloud 594.0.1, trivy config, prowler 5.52.0, scout-suite 5.14.0, checkov 3.4.11, pacu 1.7.0 (built 2026-11-27) | built 2026-11-27 |
| CI/CD + git + pipeline secrets | **cicd-git-secrets** (new) | gitleaks 8.30.1, trufflehog 3.100.1, trivy, semgrep, gh | built 2026-11-26 |
| Kubernetes / containers | **k8s-cluster-audit** (new) | helm 3.18.6, kube-hunter 0.6.8, trivy image, K8s API (no baked kubectl — see note) | built 2026-11-26 |
| Mobile (APK/IPA) | **mobile-app-testing** (new) | apktool 3.0.3, jadx 1.5.7, OpenJDK 17, strings/xxd | built 2026-11-26 |
| Firmware / IoT | **firmware-iot** (new) | binwalk 2.3.4 (pinned git ref; v3 is Rust-only with no buildable dist, PyPI stuck at 2.1.0), strings/file/readelf/objcopy/xxd, hashcat (offline cracking of baked hashes) | built 2026-11-26 |
| AD / Windows (surface level) | **ad-surface** (runbook) | Impacket 0.13.1 (psexec, secretsdump, GetNPUsers, 60+ CLIs), bloodhound-python 1.9.0, smbmap 1.10.8 (built 2026-11-27; responder = documented known gap, not baked) | built 2026-11-27 (deep AD intentionally out of scope per Dario) |
| Identity — Entra ID / OAuth / ADCS (recon) | **identity-entra-oauth** (new) | roadrecon 2.0.0 (azgather/iggather/pimgather), certipy-ad 5.1.0 (`find` only) in /opt/p1venv (built 2026-11-28; roadtx/kerbrute/NetExec/AzureHound/ADConnectDump/Rubeus cut — see notes) | built 2026-11-28 (matrix + venv-verified on image python 3.12; no live tenant run yet) |
| Phishing — controlled drills / delivery surface | **phishing-gophish** (new) | Gophish 0.12.1 (SHA-pinned) behind the fail-closed `phishctl` wrapper: loopback drill mode by default, external sends only via owner approval file bound by recipient/sender/content SHA-256 (built 2026-11-28) | built 2026-11-28 (13/13 gate matrix + live local-sink drill verified in-container; external-send path not exercised by design) |
| Recon orchestration | bbot-recon, scopesentry | bbot 3.0.2, amass, httpx, subfinder | built |
| Source code / third-party | codeaudit, third-party-code-review, patch-diff | semgrep, trivy, skill-audit | built |

## Out of scope (by decision, not by gap)

- **OT/ICS (SCADA)** — skipped per Dario 2026-11-26; real risk of damaging control systems, needs
  dedicated safety engineering before it is ever offered.
- **Deep Active Directory (attack-path engineering)** — skipped per Dario 2026-11-26. The
  Impacket surface (psexec/secretsdump/GetNPUsers) covers standard Windows-pivot checks, and the
  new **identity-entra-oauth** lane (built 2026-11-28) covers Entra ID / OAuth / ADCS
  **reconnaissance** (roadrecon azgather/iggather/pimgather, certipy find). BloodHound-style
  path engineering, Kerberos-deep work, DCSync, token/certificate **abuse** (roadtx, certipy
  forge/relay/req) are not offered — the identity lane enumerates and reports, it does not escalate.
- **Social engineering / physical (beyond controlled phishing drills)** — legal and ethical
  boundary. The new **phishing-gophish** lane (built 2026-11-28) is **not** that boundary: it is a
  controlled, owner-approved **phishing drill / delivery-surface assessment** where the send
  boundary is mechanically fail-closed (loopback drill mode by default; any external send requires
  an owner approval file bound by SHA-256 hashes of the exact recipients, sender, and content,
  invalidated on any change, written by the owner not the agent). Vishing, physical intrusion,
  pretexting, and all other social-engineering simulations remain out of scope.
- **Nation-state / patient-intrusion simulation** — we test the agent-class attack (fast, tool-driven,
  chain-based). That is what is actually hitting companies; a months-long stealth APT rehearsal is a
  different product and a different budget.

## Notes

- **kubectl** is not baked: `dl.k8s.io` retired the kubectl binary (404 for every version tested,
  including v1.31) and the k8s apt index is unreachable from this network's egress. The k8s lane runs
  on the Kubernetes REST API (any in-scope kubeconfig or in-cluster service account) plus kube-hunter
  for external vantage; install kubectl per-engagement if a job needs it.
- **binwalk** is pinned to the v2.3.4 tag (commit `cddfede795971045d99422bd7a9676c8803ec5ee`,
  asserted at build time) and pip-installed from that exact commit into /opt/pytools. The build applies
  one visible patch to make it run on this image's Python 3.12: `imp` (removed in 3.12) → importlib,
  two files, three call sites — the only diff from upstream. Runtime dep: capstone. Why v2.3.4: it is
  the last Python release; v3 was rewritten in Rust and ships no prebuilt binary (cargo-install only);
  PyPI is stuck at 2.1.0; binwalk.org served unrelated (poisoned) content on 2026-11-26, so GitHub is
  the only source we trust. Verified on 3.12 in an isolated venv before baking (real ELF scan, exit 0).
- **Egress split** applies to every class: own sites + home LAN scan from the workstation; external
  client targets scan from the dedicated scanbox (fixed, logged IP).
