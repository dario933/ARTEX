---
name: mcp-config-review
description: Review a redacted MCP configuration export offline.
---

# MCP configuration review (offline)

## Boundaries

Operator-initiated artifact review only. No target or running server is needed. Do not look for configs, open credentials, invoke commands from the export, connect to URLs, call MCP tools, or follow up with active testing. Without an operator-supplied export, report **not assessed**. Do not paste config data into chat or commands.

## Checklist

1. The operator supplies a **redacted projection** (UTF-8 JSON): `mcpServers` is the sole top-level field. Preserve server order and, for each entry, exactly one of `url` or `command` and the original `autoApprove` / `alwaysAllow` lists if present. Replace command strings and server names with labels; for URLs preserve the original scheme, use a dummy host, and discard user information, path, query and fragment. Omit environment, arguments, headers and other fields. If the client represents approvals or transports differently, this lane does not apply; do not translate them into absent or empty fields.
2. The operator runs the shipped checker against that export. From the compose host, using an already prepared local file:

   ```sh
   docker exec -i artex-artex-1 python3 -IB /app/skills/mcp-config-review/check.py < redacted-mcp.json
   ```

3. The report numbers entries in input order, starting at 1. `HTTP_URL` means the declared endpoint uses HTTP, including localhost; prefer HTTPS across trust boundaries. `WILDCARD_APPROVAL` means either approval list contains the literal `*`; verify the client's semantics and narrow automatic approvals. Neither rule proves an exposure or that a permission was used.

## Evidence standard

Record only the checker output and exit code. `1/review` means one or both rules matched; `0/no_matches` means neither matched in the supplied projection, **not** that the client or its permissions are secure. `2/incomplete` means the input did not qualify; do not publish a negative result. No partial findings are emitted for an invalid export. Limits: 64 KiB, 1–128 entries, five seconds for input and checking. Effective permissions, TLS negotiation, command safety and other clients' policy formats are not tested.
