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

1. **wpscan 3.8.28** — the defect is **recipe-level, not a one-flag model slip**
   (corrected from the first write-up, which blamed a hallucinated flag): the
   `skills/wordpress-recon/SKILL.md` Phase 5 recipe was written against the pre-3.0
   API. Verified `invalid option` in the baked 3.8.28 for `--useragents` (recipe),
   `--plugins_vulns` (recipe), `-e …up…` (`up` is not an enumerate specifier; the real
   set per `wpscan --hh`: `u` user-IDs with ranges, `ap`, `vp`, `vt`, `at`, `t`, `tt`,
   `cb`, `dbe`, `m`), and `-u/-p` auth (`-u` is the URL flag; auth is
   `--http-auth user:pass`). The worker followed the stale recipe and additionally
   hallucinated `--detection-timeout` (3.8.28 has `--detection-mode`),
   `--max-wp-threads` (not a flag), burning the lane. **Fixed 2026-11-27 (both parts):**
   (a) Phase 5 rewritten to real 3.8.28 flags with `wpscan --hh` named as the
   authoritative source; (b) `tools/wpscan` dry-parse guard — the wrapper re-runs the
   argument list through the binary's own optparse under `--hh` (parse only: no target
   requests, no vuln API calls, no WPVulnDB update) and fails fast (rc=2) with
   wpscan's exact error text, so a confabulated flag can never reach a real scan. A
   same-day peer review (Yoshi/OpenClaw via A2A, lane-work-artex-wpscan-guard)
   reproduced and fixed three real defects in the first draft, all re-verified:
   (i) wpscan prints `Scan Aborted: …` to **stdout** — the draft captured stderr only
   and would have shipped an empty diagnostic; (ii) the `--hh` preflight still honors
   `--output` and would truncate the caller's output file with 13,951B of help text —
   the guard now appends `--output /dev/null` (last-wins, verified) and the real run
   uses the original unmodified args; (iii) the build receipt asserted only a
   substring a broken state could also emit — it now asserts rc=2 plus the exact
   `invalid option` line (a missing binstub cannot satisfy that) and the valid case
   starts with `--url` so it exercises the wrapper's dry-parse branch, not the
   pass-through. The review also corrected the recipe: `--http-auth` is **HTTP Basic**
   auth (not a `wp-login.php` app login), a WordPress session goes via
   `--cookie-string`, and `vp`/`vt` vulnerability data requires `--api-token`
   (enumeration alone lists versions but does not resolve CVEs). Design note: the
   first guard draft was a hand-extracted allowlist and false-rejected `-e` (its
   `OptMultiChoices.new` registration is multi-line and missed the source regex); the
   dry-parse design is maintenance-free because the validator IS the installed binary
   — it cannot drift from an upgrade or lose optparse-only aliases (`--ua`, `--rua`,
   `--stealthy`) that the `--hh` render omits. Verified in-container (12 cases): valid
   recipe args pass through to a real scan; `--detection-timeout`, `--useragents`,
   `--plugins_vulns`, `-e up`, `-u/-p` each rejected rc=2 with the exact wpscan error;
   `--http-auth`/`--cookie-string` pass; user `--output` file untouched by the dry
   parse; `--` terminator, missing-URL, `@file` and negative-number tokens handled by
   optparse; `--version`/`--hh` pass through.
2. **ZAP 2.17.0 via `zap-cli`** — ZAP's default main proxy binds **8080**, and the ARTEX
   Go server in the same container already owns **8080** → `Failed to start the main
   proxy: java.net.BindException Address already in use` (rc≠0) on *every* ZAP scan run
   in-container. Deterministic, 100%-reproducible (clean repro on example.com). **Fixed
   2026-11-27:** `tools/zap-cli` now auto-picks a free TCP port at invocation
   (`free_port()`, bound then released) and passes it to ZAP via
   `-config proxy.port=<free>` in the `-cmd` path; verified live in-container —
   `zap-cli -t https://example.com --scan-type baseline` completed (rc=0, "Writing
   results"). **Rebuild pending** (fix currently `docker cp`'d into the live container
   only; `artex:local` rebuild + swap is the release step).

Working in the same drill (real output, not just banners): testssl.sh (full TLS report),
nmap (port sweep: 80/443/2052-2087 Cloudflare proxy + nginx), dig, bbot (passive subs),
curl/httpx. Findings produced: 4 low-severity (HSTS incomplete, no CSP, robots.txt
surface disclosure, DMARC quarantine-not-reject).

Cloud/AD tools (prowler, scout-suite, checkov, pacu, smbmap, bloodhound-python) were
**N/A** for this target (no cloud creds / no AD in scope) — recorded, not run.
