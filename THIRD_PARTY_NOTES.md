# Third-Party Tool Notes

Attribution, licenses, and provenance for third-party tools baked into the ARTEX image.
External-facing docs stay capability-level (no tool names) per Dario's IP rule; this file
is internal bookkeeping for the bake itself.

## CyberStrikeAI tool merge (2026-11-27)

Tool parameter knowledge and the missing binaries were borrowed from the open-source
**`Sycun/CyberStrikeAI`** fork (Apache-2.0), pinned at commit
`b3a9ed78916697c38c184f0f456fe41870656ffa` (2026-11-26). What was taken: the tool
catalog's parameter schemas (mirrored into the English SKILL.md playbooks) and the
binaries ARTEX did not already bake. What was **not** taken (per Dario): their
orchestrator prompt, the Pi agent runtime, the SQLite/React stack. Apache-2.0 permits
the borrow; attribution lives here and in the merge commit message. Never present these
tools as ARTEX's own.

## Baked tools, pins, and licenses (2026-11-27)

| Tool | Pin | Source | License | Notes |
|---|---|---|---|---|
| prowler | 5.52.0 | PyPI `prowler` | MIT | AWS/GCP/Azure posture; venv `/opt/pycloud` |
| scout-suite | 5.14.0 | PyPI `scoutsuite` (no hyphen — the hyphenated name is a dead/squatted slot) | Apache-2.0 (NCC Group) | CLI is `scout`; venv `/opt/pyiacc` |
| checkov | 3.4.11 | PyPI `checkov` | Apache-2.0 (Prisma) | IaC misconfig; venv `/opt/pyiacc` |
| pacu | 1.7.0 | PyPI `pacu` | Apache-2.0 (Ruber) | AWS misconfig; version flag is `--version` (the CyberStrikeAI YAML's `-V` does not exist); venv `/opt/pacu` |
| smbmap | 1.10.8 | PyPI `smbmap` | BSD-3-Clause | No `--version` flag; `pip show` is the version receipt |
| bloodhound | 1.9.0 | PyPI `bloodhound` (Dirk-jan Mollema et al.) | MIT | CLI is `bloodhound-python`; this is the **ingestor/collector**, not the BloodHound CE "jar" (no CE collector jar is published; the CE collector is the C# `SharpHound`, GPL-3.0, Windows-only) |
| wpscan | 3.8.28 | rubygems `wpscan` gem, sha256 `d076ce46…55fa7eb54` | GPL-2.0-or-later | Ruby 3.1.2 (bookworm base) + `ruby-dev` + build libs; 4.x needs Ruby ≥3.3 so 3.8.28 is the newest the base can run |
| ZAP | 2.17.0 | GitHub `zaproxy/zaproxy` release v2.17.0, `ZAP_2.17.0_Crossplatform.zip` sha256 `94c8f767…2d61fbff0` | ZAPL (OWASP) | Standalone zip, no bundled JRE — runs on the image's Java 17. **Deviates from the newer weekly D-2026-11-25 build, which requires Java 21** (the image has 17); 2.17.0 is the newest stable tag that runs on 17 |

## Known gaps (not baked, and why)

- **Responder** — not in the image. The PyPI `responder` name is squatted/unmaintained;
  the real project (`SpiderLabs/Responder`) is Python-2-only and GPL-3.0, and the
  maintained `go-responder` fork ships no usable license for redistribution. It is a
  network **listener** (LLMNR/NBT-NS/MDNS), and where it is used it is used
  non-destructive, listen-only. Install per-engagement if a scope needs it; the
  `skills/ad-surface` playbook records it as a documented gap, not a capability.
- **az** (Azure CLI) — not in the CyberStrikeAI fork; remains a gap (Azure's official
  install if/when Dario wants it).
- **kubectl** — still not baked (see `TARGET_CLASSES.md` notes; `dl.k8s.io` 404s).
- **BloodHound CE collector jar** — does not exist as a published artifact; the
  `bloodhound` pip package (ingestor) is what is baked. A CE graph build would need
  `SharpHound` on a Windows box, which is out of scope for this image.

## Verification receipts (2026-11-27, in-container on the pre-merge image python 3.12.16)

- `prowler --version` → `Prowler 5.52.0` (exit 0)
- `checkov -v` → `3.4.11` (exit 0)
- `scout -v` → `Scout Suite 5.14.0` (exit 0)
- `pacu --version` → `Pacu 1.7.0` (exit 0)
- `smbmap` → `pip show` `Version: 1.10.8`; `-h` prints usage (exit 0)
- `bloodhound-python -h` → prints usage (exit 0)
- `wpscan --version` → `Version 3.8.28` (exit 0)
- `zap.sh -h` → prints full option set (exit 0)

Final in-container receipts on the rebuilt image: see the merge commit / build log.

## Live-drill defects (2026-11-27, task #5 against inboxguards.com, owner-authorized)

Version-banner receipts (`--version` / `-h`) pass, but a real end-to-end run exposed two
tools that fail at *execution* time. The banner check is necessary, not sufficient — a
live drill is required before any tool is called "shipped".

1. **wpscan 3.8.28** — the ARTEX WordPress-recon recipe passes `--detection-timeout`,
   which 3.8.28 does not accept: `Scan Aborted: invalid option: --detection-timeout`
   (rc=1). 3.8.28's flag is `--detection-mode` (or the flag must be dropped). Fix lives
   in the `skills/wordpress-recon/SKILL.md` recipe, not the binary. **Unfixed.**
2. **ZAP 2.17.0 via `zap-cli`** — ZAP's default main proxy binds **8080**, and the ARTEX
   Go server in the same container already owns **8080** → `Failed to start the main
   proxy: java.net.BindException Address already in use` (rc≠0) on *every* ZAP scan run
   in-container. Deterministic, 100%-reproducible (clean repro on example.com). The
   `tools/zap-cli` shim must override ZAP's proxy port (or run headless with a free port)
   before any in-container ZAP scan can complete. **Unfixed.**

Working in the same drill (real output, not just banners): testssl.sh (full TLS report),
nmap (port sweep: 80/443/2052-2087 Cloudflare proxy + nginx), dig, bbot (passive subs),
curl/httpx. Findings produced: 4 low-severity (HSTS incomplete, no CSP, robots.txt
surface disclosure, DMARC quarantine-not-reject).

Cloud/AD tools (prowler, scout-suite, checkov, pacu, smbmap, bloodhound-python) were
**N/A** for this target (no cloud creds / no AD in scope) — recorded, not run.
