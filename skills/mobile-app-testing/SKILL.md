---
name: mobile-app-testing
description: "Invoke this skill when the target ships a mobile application (Android APK, Android AAB, iOS IPA) and the questions are client-side and client-to-backend: hardcoded keys and endpoints, insecure local storage, the app's own crypto and certificate pinning, deep-link and export-handler surface, and the backend API the app talks to. Static analysis plus the app's own network behavior; no device farm required for the first pass."
---

# Mobile Application Testing (APK / IPA)

A mobile app is a client you fully control: you can unpack it, read every string, and watch every byte it sends. That makes it one of the richest first-pass surfaces in a pentest — and most findings here are *static*, meaning no jailbroken device is needed for the first pass. Work in this order: unpack, extract secrets and endpoints, test the local trust assumptions, then follow the API the app speaks.

## Boundaries

- Static analysis of a client-supplied or store-downloaded build. No device farm, no jailbreak/root exploitation in this lane (that is a separate, explicitly authorized step).
- Hardcoded secrets are reported redacted (4+4) and **never used** against the backend even once. The finding is "the secret exists and is scoped to X"; not "I logged in as the app."
- Dynamic network capture requires the scope to name the app's staging/production API host. No interception of a production API by a real user — the scope's own test account only.
- No sideloading to any real device; the build is analyzed offline or against a scoped test API.

## Checklist

### 1. Unpack and inventory

- [ ] Android: `apktool d <apk>` (smali + resources), `unzip -l` for the raw tree. Note the `AndroidManifest.xml`: every `activity` with `exported=true`, every `intent-filter` (especially `VIEW`/`http`/`https` schemes — deep-link entry points), `usesCleartextTraffic="true"`, `allowBackup="true"`, custom `provider`s with `exported=true`.
- [ ] iOS: `unzip -oq <ipa> -P ""` (IPAs are zips); read `Info.plist` (URL types, `UIFileSharingEnabled`, `NSAllowsArbitraryLoads`), `PkgInfo`, and the binary with `strings` + `otool`/`xxd` for `__TEXT` sections.
- [ ] Build fingerprint: version, build number, `applicationId`/bundle id, whether the build is debug (`android:debuggable="true"` = finding on its own; `NSAppTransportSecurity` disabled = finding).

### 2. Secrets and endpoints

- [ ] `strings` + `rg` over the decompiled tree and the binary for: API keys (`sk_`, `AIza`, `aws`, `ghp_`, `xoxb`), JWTs, base64 blobs that decode to URLs/keys, hardcoded `https://` endpoints (staging vs prod), OAuth `client_id` + `redirect_uri`, Firebase config (`google-services.json` / `GoogleService-Info.plist`).
- [ ] Decoy vs real: a hardcoded key is graded by *what it can do* — one listing call against the scoped backend confirms scope without using the key for anything else.
- [ ] Local storage: Android `SharedPreferences`, SQLite DBs in the APK (they ship with the app), iOS `Keychain` usage (its *absence* for a sensitive value is the finding). `rg` for `getSharedPreferences`, `.db`, `keychain` in smali/swift symbols.

### 3. Trust assumptions

- [ ] Certificate pinning: Android `network_security_config.xml` + `X509TrustManager` usage in smali; iOS `ATS` + pinning framework symbols. **No pinning on a production API = the TLS layer is only as strong as the transport** — a medium finding, upgraded if the API accepts credentials over it.
- [ ] Cleartext: any `http://` endpoint in the manifest/config/strings; `usesCleartextTraffic="true"` without a scoped allowlist.
- [ ] Local crypto: `md5`, `sha1`, hardcoded IVs, `DES`, `ECB` mode, hardcoded encryption keys in smali/swift — each is a finding with the exact class/method.
- [ ] Backdoors: debug activities, `adb`-only receivers, a `backdoor`-named class, a `test` API route the production build still reaches.

### 4. Deep links and intents (Android) / URL types (iOS)

- [ ] Every `intent-filter` scheme + host + path: is it an open-redirect vector (a `redirect_uri` parameter), a universal link the app trusts for auth, a deep link that passes an `userId`/`token` straight into a privileged action?
- [ ] `exported` components: an `exported` activity with no permission and a `putExtra` that reaches a privileged function is an intent-injection finding.
- [ ] File providers: a `FileProvider` with `root-path` of `/` or the app's external storage, and a `content://` URI that a deep link can construct.

### 5. Follow the API

- [ ] From the endpoints found in step 2, re-run the backend through the **web-api** lane: the mobile client is often more trusting than the web (it sends the client id, it pins nothing, it trusts a redirect). The API findings from the mobile client are findings even if the web client is safe.
- [ ] If a scoped test account + test API is authorized: capture the app's traffic (proxy on a scoped emulator or a mitmproxy against the scoped API host), and note every field the app sends that the web doesn't (a `device_id`, a `push_token`, a `build_flavor`) — those are the mobile-specific attack surface.

## Evidence standard

Each finding states: build fingerprint (version + sha256 of the IPA/APK so it is reproducible), the file/smali-class/binary offset where the material was found, the exact extraction command, the value redacted to 4+4, and the one demonstrated scope-check (a listing, a config read) — never an authenticated action. "Key present in the binary" and "key verified to reach X" are different severities and must be labeled as such. The report names every endpoint the app reached and every endpoint it *didn't* need to reach, because the delta is where the backend findings hide.
