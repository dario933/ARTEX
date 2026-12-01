---
name: ad-surface
description: "Invoke this skill for surface-level Active Directory and Windows checks from a network vantage: SMB share enumeration, Kerberoast-adjacent AS-REP and constrained-delegation recon, and BloodHound collection (collect-only) with the baked Impacket CLIs, bloodhound-python, and smbmap. Surface level only — deep AD attack-path engineering and Kerberos-deep work are out of scope by decision."
---

# AD / Windows — Surface-Level Recon

This is the **surface** lane. From a network vantage (or a single in-scope Windows
credential), enumerate what is reachable and what a domain principal can see, then
stop at the authorization decision. **Deep Active Directory is out of scope by
decision (Dario 2026-11-26)**: no BloodHound attack-path engineering against a live
graph, no Kerberoast/Kerberos-deep exploitation, no DCSync, no credential dumping
beyond what the scoped credential is already permitted to read. Surface means
enumeration + collection, reported, not escalated.

## Boundaries

- **Surface only.** Enumerate shares, list domain users/groups the principal can read,
  collect AD objects into BloodHound, identify AS-REP-roastable and constrained-delegation
  accounts. Do not exploit: no psexec/DCRDP remote execution, no secretsdump of a DC's
  SAM/LSA, no DCSync, no Kerberoast TGS requests beyond the passive "this account has
  `dmsnsvc`-style service accounts" *observation* that collection already gives you.
- **Read-only where it can be.** A credential that can write (modify ACLs, reset
  passwords) is itself the finding — report it and stop.
- **Collect-only BloodHound.** `bloodhound-python` runs in collection mode against an
  in-scope domain only, with the scoped read-only credential, and the JSON is captured
  as evidence — it is not fed into a live attack-path solve. If a graph build is needed
  for the report, build it offline against the collected JSON and state that.
- **Responder is NOT baked** (known gap, see `THIRD_PARTY_NOTES.md`). LLMNR/NBT-NS/MDNS
  poisoning is a *listener*, not a destructive action, and would be used **in
  non-destructive listen-only mode** if/when responder is installed per-engagement.
  It is not in the image today; do not report it as available.

## Tools (baked)

| Tool | What it does here | Command |
|---|---|---|
| **smbmap** | SMB share + permission enum from a network vantage (no domain cred needed for anonymous/NTLM shares) | `smbmap -H <host> -u <user> -p <pass>` (or anonymous) |
| **bloodhound-python** | AD object collection (ACL, DCOM, LocalAdmin, RDP, Session, …) from a scoped principal (writes JSON files only) | `bloodhound-python -d <domain> -c All -u <user> -p <pass> -ns <dc-ip> -dc <dc-fqdn>` |
| **Impacket** (60+ CLIs, in `/opt/pytools`) | The AD surface primitives: `GetNPUsers` (AS-REP roast recon), `secretsdump` (only where cred-permitted), `psexec`/`wmiexec` (out of scope here — noted, not run), `netrecon`/`samrdump` for SAMR-level read enum | `GetNPUsers.py <domain>/<user> -dc-ip <dc> -request-all` |

## Checklist

### 1. Share and service surface (no domain cred required)

- [ ] `smbmap -H <host>` anonymous: which shares are visible, which allow
  `R/W` or `R` for `Everyone`. A `C$/IPC$`/`ADMIN$` with write for anonymous is a finding.
- [ ] `smbclient -L <host> -N` for the raw share list as a cross-check.
- [ ] Which SMB dialects are offered (SMBv1 present = finding by itself).

### 2. Domain recon from a scoped principal

- [ ] `netrecon.py`/`secretsdump.py` in read mode: domain, netbios, DC, user count,
  the principal's group membership. Quote the exact output.
- [ ] `GetNPUsers.py <domain>/<user> -request-all -dc-ip <dc>`: list AS-REP-roastable
  accounts (no pre-auth). These are *named* in the report as "roastable if an AS-REP
  were requested" — the request itself is a separate, scope-gated step, not run here.
- [ ] Constrained/delegated service accounts observable from the collected set:
  `servicePrincipalName` present on a non-DC account = a finding lead.

### 3. BloodHound collection (collect-only)

- [ ] `bloodhound-python -d <domain> -c All -u <user> -p <pass> -ns <dc-ip> -dc <dc-fqdn>`
  (`-ns` takes the DC/DNS IP; `-dc` takes the DC hostname/FQDN, not an IP;
  `bloodhound-python` writes JSON files by default with no `-n` flag). Wait for
  the collection to complete; quote the object counts it reports (users, groups,
  sessions, localadmins).
- [ ] The resulting `*-bloodhound.json` is the evidence artifact. It is **not** loaded
  into a live solver for attack-path exploitation in this lane; if a path is needed for
  the report, it is derived offline and labeled as such.

### 4. Responder (NOT baked — listen-only, if/when installed)

- [ ] **Not available in the image.** If a scope genuinely needs LLMNR/NBT-NS/MDNS
  poisoning and the operator installs responder per-engagement, run it **listen-only,
  non-destructive**: it passively answers a poisoned name and captures the NTLMv2 the
  victim offers. It does not modify the target. Document the capture as a finding
  ("this host will hand an NTLM hash to a poisoned LLMNR responder"), do not crack or
  replay it here. Until then, this line stays a documented gap, not a capability.

## Evidence standard

Each finding states: host/DC, the exact command, the exact response excerpt
(credential values redacted to the last 4 chars), the AD object or share that caused it,
and the one concrete action the exposure permits. "Share writable by Everyone",
"account AS-REP-roastable", and "non-DC account with a servicePrincipalName" are
separate findings with separate severities. An AccessDenied on a domain read is the
baseline, not a finding. Deep-AD conclusions (attack paths, privilege chains) are
**not** produced by this lane — state that explicitly and hand any path-engineering to
the (out-of-scope) deep-AD decision.
