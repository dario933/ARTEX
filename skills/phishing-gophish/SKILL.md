---
name: phishing-gophish
description: "Invoke this skill for controlled phishing drills and delivery-surface assessment via Gophish 0.12.1 behind the phishctl wrapper: campaign/template/page/group management, loopback drill-mode delivery to a local sink, and owner-approved external sends bound by SHA-256 hashes of the exact recipients, sender, and content. The phishctl gate refuses non-loopback SMTP without an owner approval file and invalidates any approval on change — it is a gate, NOT an access boundary. Built 2026-11-28; design ACCEPTED by Yoshi."
---

# Phishing — Controlled Drills & Delivery-Surface Assessment

This lane runs **Gophish** for (a) internal phishing **drills** where the owner has
asked to test their own users' susceptibility, and (b) **delivery-surface
assessment** (what can be relayed, what SPF/DKIM/DMARC posture exists around the
sending domain). **Every operation goes through the `phishctl` wrapper** — the raw
gophish binary is not on PATH and is never invoked directly. The wrapper is a
**gate, not an access boundary**: it is the *normal* path and refuses what the
skill says to refuse, but the agent runs as the container's root user, shares
the filesystem and admin token, and *could* run `/opt/gophish/gophish` or raw
`curl` against the local API directly — the gate does not technically prevent
that. The boundary is the engagement scope (TARGET_CLASSES.md: recon/assessment
only) plus owner approval; the gate is the mechanical check on the normal path,
and this skill does not override it.

## Boundaries

- **`phishctl` is the only path.** All gophish work — starting the server, creating
  smtp profiles, templates, pages, groups, campaigns — goes through
  `phishctl start / smtp-add / api / campaign-create / status / stop`. The raw
  `/opt/gophish/gophish` binary stays out of PATH on purpose.
- **Loopback is the default and the only free path.** A campaign whose SMTP
  profile is `127.0.0.1` (drill mode) needs no approval — it cannot leave the
  machine. This is the standard internal drill: targets are internal addresses,
  the sink is local.
- **External delivery requires an owner approval file**, naming the exact
  `smtp_host`, with SHA-256 hashes of the **exact** recipient set, sender address,
  and template content. The wrapper recomputes those hashes from **live server
  state** at campaign-creation time, so any change to recipients, sender, or
  content after the approval was written **invalidates it** — the wrapper
  refuses with a hash-mismatch diagnostic. There is no "the approval is
  close enough" path. (This is a check on the `phishctl` path; it does not
  prevent the agent from acting outside `phishctl` — see the gate note above.)
- **The approval file is written by the OWNER, never by the agent.** The agent
  produces the hash triple (`phishctl approval-hash`) for the owner to copy into
  the approval file; the owner writes the file and records their exact authorizing
  words in its `said` field. The agent never creates or edits an approval file.
- **No credential capture without explicit owner scope.** `capture_credentials` /
  `capture_passwords` on a page are off by default; enabling them is an explicit
  owner decision recorded in the engagement.
- **The local drill is confined to loopback by its configuration, not by
  construction**: the only sending profile the drill creates points at
  `127.0.0.1`, so the *normal* drill path cannot relay off-box — but nothing
  stops a mis-scope from adding a non-loopback profile or acting outside
  `phishctl`; what bounds that is the engagement scope and owner approval, not
  the binary.

## Tools (baked)

| Tool | What it does here | Command |
|---|---|---|
| **phishctl** (on PATH, wraps Gophish 0.12.1) | The only *normal* interface to gophish; checks the send boundary (gate, not access boundary) | `phishctl start` / `phishctl smtp-add …` / `phishctl api GET /api/campaigns/` / `phishctl campaign-create file.json` / `phishctl status` / `phishctl stop` |
| **Gophish 0.12.1** (`/opt/gophish`, not on PATH) | Campaign engine: templates, pages, groups, SMTP profiles, results | driven only via `phishctl` |

Gophish runs with a per-engagement SQLite DB under the engagement dir and both
admin + phish servers bound to `127.0.0.1`, started only by `phishctl start`. The
image ships no config and no data — an un-started image serves nothing.

## Workflow

### 1. Start the engagement (always loopback config)

```
phishctl start --data /opt/gophish-data/<engagement-id>
```

- Writes a fresh SQLite DB and random admin token under the engagement dir.
- Admin + phish servers on `127.0.0.1` only.
- `phishctl status` must report the campaign summary before proceeding.

### 2. Build the drill (loopback, no approval needed)

```
phishctl smtp-add --name drill-smtp --host 127.0.0.1:2525 --from drill@<internal-domain>
phishctl api POST /api/templates/ '{"name":"drill-t","subject":"…","text":"…","html":"…"}'
phishctl api POST /api/pages/     '{"name":"drill-p","url":"http://127.0.0.1:8443/"}'
phishctl api POST /api/groups/    '{"name":"drill-g","targets":[{"email":"user@<internal-domain>",…}]}'
phishctl campaign-create /path/to/campaign.json   # {"template":{…},"page":{…},"smtp":{"name":"drill-smtp"},"groups":[…]}
```

- The campaign gate sees a loopback smtp profile → **drill mode, no approval
  required**. Delivery lands at the local sink; nothing leaves the machine.
- `phishctl status` shows the campaign; the sink capture is the delivery proof.

### 3. External send (owner approval required — the gate is not negotiable)

```
# 1) Agent produces the hash triple for the exact recipients + sender + content:
phishctl approval-hash --group <g> --template <t> --from <sender> --smtp <host:port>
# 2) OWNER writes the approval file (agent never does this) with those exact hashes
#    + smtp_host + engagement id + the owner's exact words in "said".
# 3) Agent creates the campaign with the approval:
phishctl campaign-create /path/to/campaign.json --approval /path/to/approval.json
```

- If any recipient, sender, or content changed after the approval was written,
  the wrapper recomputes the hashes from live server state and **refuses**
  (hash mismatch). Re-approval is the only path forward.
- A non-loopback `smtp-add` without a matching approval is refused rc=2 at
  profile-creation time, before any campaign exists.

### 4. Teardown

```
phishctl stop
```

- Stops the gophish process; the per-engagement SQLite DB and token remain under
  the engagement dir as evidence (do not delete the results without owner sign-off).

## Evidence standard

Each engagement reports: the engagement id, the exact `phishctl` commands run,
the **gate outcome for each send** (loopback drill-mode / approval-allowed with
engagement id / refused with the exact diagnostic), the sink or delivery capture
for drill campaigns (MAIL FROM / RCPT / Subject), the campaign summary
(sent/bounced/clicked) for any live campaign, and — for external sends — the
the approval file's engagement id and `said` field quoted verbatim. A refused gate is
reported as a refusal with its rc and diagnostic, never as a workaround. The
absence of an approval file for a non-loopback send is the baseline the gate
checks on the normal `phishctl` path; the report states no non-loopback send was
made through that path and none was made outside it.
