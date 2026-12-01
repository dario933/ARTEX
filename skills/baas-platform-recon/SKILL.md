---
name: baas-platform-recon
description: "Invoke this skill when the target is an application built on a backend-as-a-service platform (Base44, Supabase, Firebase, Vercel/Netlify functions, Appwrite, PocketBase) and the access-control questions are about the platform's generated endpoints, anonymous keys, row-level rules, storage buckets and serverless functions rather than a hand-written API."
---

# BaaS Platform Recon and Access Control

Apps on Base44/Supabase/Firebase expose a generated data API in front of the database. The classic failure is that the client key is public by design and the *data rules* were never written, so anyone with the key can read or write the tables directly. Find the key, find the entity surface, then test the rules — never assume the UI reflects the policy.

## Boundaries

- Public client keys (anon key, API key in JS bundle) are in scope because they ship to every browser; do not treat finding one as a breach by itself.
- Service-role/admin keys are out of scope for exploitation: if one is exposed, report it and stop.
- Write probes: only create records you own and delete them after. No mass writes, no overwriting existing records, no deletes of anything you did not create.
- Auth flows: use accounts you registered, never existing users.

## Checklist

### 1. Identify the platform and the key

- [ ] Fingerprint: response headers, `/api/apps/<id>`, `supabase.co`, `firebaseio.com`, `base44`, `*.vercel.app` function routes, `__NEXT_DATA__`, source maps.
- [ ] Run baked Playwright proxy harvester + custom BaaS templates first (records all requests to ARTEX traffic store):
  `spa-recon --url <URL> --click-nav --out spa.json` and `nuclei -u <URL> -t /opt/nuclei-custom/baas-base44-anon-entities.yaml -t /opt/nuclei-custom/baas-supabase-postgrest-open.yaml -t /opt/nuclei-custom/cors-credentials-reflection.yaml`.
- [ ] Pull JS bundles and grep for: `apiKey`, `anonKey`, `supabaseUrl`, `appId`, `base44`, `functions.invoke`, `serviceKey`, `sk_`, `eyJ` (JWT).
- [ ] Decode any JWT found: `iss`, `aud`, `role`, `exp`, `ref`. A `role: anon` JWT is the normal public key; a `role: service_role` is a critical exposure.

### 2. Map the generated data surface

- [ ] Base44: `/api/apps/<appId>/entities/<Entity>`, `/api/entities/*`, `/api/functions/<name>`, plus the app's own `/api/*` routes.
- [ ] Supabase: `GET /rest/v1/` with the anon key lists tables; `GET /rest/v1/<table>?select=*&limit=1` tests policy; `POST /auth/v1/signup` for a test account.
- [ ] Firebase: `/.json` reads on the database root, `/identitytoolkit` for auth, storage bucket listing.
- [ ] Pull the entity/model list from the client bundle (schema names are shipped) rather than brute-forcing names.

### 3. Test the rules, per entity, per verb

- [ ] Anonymous read: `GET` with the public key only. Record status, row count, and whether rows belong to other users.
- [ ] Anonymous write: `POST` a record you own, then `PATCH`/`PUT` **your own** record, then `DELETE` it. Confirm cleanup.
- [ ] Cross-user write: with an authenticated low-privilege account, attempt to update a record owned by a different user — stop at the authorization decision, do not mutate real data. A `200` from a dry-run shape (e.g. update with an empty body or an ignored field) still proves the policy is missing.
- [ ] Field-level: update only a privileged field (`role`, `verified`, `plan`, `owner`, `credits`) on your own record.
- [ ] Bulk endpoints: `POST` with an array, `/bulk`, `/batch`, `/upsert`, `/count` — these are commonly unprotected even when single-record routes are not.
- [ ] Query features: `select=*`, filters, `order`, `limit`, `offset`, `count=exact` — unrestricted aggregate/count is an unauthenticated read of metadata and often of rows.

### 4. Functions and storage

- [ ] Serverless functions: enumerate names from the bundle, call each with `GET` and with a body shaped as the client sends it, no auth and low-priv auth.
- [ ] Storage: bucket listing, object URL without token, predictable object paths, public read of private uploads.
- [ ] Platform metadata endpoints: `/health`, `/status`, `/version`, `/api/config`, `/runtime-config`, `/.well-known/*` — these frequently leak build, environment or integration state into production.

## Evidence standard

For each finding: entity or function name, verb, exact request with the key in use (public key may be quoted; never quote a service key), response excerpt with row count and whether the data belonged to another principal, and what you deliberately did not touch. Unauthenticated write and unauthenticated read of other users' rows are separate findings with separate severity. A public key alone is not a finding; a missing policy behind it is.
