---
name: identity-entra-oauth
description: "Invoke this skill for Microsoft identity reconnaissance from Linux: Entra ID (Azure AD) tenant/identity-governance/PIM enumeration with roadrecon (azgather, iggather, pimgather) and network-active read-only Active Directory Certificate Services discovery with certipy find (live LDAP/RPC/HTTP enrollment requests; observable to the DC/CA). Recon/assessment only — the lane holds no token-attack tooling (roadtx cut on purpose) and the abuse subcommands (roadrecon gather/dump, certipy forge/relay/req) are forbidden by this skill. Built 2026-11-28; design ACCEPTED by Yoshi."
---

# Identity — Entra ID / OAuth / ADCS Recon

This is the **identity recon** lane. It covers the 2026 identity attack surface
(CISA AA26-237A, SlashID, DeepStrike): Entra ID tenant structure, application/OAuth
consent surface, Identity Governance and Privileged Identity Management
misconfigurations, and AD CS discovery. **Recon and assessment only** — the lane
enumerates and reports; it does not obtain, forge, relay, or escalate tokens or
certificates.

## Boundaries

- **Recon only.** `roadrecon azgather` / `iggather` / `pimgather` with a scoped
  Entra credential or application registration. The gathered JSON is the evidence
  artifact.
- **Forbidden subcommands** (the skill refuses them, the report states why):
  `roadrecon gather`/`gatherall`/`dump*` (bulk export beyond the three recon
  modules), `roadrecon auth` **used for token acquisition/attack** — it is
  allowed *only* as the one-time bootstrap that turns the owner-provided scoped
  Entra credential into the token file `azgather`/`iggather`/`pimgather` consume
  (`-f` / `--tokens-stdin`); nothing beyond that scope credential, ever. And
  `certipy forge`/`relay`/`req`/`auth` (certificate abuse, NTLM relay,
  authentication — all attack, not recon). `certipy find` is the only certipy
  subcommand this lane runs.
- **No Windows tooling in the default lane.** No wine, no Rubeus, no ADConnectDump
  (that is extraction, not enumeration). If an engagement genuinely needs a
  Windows-vantage identity check, it is a per-task owner decision, documented in
  THIRD_PARTY_NOTES.md — not a default capability.
- **Credentials are the finding.** A scoped credential that can read PIM
  assignments it should not see, or enumerate a tenant's application secrets, is
  itself the report — stop there. Do not chain toward a higher-privileged token.
- **Read-only, but network-active, ADCS.** `certipy find` is not a passive
  scan: it performs **live LDAP, MS-DRSR/RPC, and HTTP enrollment
  requests** against the domain controller and CA to enumerate templates and
  CA capabilities. It sends no certificate request and modifies nothing, but it
  *is* active network traffic to the DC/CA — treat a `certipy find` run as an
  observable, logged engagement, not a silent enumeration.

## Tools (baked)

| Tool | What it does here | Command |
|---|---|---|
| **roadrecon** (in `/opt/p1venv`, on PATH) | Entra ID recon: application registrations, OAuth consent grants, service principals, groups, Identity Governance, PIM registrations — the exact recon CISA AA26-237A ran | `roadrecon azgather -f <TOKENFILE>` (token file from a prior scoped `roadrecon auth`, or `--tokens-stdin`) / `roadrecon iggather …` / `roadrecon pimgather …` |
| **certipy** (in `/opt/p1venv`, on PATH) | **Network-active** AD CS discovery (LDAP/RPC/HTTP enrollment; read-only — requests no certificate, modifies nothing): CA/AD configuration, vulnerable certificate templates (ESC1–ESC13), misconfigurations | `certipy find -u <user> -p <pw> -dc-ip <ca-ip> -dc-only` (`-dc-host` for a hostname; `-dc-only` is the default scope) |

Both are pinned in the Dockerfile (`roadrecon==2.0.0`, `certipy-ad==5.1.0`,
`roadlib==1.7.0`) in their own venv `/opt/p1venv` on the image's Python 3.12.

**Not baked, by decision:** roadtx (token attack/transaction side; also broken on
3.12 — it imports `signxml` → `OpenSSL.crypto.verify`, removed from modern
pyOpenSSL), kerbrute (source-only; password-attack risk), NetExec
(post-exploitation deps), AzureHound (redundant with roadrecon), ADConnectDump
(extraction, not recon), Rubeus (Windows-only).

## Checklist

### 1. Entra tenant surface (roadrecon azgather)

- [ ] Application registrations: which exist, which have `allowPublicClient`,
  which carry client secrets (presence — never values), which have
  `allowofflineaccess`. A public-client app with delegated high-privilege scopes
  is a finding.
- [ ] OAuth consent: user-consented application grants (`userConsentAppConsent`)
  — consent-grant fatigue is the 2026 vector. Count and name the top grants.
- [ ] Service principals with federated credentials or certificate-based auth.
- [ ] Group composition for high-value groups (Domain Admins-equivalent in cloud:
  Global Reader / Privileged Role Administrator memberships).

### 2. Identity Governance + PIM (roadrecon iggather / pimgather)

- [ ] Access reviews and lifecycle workflows that are configured but disabled.
- [ ] PIM: which roles have eligible assignments, which are active (persistent),
  whether self-service activation is on, whether approval is required. A
  Privileged Role Administrator with self-activation and no approval is a
  critical finding.
- [ ] Cross-tenant access settings: inbound trusts that widen the effective
  identity surface.

### 3. AD CS discovery (certipy find)

- [ ] CA list and capabilities: which CAs are online, their CA types, and
      `Enforce Edocuments`.
- [ ] Vulnerable templates: the ESC findings certipy reports (ESC1 write-to-any,
      ESC5 manage+client auth, ESC7 low-priv escrow, ESC8 manage on a high-value
      template, …). Each ESC hit is a separate finding with the template named.
- [ ] CA misconfigurations: weak hash, long validity, missing domain SAN
      restrictions. Report each as its own finding with the exact certipy line.

### 4. Assessment (what the exposure permits — not executed)

- [ ] For each finding, one concrete statement of the capability it implies
      ("template ESC1+client-auth with write permission for a standard user
      permits a valid domain certificate for any user"). **Do not exercise it.**
      The report is the deliverable; the attack is out of this lane's scope.

## Evidence standard

Each finding states: the Entra tenant or CA, the exact command, the exact output
excerpt (secrets/tokens redacted to presence-only, never values), the identity
object or template that caused it, and the one concrete capability it implies.
"App with public client + user.read.all delegated", "PIM self-activation on
Privileged Role Administrator without approval", and "template ESC1 with
write-to-any" are separate findings with separate severities. An AADSTS
error on a scoped read is baseline noise, not a finding. Token abuse, certificate
forgery, and Kerberos token play are **not** produced by this lane — state that
explicitly and hand any such request to the owner as a scope decision.
