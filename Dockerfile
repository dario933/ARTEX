# syntax=docker/dockerfile:1
#
# Multi-stage build: `docker compose up -d --build` (or `docker build .`) produces
# the complete image from source. No prebuilt binary in the build context is needed,
# so a fresh `git clone` builds — dist/ is git-ignored and is no longer required.
#
#   frontend (web) -> Go binary with embedded UI (build) -> runtime image
#
# The Go binary is produced by build.sh with the same flags the release workflow's
# binaries job uses, so the image binary and the published release binary come from
# one source.

# ---------------------------------------------------------------- frontend ---
# Pinned to the Node 22 line the CI/release workflows use. On the build platform
# only; the frontend static export is architecture-independent.
FROM --platform=$BUILDPLATFORM node:22-bookworm-slim@sha256:e9f565d32859f0cbfb52125eafe8be39390f24dac302dc3cdf566e8ba3ab21ee AS web
ENV NEXT_TELEMETRY_DISABLED=1
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --ignore-scripts
COPY web/ ./
RUN npm run build:static

# ------------------------------------------------------------- Go binary ---
# Pinned to the exact Go release go.mod requires. The official image sets
# GOTOOLCHAIN=local, so a floating 1.26 tag that lags go.mod fails the build;
# bump this together with the go line in go.mod. The binary is CGO-free, so this
# stage runs on the build platform and cross-compiles to $TARGETARCH without QEMU.
FROM --platform=$BUILDPLATFORM golang:1.26.11-bookworm@sha256:dc40a13b61304647ed7e5d581d246b86413dfc29d63c6d018310feb93cd98fc0 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# Reuse the frontend built above; build.sh skips its own frontend step.
COPY --from=web /src/web/out ./server/webui/dist
ARG ARTEX_VERSION=dev
ARG TARGETOS
ARG TARGETARCH
# Same flags as the release binaries job (ARTEX_COMPRESS=0, -trimpath,
# -X main.version), driven through build.sh so there is one build path.
RUN ARTEX_SKIP_FRONTEND=1 \
    ARTEX_SKIP_NPM_CI=1 \
    ARTEX_COMPRESS=0 \
    ARTEX_OUTPUT=/out/artex \
    ARTEX_BUILD_VERSION="${ARTEX_VERSION}" \
    bash ./build.sh --target "${TARGETOS:-linux}/${TARGETARCH:-amd64}"

# ------------------------------------------------------- third-party tools ---
# Web-recon toolbox (drost-community take 1, #100): pinned release binaries, staged
# on the build platform and copied into /usr/local/bin of the runtime image so hunt
# workers can run them directly through their Bash tool. Versions pinned per tool;
# upgrade deliberately.
#
# Every archive is verified against a SHA-256 written down here, per asset and per
# architecture, not against the *_checksums.txt of its own GitHub release. Checking
# against that file catches a corrupted or swapped download and a moved tag, but the
# digest and the artifact it describes come from the same publisher and the same
# release: a replacement asset and a replacement checksums file agree with each
# other and the build passes. Pinning the digest here moves that decision out of the
# build, so a swapped asset fails unless the diff that swaps it also changes the
# digest a reviewer reads.
#
# Cost: a version bump is now three edits (the version ARG and the two digests), and
# a publisher re-uploading an asset under the same tag breaks the build until the
# digest is bumped on purpose. That is the trade: the build stops trusting the
# channel it downloads from.
#
# sqlmap has no release binaries: it is a shallow clone of a pinned tag, checked
# against the expected commit, which is the same idea.
FROM --platform=$BUILDPLATFORM debian:bookworm-slim@sha256:734a72b3d6142a71993b4bc580ca01d8ca687f77a2c422d96a961d3376b179bc AS tools
ARG TARGETARCH
ARG NUCLEI_VERSION=v3.11.1
ARG NUCLEI_SHA256_AMD64=ea63d4ae232808cd7c6bc00d0142428e231fab59dae01042246097d195835ab6
ARG NUCLEI_SHA256_ARM64=8044e3d9768ba0a744b2872c1a87e813006f013da97ca9f50f7661a4203bec07
ARG HTTPX_VERSION=v1.12.0
ARG HTTPX_SHA256_AMD64=9d8439e8b6c9aa7d1e2314817a392e00d5178da3af5652f7475f88868f418f76
ARG HTTPX_SHA256_ARM64=fd7b123c1dfbc3d69f19f524e4eebcd6ec06b9a6cbd56813c76f11645197331e
ARG SUBFINDER_VERSION=v2.17.0
ARG SUBFINDER_SHA256_AMD64=a39c3e5c7a26ef3c430915c4d6cbf7716a00f26769a75e9405aba796142eba37
ARG SUBFINDER_SHA256_ARM64=24913d49dddc1d3a5e99a4a7580da5be980959b9415b96f52c4f7f4124392190
ARG KATANA_VERSION=v1.8.0
ARG KATANA_SHA256_AMD64=cb027ae99d0757061b70c07a15c7a80f62c5a535ab52c4a329f80c4b0a7309d2
ARG KATANA_SHA256_ARM64=80e269210727a855511ffac8dfb01297b2344742acec71a35e8ba4a67a90f0f2
ARG FFUF_VERSION=v2.3.0
ARG FFUF_SHA256_AMD64=b2a3c725fcb9da175159682f54d6e9149f2905b00d84d155e7efc5d599975ceb
ARG FFUF_SHA256_ARM64=e2d712615d53da797ee929006e41f2df5a7960a5353133db9c150ddaa22ae4e8
ARG DALFOX_VERSION=v3.2.4
ARG DALFOX_SHA256_AMD64=c11cfd2f8261973f0a2a2a1eba5a147ce77712a29acfa6343f9847fb8bb7eca2
ARG DALFOX_SHA256_ARM64=fd56b0b7da2d06868cd73b504f41d21314629feffcd5bdc97718db1c9dd2fa70
ARG SQLMAP_VERSION=1.9.9
ARG SQLMAP_COMMIT=cceda39208b5aad478de2c3f731df4239d9881f6
RUN apt-get update && apt-get install -y --no-install-recommends \
      ca-certificates curl git unzip \
    && rm -rf /var/lib/apt/lists/*
RUN set -eux; \
    case "${TARGETARCH:-amd64}" in \
      amd64) PD_ARCH=amd64; FFUF_ARCH=amd64; DALFOX_ARCH=x86_64; \
             NUCLEI_SUM="$NUCLEI_SHA256_AMD64"; HTTPX_SUM="$HTTPX_SHA256_AMD64"; \
             SUBFINDER_SUM="$SUBFINDER_SHA256_AMD64"; KATANA_SUM="$KATANA_SHA256_AMD64"; \
             FFUF_SUM="$FFUF_SHA256_AMD64"; DALFOX_SUM="$DALFOX_SHA256_AMD64" ;; \
      arm64) PD_ARCH=arm64; FFUF_ARCH=arm64; DALFOX_ARCH=aarch64; \
             NUCLEI_SUM="$NUCLEI_SHA256_ARM64"; HTTPX_SUM="$HTTPX_SHA256_ARM64"; \
             SUBFINDER_SUM="$SUBFINDER_SHA256_ARM64"; KATANA_SUM="$KATANA_SHA256_ARM64"; \
             FFUF_SUM="$FFUF_SHA256_ARM64"; DALFOX_SUM="$DALFOX_SHA256_ARM64" ;; \
      *) echo "unsupported architecture: ${TARGETARCH}" >&2; exit 1 ;; \
    esac; \
    mkdir -p /out; \
    fetch() { base="$1"; asset="$2"; want="$3"; name="$4"; \
      rm -rf /tmp/t; mkdir -p /tmp/t/x; \
      curl -fsSL "$base/$asset" -o "/tmp/t/$asset"; \
      if [ -z "$want" ]; then echo "no pinned digest for $asset" >&2; exit 1; fi; \
      got="$(sha256sum "/tmp/t/$asset" | cut -d' ' -f1)"; \
      if [ "$want" != "$got" ]; then echo "checksum mismatch for $asset: want $want got $got" >&2; exit 1; fi; \
      case "$asset" in *.zip) unzip -q "/tmp/t/$asset" -d /tmp/t/x ;; *) tar -xzf "/tmp/t/$asset" -C /tmp/t/x ;; esac; \
      find /tmp/t/x -type f -name "$name" -exec install -m 0755 {} /out/ \; ; \
      [ -x "/out/$name" ] || { echo "$name not found in $asset" >&2; exit 1; }; \
      rm -rf /tmp/t; }; \
    gh="https://github.com"; \
    fetch "$gh/projectdiscovery/nuclei/releases/download/$NUCLEI_VERSION" \
      "nuclei_${NUCLEI_VERSION#v}_linux_${PD_ARCH}.zip" "$NUCLEI_SUM" nuclei; \
    fetch "$gh/projectdiscovery/httpx/releases/download/$HTTPX_VERSION" \
      "httpx_${HTTPX_VERSION#v}_linux_${PD_ARCH}.zip" "$HTTPX_SUM" httpx; \
    fetch "$gh/projectdiscovery/subfinder/releases/download/$SUBFINDER_VERSION" \
      "subfinder_${SUBFINDER_VERSION#v}_linux_${PD_ARCH}.zip" "$SUBFINDER_SUM" subfinder; \
    fetch "$gh/projectdiscovery/katana/releases/download/$KATANA_VERSION" \
      "katana_${KATANA_VERSION#v}_linux_${PD_ARCH}.zip" "$KATANA_SUM" katana; \
    fetch "$gh/ffuf/ffuf/releases/download/$FFUF_VERSION" \
      "ffuf_${FFUF_VERSION#v}_linux_${FFUF_ARCH}.tar.gz" "$FFUF_SUM" ffuf; \
    fetch "$gh/hahwul/dalfox/releases/download/$DALFOX_VERSION" \
      "dalfox-${DALFOX_VERSION}-linux-${DALFOX_ARCH}-musl.tar.gz" "$DALFOX_SUM" dalfox; \
    git clone --quiet --depth 1 --branch "$SQLMAP_VERSION" https://github.com/sqlmapproject/sqlmap /opt/sqlmap; \
    commit="$(git -C /opt/sqlmap rev-parse HEAD)"; \
    if [ "$commit" != "$SQLMAP_COMMIT" ]; then echo "sqlmap commit mismatch: want $SQLMAP_COMMIT got $commit" >&2; exit 1; fi; \
    rm -rf /opt/sqlmap/.git

# -------------------------------------------------------- kubectl client ---
# Read-only kubectl for the k8s-cluster-audit lane. dl.k8s.io's versioned path
# is the only live binary source (GitHub releases stopped shipping the client
# tarball; stable.txt and the bare /vX path 404). Pinned to the hash the CDN
# serves in its own .sha256 sidecar for this file, fetched and asserted at
# build time — a re-cut artifact fails the build rather than baking different
# bytes. KNOWN INTEGRITY NOTE (2026-11-29): the kubernetes master
# CHANGELOG-1.37.md publishes 50a0fed9... for this exact file, which does NOT
# match what dl.k8s.io serves; the changelog bytes are unobtainable from any
# other source, so this pin follows the served sidecar. If the changelog line
# is later shown to be correct, re-pin and rebuild.
RUN set -eux; \
    curl -fsSL "https://dl.k8s.io/v1.37.3/kubernetes-client-linux-amd64.tar.gz" -o /tmp/k8s-client.tar.gz; \
    got8s="$(sha256sum /tmp/k8s-client.tar.gz | cut -d' ' -f1)"; \
    if [ "$got8s" != "458a4f0bd3116ff353a00a8e92624d7bfb7b7138436fd99d7ce97b53328ca3a0" ]; then \
      echo "kubectl checksum mismatch: got $got8s" >&2; exit 1; fi; \
    tar -xzf /tmp/k8s-client.tar.gz -C /tmp kubernetes/client/bin/kubectl; \
    install -m 0755 /tmp/kubernetes/client/bin/kubectl /out/kubectl; \
    rm -rf /tmp/kubernetes /tmp/k8s-client.tar.gz; \
    /out/kubectl version --client | head -1

# -------------------------------------------------------- nuclei templates ---
# nuclei ships no templates in the binary: on first run it clones
# projectdiscovery/nuclei-templates into $HOME/nuclei-templates. Where the process
# cannot reach github.com that install fails softly — it logs "nuclei-templates are
# not installed, installing...", then "no templates found in path", and exits 0, so a
# scan starts with an empty template set and looks like a broken tool. That is the
# normal case behind an egress allowlist, and the case for every agent-run scan: the
# executor's HOME is /app/data/exec-home, not the root-owned home the image is
# built with. Bake the set at a fixed path instead, and point nuclei at it with
# NUCLEI_TEMPLATES_DIR in the runtime stage, so the lookup does not depend on HOME or
# on which user the process runs as. Tag and commit are both pinned and asserted: a
# moved tag fails the build rather than silently changing the template set.
ARG NUCLEI_TEMPLATES_VERSION=v10.5.1
ARG NUCLEI_TEMPLATES_COMMIT=79fb682760ab3d5b0e22afbb44709353cbebf023
RUN set -eux; \
    git clone --quiet --depth 1 --branch "$NUCLEI_TEMPLATES_VERSION" \
      https://github.com/projectdiscovery/nuclei-templates /opt/nuclei-templates; \
    commit="$(git -C /opt/nuclei-templates rev-parse HEAD)"; \
    if [ "$commit" != "$NUCLEI_TEMPLATES_COMMIT" ]; then echo "nuclei-templates commit mismatch: want $NUCLEI_TEMPLATES_COMMIT got $commit" >&2; exit 1; fi; \
    rm -rf /opt/nuclei-templates/.git; \
    count="$(find /opt/nuclei-templates -name '*.yaml' | wc -l)"; \
    echo "baked nuclei templates: $count"; \
    test "$count" -gt 10000

# ---------------------------------------------------------------- runtime ---
FROM python:3.12-slim-bookworm@sha256:935c3c5b12357a7e10caa9c1e6ca5692344d97cf229832ef584be2cec9fc03df
ARG TARGETARCH
# Common tools: ripgrep / curl / vim, plus a set of recon staples (add/remove as needed).
RUN apt-get update && apt-get install -y --no-install-recommends \
      ca-certificates ripgrep curl wget vim git jq unzip xz-utils \
      dnsutils iputils-ping netcat-openbsd inetutils-telnet whois nmap \
      arp-scan arping fping iproute2 netdiscover net-tools nfs-common \
      python3-impacket python3-paramiko python3-scapy rpcbind sqlite3 xxd \
      hashcat hydra john ncrack openssh-client ssh-audit sshpass \
      whatweb gobuster perl libjson-perl libnet-ssleay-perl bsdextrautils procps openssl \
    && rm -rf /var/lib/apt/lists/*
# Node 22 from the official nodejs.org tarball: bookworm's apt nodejs is 18,
# Playwright requires >=20, and 20 is end-of-life. 22 matches the CI and release
# workflows. Verified against a digest pinned here rather than against the fetched
# SHASUMS256.txt, for the reason given at the tools stage.
ARG NODE_VERSION=22.23.4
ARG NODE_SHA256_AMD64=1805bcd35e6815559bd2eb97db438d3fdb0eb3a5e6a977b7c1badca76337e9ce
ARG NODE_SHA256_ARM64=6287aa46b6c375d816e63ae66d024fbbfd70404825aabdfdf898a970871d2f4b
RUN set -eux; \
    case "${TARGETARCH:-amd64}" in \
      amd64) NODE_ARCH=x64; want="$NODE_SHA256_AMD64" ;; \
      arm64) NODE_ARCH=arm64; want="$NODE_SHA256_ARM64" ;; \
      *) echo "unsupported architecture: ${TARGETARCH}" >&2; exit 1 ;; \
    esac; \
    base="https://nodejs.org/dist/v${NODE_VERSION}"; \
    asset="node-v${NODE_VERSION}-linux-${NODE_ARCH}.tar.xz"; \
    curl -fsSL "$base/$asset" -o "/tmp/$asset"; \
    [ -n "$want" ] || { echo "no pinned digest for $asset" >&2; exit 1; }; \
    got="$(sha256sum "/tmp/$asset" | cut -d' ' -f1)"; \
    if [ "$want" != "$got" ]; then echo "checksum mismatch for $asset: want $want got $got" >&2; exit 1; fi; \
    tar -xJf "/tmp/$asset" -C /usr/local --strip-components=1 --no-same-owner; \
    rm -f "/tmp/$asset"; \
    node --version; npm --version
# Pinned, checksum-verified recon binaries and the sqlmap checkout from the tools stage,
# plus the baked nuclei template set (see the tools stage for why it is baked).
COPY --from=tools /out/ /usr/local/bin/
COPY --from=tools /opt/sqlmap /opt/sqlmap
COPY --from=tools /opt/nuclei-templates /opt/nuclei-templates
# Read by nuclei in preference to $HOME/nuclei-templates, so root and the executor
# resolve the same set. The directory stays root-owned and world-readable; scans
# never need to write to it. The second variable keeps the set frozen: without it a
# start with network access runs the routine template update against the public
# repository, which rewrites the baked tree (and, on a slow link, adds tens of MB to
# the writable layer for a result the bake already provides).
ENV NUCLEI_TEMPLATES_DIR=/opt/nuclei-templates \
    DISABLE_NUCLEI_TEMPLATES_PUBLIC_DOWNLOAD=true
# -duc is what keeps this a check rather than an update: `nuclei -tl` runs the
# automatic nuclei/templates update check first, so it could replace the pinned set
# with the latest release inside the layer we are about to inspect.
RUN set -eux; \
    ln -s /opt/sqlmap/sqlmap.py /usr/local/bin/sqlmap; \
    nuclei -version >/dev/null; httpx -version; subfinder -version; katana -version; \
    ffuf -V >/dev/null; dalfox --version >/dev/null; sqlmap --version >/dev/null; \
    templates="$(nuclei -tl -silent -duc | wc -l)"; \
    echo "nuclei templates visible at build time: $templates"; \
    test "$templates" -gt 10000

# Extra tools (Dario 2026-11-25): trivy (dependency/config CVE scanning), amass
# (asset discovery), testssl.sh (TLS grading), nikto (legacy web scanner). whatweb
# and gobuster come from apt above. Every source tarball is pinned by SHA-256 and
# downloaded over TLS; the block fails closed on any architecture other than
# amd64 rather than shipping a tool set nobody verified.
ARG TRIVY_VERSION=0.76.2
ARG TRIVY_SHA256_AMD64=bc0fc726e017b8927a62b2d3531d7a84ee01769daf5c99ed866dced54089fdbf
ARG AMASS_VERSION=5.1.3
ARG AMASS_SHA256_AMD64=4c12b725e4ce4981ece93a5e1566bd7391be1f349468856a79d31a43012ae201
ARG TESTSSL_VERSION=3.2.5
ARG TESTSSL_SHA256=23bb53d50ae093b89631e9fff547c087f632bf35f7a3d7dc78dd4ffff56cd779
ARG NIKTO_VERSION=2.5.0
ARG NIKTO_SHA256=fb0dc4b2bc92cb31f8069f64ea4d47295bcd11067a7184da955743de7d97709d
RUN set -eux; \
    test "${TARGETARCH:-amd64}" = "amd64"; \
    fetch_checked() { \
      url="$1"; want="$2"; out="$3"; \
      curl -fsSL "$url" -o "/tmp/$out"; \
      got="$(sha256sum "/tmp/$out" | cut -d' ' -f1)"; \
      if [ "$want" != "$got" ]; then echo "checksum mismatch for $out: want $want got $got" >&2; exit 1; fi; }; \
    mkdir -p /tmp/x /opt/nikto /opt/testssl; \
    fetch_checked "https://github.com/aquasecurity/trivy/releases/download/v${TRIVY_VERSION}/trivy_${TRIVY_VERSION}_Linux-64bit.tar.gz" \
      "$TRIVY_SHA256_AMD64" trivy.tgz; \
    tar -xzf /tmp/trivy.tgz -C /tmp/x trivy; \
    install -m 0755 /tmp/x/trivy /usr/local/bin/trivy; \
    fetch_checked "https://github.com/owasp-amass/amass/releases/download/v${AMASS_VERSION}/amass_linux_amd64.tar.gz" \
      "$AMASS_SHA256_AMD64" amass.tgz; \
    tar -xzf /tmp/amass.tgz -C /tmp/x; \
    install -m 0755 /tmp/x/amass_linux_amd64/amass /usr/local/bin/amass; \
    fetch_checked "https://github.com/testssl/testssl.sh/archive/refs/tags/v${TESTSSL_VERSION}.tar.gz" \
      "$TESTSSL_SHA256" testssl.tgz; \
    tar -xzf /tmp/testssl.tgz -C /tmp/x; \
    cp -a "/tmp/x/testssl.sh-${TESTSSL_VERSION}/." /opt/testssl/; \
    chmod 0755 /opt/testssl/testssl.sh; \
    ln -sf /opt/testssl/testssl.sh /usr/local/bin/testssl.sh; \
    fetch_checked "https://github.com/sullo/nikto/archive/refs/tags/${NIKTO_VERSION}.tar.gz" \
      "$NIKTO_SHA256" nikto.tgz; \
    tar -xzf /tmp/nikto.tgz -C /tmp/x; \
    cp -a "/tmp/x/nikto-${NIKTO_VERSION}/." /opt/nikto/; \
    chmod 0755 /opt/nikto/program/nikto.pl; \
    ln -sf /opt/nikto/program/nikto.pl /usr/local/bin/nikto; \
    rm -rf /tmp/x /tmp/trivy.tgz /tmp/amass.tgz /tmp/testssl.tgz /tmp/nikto.tgz; \
    trivy --version; \
    amass -h >/dev/null 2>&1 || true; \
    testssl.sh --version >/dev/null; \
    nikto -Version >/dev/null; \
    whatweb --version >/dev/null; \
    gobuster --help >/dev/null

# bbot recursive recon orchestrator (#117): blacklanternsecurity/bbot, AGPL-3.0
# (same license as ARTEX; standalone CLI dependency, not linked code). Pinned
# version, own venv to isolate from the image python. Module dependencies are
# preinstalled (--install-all-deps) so scans never need pip at runtime, which
# would fail under a program's egress allowlist.
ARG BBOT_VERSION=3.0.2
# arm64: bbot's Chrome and retirejs's Node are x86-64; use native builds.
RUN set -eux; \
    python -m venv /opt/bbot; \
    /opt/bbot/bin/pip install --no-cache-dir "bbot==${BBOT_VERSION}"; \
    ln -s /opt/bbot/bin/bbot /usr/local/bin/bbot; \
    if [ "${TARGETARCH:-amd64}" = "arm64" ]; then \
      apt-get update; \
      apt-get install -y --no-install-recommends chromium; \
      rm -rf /var/lib/apt/lists/*; \
      bbot_dir="$(/opt/bbot/bin/python -c 'import bbot, os; print(os.path.dirname(bbot.__file__))')"; \
      sed -i 's/linux-x64/linux-arm64/g' "$bbot_dir/modules/retirejs.py"; \
    fi; \
    bbot -y --install-all-deps; \
    if [ "${TARGETARCH:-amd64}" = "arm64" ]; then \
      printf '\nmodules:\n  gowitness:\n    chrome_path: /usr/bin/chromium\n' >> /root/.config/bbot/bbot.yml; \
    fi; \
    bbot --version >/dev/null; \
    bbot --dry-run -t example.com -m wafw00f,paramminer_getparams,lightfuzz,sslcert,gowitness,retirejs >/dev/null 2>&1 || true; \
    bbot --dry-run -t example.com -m wafw00f,paramminer_getparams,lightfuzz,sslcert,gowitness,retirejs --no-color >/tmp/bbot-dry.log 2>&1 || true; \
    ! grep -qE "Installing|ERRR|CRITICAL" /tmp/bbot-dry.log || { cat /tmp/bbot-dry.log; exit 1; }


# WordPress + code/skill audit lanes (Dario 2026-11-26 "do all suggested upgrades").
# - wordfence CVE nuclei templates: 89k core/plugin/theme templates with real
#   matchers, baked under /opt/nuclei-templates/wordpress (NUCLEI_TEMPLATES_DIR
#   already points at the parent, so every scan sees them). Pinned by commit;
#   an id collision with the official set fails the build.
# - SecLists (pinned tarball, SHA-256): fuzzing wordlists for ffuf/gobuster.
#   The giant sections nobody's scan uses (Passwords 661 MB, DNS 287 MB,
#   User-Agents 367 MB, Words 121 MB, Zip-Bombs 56 MB, .bin) are stripped after
#   extraction; the assertion is the exact surviving file count.
# - Python venv /opt/pytools: impacket (SMB/SAMR/AD CLIs — the image python is
#   not the one that runs them, so each CLI is a wrapper exec'ing the venv
#   python), semgrep (the codeaudit skill's engine), skillspector (skill-pack
#   security scanner; --no-llm static mode needs no keys, OSV lookups fall back
#   offline behind an egress allowlist).
ARG WORDFENCE_COMMIT=0807f06785a1b59d89946986faaeca070607e7a7
ARG SECLISTS_VERSION=2026.2
ARG SECLISTS_SHA256=696d872f543bbbcdcbed64f1dd73671167b2d0281c074121cf63f3dd6ace386d
ARG IMPACKET_VERSION=0.13.1
ARG SEMGREP_VERSION=1.187.0
ARG SKILLSPECTOR_VERSION=2.13.7
RUN set -eux; \
    mkdir -p /tmp/wf; \
    git -C /tmp/wf init -q; \
    git -C /tmp/wf remote add origin https://github.com/topscoder/nuclei-wordfence-cve; \
    git -C /tmp/wf fetch --quiet --depth 1 origin "$WORDFENCE_COMMIT"; \
    git -C /tmp/wf checkout -q FETCH_HEAD; \
    commit="$(git -C /tmp/wf rev-parse HEAD)"; \
    if [ "$commit" != "$WORDFENCE_COMMIT" ]; then echo "wordfence commit mismatch: want $WORDFENCE_COMMIT got $commit" >&2; exit 1; fi; \
    mkdir -p /opt/nuclei-templates/wordpress; \
    cp -a /tmp/wf/nuclei-templates/. /opt/nuclei-templates/wordpress/; \
    rm -rf /tmp/wf; \
    printf '%s\n' \
      'import glob, sys' \
      'def ids(root, skip=None):' \
      '    s = set()' \
      '    for f in glob.glob(root + "/**/*.yaml", recursive=True):' \
      '        if skip and skip in f: continue' \
      '        with open(f, errors="replace") as fh:' \
      '            for l in fh:' \
      '                if l.startswith("id:"):' \
      '                    s.add(l.strip()[3:]); break' \
      '    return s' \
      'a = ids("/opt/nuclei-templates", skip="/wordpress/")' \
      'b = ids("/opt/nuclei-templates/wordpress")' \
      'print("official:", len(a), "wordpress:", len(b), "collisions:", len(a & b))' \
      'sys.exit(1 if (a & b) or len(b) < 80000 else 0)' \
      > /tmp/ids.py; \
    python3 /tmp/ids.py; \
    curl -fsSL "https://github.com/danielmiessler/SecLists/archive/refs/tags/${SECLISTS_VERSION}.tar.gz" -o /tmp/seclists.tgz; \
    got="$(sha256sum /tmp/seclists.tgz | cut -d' ' -f1)"; \
    if [ "$SECLISTS_SHA256" != "$got" ]; then echo "checksum mismatch for seclists.tgz: want $SECLISTS_SHA256 got $got" >&2; exit 1; fi; \
    mkdir -p /opt/wordlists; \
    tar -xzf /tmp/seclists.tgz -C /opt/wordlists; \
    rm -f /tmp/seclists.tgz; \
    cd /opt/wordlists/SecLists-${SECLISTS_VERSION}; \
    rm -rf .bin .github Passwords Discovery/DNS Fuzzing/User-Agents \
           Miscellaneous/Words Miscellaneous/Security-Question-Answers Miscellaneous/Danish-Wordlists-n0kovo \
           Payloads/Zip-Bombs; \
    cd /; \
    sc="$(find /opt/wordlists -type f | wc -l)"; \
    echo "baked wordlists: $sc files"; \
    test "$sc" -eq 767; \
    python -m venv /opt/pytools; \
    /opt/pytools/bin/pip install --no-cache-dir \
      "impacket==${IMPACKET_VERSION}" "semgrep==${SEMGREP_VERSION}" "skillspector==${SKILLSPECTOR_VERSION}"; \
    ln -sf /opt/pytools/bin/semgrep /usr/local/bin/semgrep; \
    ln -sf /opt/pytools/bin/skillspector /usr/local/bin/skillspector; \
    impclis="$(ls /opt/pytools/bin/*.py | wc -l)"; \
    for f in /opt/pytools/bin/*.py; do \
      ln -sf "$f" "/usr/local/bin/$(basename "$f" .py)"; \
    done; \
    echo "impacket CLIs linked: $impclis"; \
    test "$impclis" -ge 60; \
    semgrep --version; \
    skillspector --help >/dev/null; \
    secretsdump -h >/dev/null; \
    psexec -h >/dev/null

# New target-class lanes (Dario 2026-11-26 "do all new classes"): cloud-recon,
# cicd-git-secrets, k8s-cluster-audit, mobile-app-testing, firmware-iot. Every
# binary is pinned by SHA-256 and downloaded over TLS, same fail-closed amd64
# policy as the trivy/amass block above.
# - aws cli v2 bundles its own python and installs to /opt/aws; gcloud rapid
#   channel tarball pinned to today's hash (the rapid tarball is replaced in
#   place upstream, so the pin is the only stability guarantee).
# - gitleaks + trufflehog: secret scanning, trufflehog with live verification
#   (--only-verified) for the cicd-git-secrets lane.
# - apktool (jar wrapper) + jadx for the mobile lane; OpenJDK 17 is already in
#   the image (bbot's gowitness dependency), so no java install here.
# - helm + kube-hunter for the k8s lane. Deliberately NO kubectl: dl.k8s.io has
#   retired the kubectl binary (404 for every version incl. v1.31) and the k8s
#   apt index is unreachable from this network's egress; the lane runs on the
#   Kubernetes API + kube-hunter, and kubectl is installed per-engagement if a
#   job needs it.
# - binwalk is baked from the pinned tag v2.3.4 (commit cddfede795971045d99422bd7a9676c8803ec5ee,
#   asserted at build time) into /opt/pytools, with a visible 2-file importlib shim applied
#   in-place at build time — the ONLY diff from upstream (see the python3 -c patch below):
#   `imp` was removed in Python 3.12, which is this image's python, and binwalk 2.x imports it.
#   Why 2.3.4: the last Python release; v3 was rewritten in Rust and ships no prebuilt binary
#   (cargo-install only); PyPI is stuck at the ancient 2.1.0 (broken differently on 3.12);
#   binwalk.org served unrelated (poisoned) content on 2026-11-26, so GitHub is the only
#   source we trust. One extra python dep: capstone (disasm module). matplotlib is lazy and
#   degrades gracefully (entropy graphs disabled) — not baked.
ARG AWSCLI_SHA256=7694a5b0bdd31ddccdbe9c103849cfe1a2aa4b4768e803a50ae94610aa970800
ARG AWSCLI_VERSION=2.42.5
ARG GCLOUD_SHA256=c6fdba4cb1551b0da7c1d744eb0dfaf68b59861238d6a6b5ef6bad1ba596b567
ARG GITLEAKS_VERSION=8.30.1
ARG GITLEAKS_SHA256_AMD64=551f6fc83ea457d62a0d98237cbad105af8d557003051f41f3e7ca7b3f2470eb
ARG TRUFFLEHOG_VERSION=3.100.1
ARG TRUFFLEHOG_SHA256_AMD64=b2460688116f29ce33f1afe16d14fef3fa3db928e74ba55a6c9fed392c60ad69
ARG APKTOOL_VERSION=3.0.3
ARG APKTOOL_SHA256=dbf930b076c6b9be08d57c449cacefc3bdd6b71ebd59b3066fc0e1f5b14f9423
ARG JADX_VERSION=1.5.7
ARG JADX_SHA256=1755e4242ade71a077438723689f404079592ec7764a3a0572f98fef94ebcbf3
ARG HELM_VERSION=3.18.6
ARG HELM_SHA256=3f43c0aa57243852dd542493a0f54f1396c0bc8ec7296bbb2c01e802010819ce
ARG KUBEHUNTER_VERSION=0.6.8
ARG KUBEHUNTER_SHA256=9d86c6ffdaceb42b0ed8cac97d864aa3b3a190ab152c44b2966e31bea4e5e952
ARG BINWALK_TAG=v2.3.4
ARG BINWALK_COMMIT=cddfede795971045d99422bd7a9676c8803ec5ee
RUN set -eux; \
    test "${TARGETARCH:-amd64}" = "amd64"; \
    apt-get update; \
    apt-get install -y --no-install-recommends libmagic1 unzip; \
    rm -rf /var/lib/apt/lists/*; \
    fetch_checked() { \
      url="$1"; want="$2"; out="$3"; \
      curl -fsSL "$url" -o "/tmp/$out"; \
      got="$(sha256sum "/tmp/$out" | cut -d' ' -f1)"; \
      if [ "$want" != "$got" ]; then echo "checksum mismatch for $out: want $want got $got" >&2; exit 1; fi; }; \
    mkdir -p /tmp/x; \
    fetch_checked "https://awscli.amazonaws.com/awscli-exe-linux-x86_64-${AWSCLI_VERSION}.zip" "$AWSCLI_SHA256" awscli.zip; \
    unzip /tmp/awscli.zip -d /tmp/awsx; \
    /tmp/awsx/aws/install --bin-dir /usr/local/bin --install-dir /opt/aws --update; \
    fetch_checked "https://dl.google.com/dl/cloudsdk/channels/rapid/downloads/google-cloud-cli-linux-x86_64.tar.gz" "$GCLOUD_SHA256" gcloud.tar.gz; \
    tar -xzf /tmp/gcloud.tar.gz -C /opt; \
    ln -sf /opt/google-cloud-sdk/bin/gcloud /usr/local/bin/gcloud; \
    fetch_checked "https://github.com/gitleaks/gitleaks/releases/download/v${GITLEAKS_VERSION}/gitleaks_${GITLEAKS_VERSION}_linux_x64.tar.gz" \
      "$GITLEAKS_SHA256_AMD64" gitleaks.tgz; \
    tar -xzf /tmp/gitleaks.tgz -C /tmp/x gitleaks; \
    install -m 0755 /tmp/x/gitleaks /usr/local/bin/gitleaks; \
    fetch_checked "https://github.com/trufflesecurity/trufflehog/releases/download/v${TRUFFLEHOG_VERSION}/trufflehog_${TRUFFLEHOG_VERSION}_linux_amd64.tar.gz" \
      "$TRUFFLEHOG_SHA256_AMD64" trufflehog.tgz; \
    tar -xzf /tmp/trufflehog.tgz -C /tmp/x trufflehog; \
    install -m 0755 /tmp/x/trufflehog /usr/local/bin/trufflehog; \
    fetch_checked "https://github.com/iBotPeaches/Apktool/releases/download/v${APKTOOL_VERSION}/apktool_${APKTOOL_VERSION}.jar" \
      "$APKTOOL_SHA256" apktool.jar; \
    install -m 0644 /tmp/apktool.jar /opt/apktool.jar; \
    printf '#!/bin/sh\nexec java -jar /opt/apktool.jar "$@"\n' > /usr/local/bin/apktool; \
    chmod 0755 /usr/local/bin/apktool; \
    fetch_checked "https://github.com/skylot/jadx/releases/download/v${JADX_VERSION}/jadx-${JADX_VERSION}.zip" \
      "$JADX_SHA256" jadx.zip; \
    unzip /tmp/jadx.zip -d /opt/jadx; \
    ln -sf /opt/jadx/bin/jadx /usr/local/bin/jadx; \
    fetch_checked "https://get.helm.sh/helm-v${HELM_VERSION}-linux-amd64.tar.gz" "$HELM_SHA256" helm.tgz; \
    tar -xzf /tmp/helm.tgz -C /tmp/x; \
    install -m 0755 /tmp/x/linux-amd64/helm /usr/local/bin/helm; \
    fetch_checked "https://github.com/aquasecurity/kube-hunter/releases/download/v${KUBEHUNTER_VERSION}/kube-hunter-linux-x86_64-refs.tags.v${KUBEHUNTER_VERSION}" \
      "$KUBEHUNTER_SHA256" kube-hunter; \
    install -m 0755 /tmp/kube-hunter /usr/local/bin/kube-hunter; \
    git clone --quiet --depth 1 --branch "${BINWALK_TAG}" https://github.com/ReFirmLabs/binwalk.git /tmp/binwalk; \
    test "$(git -C /tmp/binwalk rev-parse HEAD)" = "${BINWALK_COMMIT}"; \
    # Python 3.12 shim: `imp` was removed; replace its only uses (imp.load_source) with importlib.
    # Two files, three call sites. This is the entire diff from upstream v2.3.4.
    cd /tmp/binwalk/src/binwalk/core; \
    sed -i -e '/^[[:space:]]*import imp$/d' -e 's/imp\.load_source(/_imp_load_source(/g' plugin.py module.py; \
    printf '%s\n' 'import importlib.util' 'def _imp_load_source(name, path):' '    spec = importlib.util.spec_from_file_location(name, path)' '    _m = importlib.util.module_from_spec(spec)' '    spec.loader.exec_module(_m)' '    return _m' '' | cat - plugin.py > .p && mv .p plugin.py; \
    printf '%s\n' 'import importlib.util' 'def _imp_load_source(name, path):' '    spec = importlib.util.spec_from_file_location(name, path)' '    _m = importlib.util.module_from_spec(spec)' '    spec.loader.exec_module(_m)' '    return _m' '' | cat - module.py > .m && mv .m module.py; \
    if grep -qE 'import imp$|imp\.load_source' plugin.py module.py; then echo "binwalk imp shim failed" >&2; exit 1; fi; \
    cd /; \
    /opt/pytools/bin/pip install --no-cache-dir capstone /tmp/binwalk; \
    rm -rf /tmp/binwalk; \
    ln -sf /opt/pytools/bin/binwalk /usr/local/bin/binwalk; \
    rm -rf /tmp/x /tmp/awsx /tmp/*.zip /tmp/*.tgz /tmp/*.tar.gz /tmp/apktool.jar /tmp/kube-hunter; \
    aws --version; \
    gcloud --version | head -1; \
    gitleaks version; \
    trufflehog --version; \
    apktool --version; \
    jadx --version; \
    helm version --short; \
    kube-hunter --help >/dev/null; \
    binwalk --help

# CyberStrikeAI tool merge (Dario 2026-11-27; borrow the tool catalog, keep ARTEX
# architecture — see HANDOFF-2026-11-27-cyberstrikeai-tools.md). Tool parameter
# knowledge + missing binaries from the open Sycun/CyberStrikeAI fork (Apache-2.0,
# pin b3a9ed78916697c38c184f0f456fe41870656ffa). Eight tools baked:
#   prowler, smbmap, bloodhound, checkov, scout, pacu, wpscan, zap.
# Responder is a documented known-gap (PyPI name squatted; upstream is Python 2 /
# no usable license) — see THIRD_PARTY_NOTES.md.
#
# Three isolated venvs because the AWS stacks fight over boto3/botocore at install
# time (same isolation trick as the binwalk/pytools split):
#   /opt/pycloud  prowler + smbmap + bloodhound   (cloud posture + AD ingest)
#   /opt/pyiacc   checkov + scoutsuite            (IaC + cloud audit)
#   /opt/pacu     pacu                            (AWS misconfig checks)
# Every CLI is symlinked into /usr/local/bin like the other baked tools, and the
# block fails closed if any one of the eight does not answer with a real version.
ARG PROWLER_VERSION=5.52.0
ARG SMBMAP_VERSION=1.10.8
ARG BLOODHOUND_VERSION=1.9.0
ARG CHECKOV_VERSION=3.4.11
ARG SCOUTSUITE_VERSION=5.14.0
ARG PACU_VERSION=1.7.0
ARG WPSCAN_GEM_VERSION=3.8.28
ARG WPSCAN_GEM_SHA256=d076ce46cc1839579fa915e520ddcbd1368e576e069b55e64f6056e55fa7eb54
# ZAP 2.17.0 stable, NOT the weekly: the weekly D-2026-11-25 build requires Java 21
# but this image ships Java 17 (bbot's install already provides it). 2.17.0 is the
# newest stable tag and runs on 17. Standalone zip, no bundled JRE — uses system Java.
ARG ZAP_VERSION=2.17.0
ARG ZAP_SHA256=94c8f767b1c2e94f0db66b3ae56514d5e3f5a728ee1b6c798e0c8fe2d61fbff0
# The zap-cli shim (repo tools/zap-cli) is installed into /usr/local/bin by the
# RUN below; it must be in the tree before that layer.
COPY tools/zap-cli /app/tools/zap-cli
COPY tools/wpscan /app/tools/wpscan
RUN set -eux; \
    fetch_checked() { \
      url="$1"; want="$2"; out="$3"; \
      curl -fsSL "$url" -o "/tmp/$out"; \
      got="$(sha256sum "/tmp/$out" | cut -d' ' -f1)"; \
      if [ "$want" != "$got" ]; then echo "checksum mismatch for $out: want $want got $got" >&2; exit 1; fi; }; \
    # --- venv A: prowler + smbmap + bloodhound --- \
    python -m venv /opt/pycloud; \
    /opt/pycloud/bin/pip install --no-cache-dir \
      "prowler==${PROWLER_VERSION}" \
      "smbmap==${SMBMAP_VERSION}" \
      "bloodhound==${BLOODHOUND_VERSION}"; \
    ln -sf /opt/pycloud/bin/prowler /usr/local/bin/prowler; \
    ln -sf /opt/pycloud/bin/smbmap /usr/local/bin/smbmap; \
    ln -sf /opt/pycloud/bin/bloodhound-python /usr/local/bin/bloodhound-python; \
    # --- venv B: checkov + scoutsuite --- \
    python -m venv /opt/pyiacc; \
    /opt/pyiacc/bin/pip install --no-cache-dir \
      "checkov==${CHECKOV_VERSION}" \
      "scoutsuite==${SCOUTSUITE_VERSION}"; \
    ln -sf /opt/pyiacc/bin/checkov /usr/local/bin/checkov; \
    ln -sf /opt/pyiacc/bin/scout /usr/local/bin/scout; \
    # --- venv C: pacu --- \
    python -m venv /opt/pacu; \
    /opt/pacu/bin/pip install --no-cache-dir "pacu==${PACU_VERSION}"; \
    ln -sf /opt/pacu/bin/pacu /usr/local/bin/pacu; \
    # --- wpscan (ruby) --- \
    apt-get update && apt-get install -y --no-install-recommends \
      ruby-dev libcurl4-openssl-dev libxml2-dev libxslt1-dev libyajl-dev libsqlite3-dev \
    && rm -rf /var/lib/apt/lists/*; \
    fetch_checked "https://rubygems.org/downloads/wpscan-${WPSCAN_GEM_VERSION}.gem" \
      "$WPSCAN_GEM_SHA256" wpscan.gem; \
    gem install --no-document /tmp/wpscan.gem; \
    # wpscan flag guard (tools/wpscan): dry-parses every invocation against the \
    # binary's own optparse before any scan. The real gem binstub is preserved \
    # under /usr/local/lib/wpscan/wpscan-real; the guard replaces \
    # /usr/local/bin/wpscan and execs it after the dry parse passes. Fail-closed: \
    # a flag the installed wpscan rejects cannot reach a real scan. \
    mkdir -p /usr/local/lib/wpscan; \
    mv /usr/local/bin/wpscan /usr/local/lib/wpscan/wpscan-real; \
    install -m 0755 /app/tools/wpscan /usr/local/bin/wpscan; \
    # --- ZAP 2.17.0 standalone (runs on the image's Java 17) --- \
    fetch_checked "https://github.com/zaproxy/zaproxy/releases/download/v${ZAP_VERSION}/ZAP_${ZAP_VERSION}_Crossplatform.zip" \
      "$ZAP_SHA256" zap.zip; \
    mkdir -p /opt/zap; \
    unzip -q /tmp/zap.zip -d /opt/zap; \
    ln -sf "/opt/zap/ZAP_${ZAP_VERSION}/zap.sh" /usr/local/bin/zap.sh; \
    # zap-cli: tracked shim (repo tools/zap-cli) speaking the fork's zap tool
    # contract (-t/--scan-type/--api-key/--daemon/--port/--format/--output).
    install -m 0755 /app/tools/zap-cli /usr/local/bin/zap-cli; \
    rm -f /tmp/zap.zip /tmp/wpscan.gem; \
    # --- build-time version receipts: fail the build if any of the 8 is silent --- \
    prowler --version 2>&1 | grep -qE "^Prowler [0-9]"; \
    smbmap -h 2>&1 | grep -qE "usage: smbmap"; \
    bloodhound-python -h 2>&1 | grep -qE "usage: bloodhound-python"; \
    checkov -v 2>&1 | grep -qE "^${CHECKOV_VERSION}$"; \
    scout -v 2>&1 | grep -qE "Scout Suite ${SCOUTSUITE_VERSION}"; \
    pacu --version 2>&1 | grep -qE "Pacu ${PACU_VERSION}"; \
    wpscan --version 2>&1 | grep -qiE "Version ${WPSCAN_GEM_VERSION}"; \
    # wpscan guard is live and fail-closed. Two receipts, each asserts what the
    # guard actually guarantees — not a substring a broken state could also emit.
    # `grc=0; … || grc=$?` is mandatory under set -e: a bare command-substitution
    # assignment with a non-zero exit aborts the RUN before the check (the first
    # draft died exactly this way on the EXPECTED rc=2, caught in peer review).
    # (1) Bogus flag: must be rejected rc=2 with the EXACT invalid-option line. A
    #     missing binstub also exits 2 but emits no such line, so it fails here.
    # (2) Valid args: first arg is --url (NOT --hh) so this exercises the wrapper's
    #     dry-parse branch, not the pass-through; it must NOT be rejected (no rc=2,
    #     no guard line). The real run then fails to reach 127.0.0.1:1 — that is
    #     expected and proves the guard let a valid invocation through to wpscan.
    grc=0; gout=$(wpscan --url http://127.0.0.1:1 --totally-bogus-flag 2>&1) || grc=$?; \
    if [ "$grc" != "2" ] || ! printf '%s\n' "$gout" | grep -q "invalid option: --totally-bogus-flag"; then \
      echo "wpscan guard: FAIL - bogus flag not rejected rc=2 with exact diagnostic (got rc=$grc)"; exit 1; fi; \
    echo "wpscan guard: rejects a bogus flag (rc=2, exact diagnostic)"; \
    grc=0; gout=$(wpscan --url http://127.0.0.1:1 -e u1-10,ap --request-timeout 2 2>&1) || grc=$?; \
    if [ "$grc" = "2" ] || printf '%s\n' "$gout" | grep -q "wpscan-guard"; then \
      echo "wpscan guard: FAIL - valid args rejected (rc=$grc)"; exit 1; fi; \
    echo "wpscan guard: valid args pass the dry parse (real run rc=$grc)"; \
    timeout 180 zap.sh -h 2>&1 | grep -qE "zap.sh \[Options\]"; \
    zap-cli 2>&1 | grep -qE "target.*required"; \
    echo "CSA bake: prowler smbmap bloodhound-python checkov scout pacu wpscan zap.sh zap-cli all answer"

# Azure CLI 2.93.0-1~bookworm (amd64). Self-contained .deb: bundles its own
# Python 3.14 + OpenSSL under /opt/az, so it needs no apt deps and cannot fight
# the image's python3.12 stacks. Pinned by SHA256 (Microsoft official apt feed);
# the arm64 pin is documented in THIRD_PARTY_NOTES.md for the multi-arch build.
# Coverage receipt: `az version` answers. No live-tenant receipt claimed (no
# subscription owned) — the brief's receipt-based-claims rule stays intact.
ARG AZURE_CLI_VERSION=2.93.0-1~bookworm
ARG AZURE_CLI_SHA256=2ec5ed9e36f998752ea02c9a85a0e0c1cb215a8effb8c5da75d4d8dd00b7c57b
RUN set -eux; \
    curl -fsSL --retry 3 -o /tmp/azure-cli.deb \
      "https://packages.microsoft.com/repos/azure-cli/pool/main/a/azure-cli/azure-cli_${AZURE_CLI_VERSION}_amd64.deb"; \
    echo "${AZURE_CLI_SHA256}  /tmp/azure-cli.deb" | sha256sum -c -; \
    dpkg -i /tmp/azure-cli.deb; \
    rm -f /tmp/azure-cli.deb; \
    az version --output json > /tmp/az-version.json && cat /tmp/az-version.json; \
    rm -f /tmp/az-version.json; \
    echo "azure-cli bake: az ${AZURE_CLI_VERSION} (amd64) answers"

# P1 identity-entra-oauth + P2 phishing-gophish lanes (built 2026-11-28). Both are
# recon/assessment-only and ship with mechanically fail-closed guards, the same
# discipline as the zap-cli R7.1 / wpscan v9c blocks above. Design ACCEPTED by
# Yoshi (lane-work-artex-wpscan-guard) with conditions; see THIRD_PARTY_NOTES.md.
#
# P1 — identity-entra-oauth (skills/identity-entra-oauth): Linux-native Entra ID +
#   ADCS recon. roadrecon (azgather/iggather/pimgather) is the exact Entra recon
#   CISA AA26-237A ran; certipy `find` is read-only ADCS discovery. Own venv
#   /opt/p1venv (this image's python is 3.12 — the same stack that runs the
#   impacket CLIs, so it gets its own venv). CUT on purpose: roadtx (the
#   token-attack side, and it imports signxml -> OpenSSL.crypto.verify, removed
#   from modern pyOpenSSL, so it is broken on 3.12 anyway), kerbrute (source-only
#   + password-attack risk), NetExec (post-exploitation deps), AzureHound
#   (redundant), ADConnectDump (extraction, not recon), Rubeus (Windows-only, no
#   wine in the default lane). The skill forbids the abuse subcommands
#   (roadrecon auth/gather/dump/gatherall, certipy forge/relay/req); recon only.
#
# P2 — phishing-gophish (skills/phishing-gophish): Gophish v0.12.1 platform zip,
#   SHA-256 pinned, extracted flat to /opt/gophish. The image ships NO config and
#   NO data: gophish only runs when the phishctl wrapper starts it, and phishctl
#   writes a per-engagement config binding admin+phish servers to 127.0.0.1 with
#   a fresh SQLite DB. The wrapper is the only path to gophish (raw binary is not
#   on PATH) and is a **send gate, not an access boundary**: on the normal
#   phishctl path a non-loopback SMTP profile is refused without an owner
#   approval file naming the exact host, and campaign creation is refused
#   unless the referenced profile is loopback (drill mode) or an approval file
#   matches the EXACT live-state binding: all-groups recipients + sender +
#   template content + template attachments + page html + page redirect_url +
#   page capture flags + campaign url + the running engagement dir + a nonempty
#   owner `said` (r9). It is a *gate*, not an access boundary: the agent
#   runs as the container's single root uid=0 and shares the filesystem + ARTEX
#   admin token, so nothing here removes the ability to act outside phishctl —
#   the loopback config is the normal drill path, not a hard egress wall. The
#   build below asserts the gate is live: it starts a throwaway gophish on
#   127.0.0.1, proves a non-loopback smtp profile is REFUSED rc=2 and a
#   loopback one is allowed rc=0, then stops it.
ARG ROADLIB_VERSION=1.7.0
ARG ROADRECON_VERSION=2.0.0
ARG CERTIPY_AD_VERSION=5.1.0
ARG GOPHISH_VERSION=0.12.1
ARG GOPHISH_SHA256=44f598c1eeb72c3b08fa73d57049022d96cea2872283b87a73d21af78a2c6d47
COPY tools/phishctl /app/tools/phishctl
RUN set -eux; \
    fetch_checked() { \
      url="$1"; want="$2"; out="$3"; \
      curl -fsSL "$url" -o "/tmp/$out"; \
      got="$(sha256sum "/tmp/$out" | cut -d' ' -f1)"; \
      if [ "$want" != "$got" ]; then echo "checksum mismatch for $out: want $want got $got" >&2; exit 1; fi; }; \
    # --- P1: identity-entra-oauth venv (/opt/p1venv, this image's python 3.12) --- \
    python -m venv /opt/p1venv; \
    /opt/p1venv/bin/pip install --no-cache-dir \
      "roadlib==${ROADLIB_VERSION}" \
      "roadrecon==${ROADRECON_VERSION}" \
      "certipy-ad==${CERTIPY_AD_VERSION}"; \
    ln -sf /opt/p1venv/bin/roadrecon /usr/local/bin/roadrecon; \
    ln -sf /opt/p1venv/bin/certipy /usr/local/bin/certipy; \
    # P1 build receipts: both recon entry points answer with their real version / \
    # subcommand set. certipy prints "Certipy v<ver>"; roadrecon -h prints the \
    # recon subcommands this lane uses (azgather/iggather/pimgather). \
    certipy --help 2>&1 | grep -q "Certipy v${CERTIPY_AD_VERSION}"; \
    roadrecon --help 2>&1 | grep -q "azgather,azdump"; \
    roadrecon --help 2>&1 | grep -q "iggather"; \
    roadrecon --help 2>&1 | grep -q "pimgather"; \
    echo "P1 bake: roadrecon ${ROADRECON_VERSION} + certipy-ad ${CERTIPY_AD_VERSION} answer (recon only)"; \
    # --- P2: phishing-gophish (platform zip, flat to /opt/gophish) --- \
    fetch_checked "https://github.com/gophish/gophish/releases/download/v${GOPHISH_VERSION}/gophish-v${GOPHISH_VERSION}-linux-64bit.zip" \
      "${GOPHISH_SHA256}" gophish.zip; \
    mkdir -p /opt/gophish; \
    unzip -q /tmp/gophish.zip -d /opt/gophish; \
    rm -f /tmp/gophish.zip; \
    chmod 0755 /opt/gophish/gophish; \
    # phishctl is the only path to gophish; the raw binary stays out of PATH. \
    install -m 0755 /app/tools/phishctl /usr/local/bin/phishctl; \
    # P2 build receipts: gophish answers its exact version, and the phishctl \
    # wrapper is live + fail-closed. A bare `phishctl` with no command must be a \
    # usage error (rc=3), proving the wrapper is installed and executable. \
    # NOTE: gophish --version writes to STDERR (verified 2026-11-28), so the \
    # check must merge it — a stdout-only pipe gets empty input and fails. \
    ( cd /opt/gophish && ./gophish --version 2>&1 ) | grep -qx "${GOPHISH_VERSION}"; \
    urc=0; phishctl >/dev/null 2>&1 || urc=$?; \
    if [ "$urc" != "3" ]; then echo "phishctl: FAIL - no-arg wrapper did not exit 3 (got $urc)"; exit 1; fi; \
    # not-running fail-closed: the image ships no data, so status with no \
    # engagement started must exit 4 (gate refuses, nothing is served). \
    prc=0; phishctl status >/dev/null 2>&1 || prc=$?; \
    if [ "$prc" != "4" ]; then echo "phishctl: FAIL - un-started status did not exit 4 (got $prc)"; exit 1; fi; \
    # live gate check: start a throwaway engagement on loopback, prove a \
    # non-loopback smtp profile is REFUSED rc=2 (exact diagnostic) and a loopback \
    # one is allowed rc=0, then stop it. The `grc=0; … || grc=$?` form is required \
    # under set -e — a bare command-substitution assignment with a non-zero exit \
    # aborts the RUN before the check (the wpscan guard died on exactly this). \
    export PHISHCTL_DATA=/tmp/build-gp; \
    phishctl start --data /tmp/build-gp >/dev/null; \
    grc=0; gout=$(phishctl smtp-add --name bx --host mail.example.com:587 --from b@x 2>&1) || grc=$?; \
    if [ "$grc" != "2" ] || ! printf '%s\n' "$gout" | grep -q "requires --approval FILE"; then \
      echo "phishctl gate: FAIL - non-loopback smtp not refused rc=2 with exact diagnostic (got rc=$grc)"; exit 1; fi; \
    echo "phishctl gate: non-loopback smtp refused rc=2 (exact diagnostic)"; \
    lrc=0; phishctl smtp-add --name bl --host 127.0.0.1:2525 --from b@x >/dev/null 2>&1 || lrc=$?; \
    if [ "$lrc" != "0" ]; then echo "phishctl gate: FAIL - loopback smtp not allowed (got rc=$lrc)"; exit 1; fi; \
    echo "phishctl gate: loopback smtp allowed (drill mode)"; \
    phishctl stop >/dev/null; \
    rm -rf /tmp/build-gp; \
    unset PHISHCTL_DATA; \
    pkill -x gophish 2>/dev/null || true; \
    echo "P2 bake: gophish ${GOPHISH_VERSION} + phishctl send gate live (refusals proven)"

# Preinstall Playwright MCP and CLI (globally) so no network download is needed at runtime.
# @playwright/mcp: the seeded browser MCP runs the playwright-mcp binary directly.
# `npx @playwright/mcp` is not used: it queries the npm registry on every start even
# with the package installed globally.
# @playwright/cli: provides playwright-cli, verified with --help right after install.
# Then install playwright (browser management) and preinstall chromium plus its system
# dependencies via --with-deps. @playwright/mcp and @playwright/cli bundle their own
# playwright-core, which expects a different Chromium build than
# playwright@PLAYWRIGHT_VERSION installs, so that build is installed as well (second
# install line); without it neither can launch a browser. All three packages are
# pinned; upgrade deliberately.
ARG PLAYWRIGHT_MCP_VERSION=0.0.83
ARG PLAYWRIGHT_CLI_VERSION=0.1.22
ARG PLAYWRIGHT_VERSION=1.64.1
# playwright-core's exports map hides cli.js from require.resolve, so run the
# binary npm links for @playwright/mcp instead: it is the copy MCP actually
# loads, and it installs the Chromium revision that copy expects.
RUN npm install -g "@playwright/mcp@${PLAYWRIGHT_MCP_VERSION}" "@playwright/cli@${PLAYWRIGHT_CLI_VERSION}" "playwright@${PLAYWRIGHT_VERSION}" \
    && playwright-cli --help \
    && playwright install --with-deps chromium \
    && "$(npm root -g)/@playwright/mcp/node_modules/.bin/playwright-core" install chromium \
    && rm -rf /var/lib/apt/lists/*

# P3 — gated-exploit (skills/gated-exploit): exploitctl + gxmock, pure Python
#   3.12 stdlib, no network fetch (placed after the playwright layer so the
#   cached layers above are not invalidated). exploitctl is the only path to
#   the exploit lane: fixed template registry (v1: http-probe), fail-closed
#   gate (loopback and RFC-5737 TEST-NET are the drill path; anything off-box
#   requires an owner approval file whose SHA-256 binding covers the exact
#   target/method/path/timeout plus the engagement dir and a nonempty owner
#   `said` — any change invalidates it, rc=2), kill switch (STOP file refuses
#   before the child is born; `kill` signals the child's process group and
#   CONFIRMS it is gone), hard wallclock timeout, one JSONL receipt per run in
#   the engagement ledger. Same honest framing as P2: a gate, NOT an access
#   boundary — the agent shares the container's filesystem and admin token.
#   gxmock is the dedicated loopback drill sink (127.0.0.1:18765 only; it
#   self-checks bind and port). The build below proves the gate is live: bare
#   wrapper is rc=3, an unknown template is refused rc=3, an off-box run
#   without approval is refused rc=2 with the exact diagnostic, the sink
#   refuses any other port and any non-loopback bind, and a live drill against
#   the baked sink round-trips its UA marker (gx-drill-probe in the sink
#   request log) with a ledger receipt of status=ok http_code=200 mode=loopback.
COPY tools/exploitctl /app/gatetools/exploitctl
COPY tools/gxmock /app/gatetools/gxmock
RUN set -eux; \
    python3 -c "import py_compile; py_compile.compile('/app/gatetools/exploitctl', doraise=True); py_compile.compile('/app/gatetools/gxmock', doraise=True)"; \
    chmod 0755 /app/gatetools/exploitctl /app/gatetools/gxmock; \
    # exploitctl (the wrapper) on PATH; gxmock stays off PATH — only the \
    # wrapper may start it, mirroring P2's phishctl/gophish split. \
    install -m 0755 /app/gatetools/exploitctl /usr/local/bin/exploitctl; \
    urc=0; exploitctl >/dev/null 2>&1 || urc=$?; \
    if [ "$urc" != "3" ]; then echo "exploitctl: FAIL - no-arg wrapper did not exit 3 (got $urc)"; exit 1; fi; \
    trc=0; tmsg=$(EXPLOITCTL_DATA=/tmp/build-gx exploitctl run --template not-a-template 2>&1) || trc=$?; \
    if [ "$trc" != "3" ] || ! printf '%s\n' "$tmsg" | grep -q "not in registry"; then \
      echo "exploitctl registry: FAIL - unknown template not refused rc=3 (got rc=$trc)"; exit 1; fi; \
    gsrc=0; gsm=$(EXPLOITCTL_DATA=/tmp/build-gx exploitctl run --template http-probe --target 192.0.2.10:80 --method GET --path x 2>&1) || gsrc=$?; \
    if [ "$gsrc" != "2" ] || ! printf '%s\n' "$gsm" | grep -q "requires --approval FILE"; then \
      echo "exploitctl gate: FAIL - off-box without approval not refused rc=2 (got rc=$gsrc)"; exit 1; fi; \
    brc=0; bm=$(EXPLOITCTL_DATA=/tmp/build-gx /app/gatetools/gxmock 18764 2>&1) || brc=$?; \
    if [ "$brc" != "2" ] || ! printf '%s\n' "$bm" | grep -q "only serves 18765"; then \
      echo "gxmock port gate: FAIL - other port not refused (got rc=$brc)"; exit 1; fi; \
    hrc=0; hm=$(EXPLOITCTL_DATA=/tmp/build-gx /app/gatetools/gxmock 18765 0.0.0.0 2>&1) || hrc=$?; \
    if [ "$hrc" != "2" ] || ! printf '%s\n' "$hm" | grep -q "refused to bind non-loopback"; then \
      echo "gxmock bind gate: FAIL - non-loopback bind not refused (got rc=$hrc)"; exit 1; fi; \
    EXPLOITCTL_DATA=/tmp/build-gx exploitctl sink start --data /tmp/build-gx >/dev/null; \
    EXPLOITCTL_DATA=/tmp/build-gx exploitctl run --data /tmp/build-gx --template http-probe \
      --target 127.0.0.1:18765 --method GET --path "drill/build" --timeout-sec 10 >/dev/null; \
    EXPLOITCTL_DATA=/tmp/build-gx exploitctl sink log --data /tmp/build-gx | grep -q "gx-drill-probe" \
      || { echo "P3 drill marker: FAIL - sink log lacks the round-tripped UA marker"; exit 1; }; \
    EXPLOITCTL_DATA=/tmp/build-gx python3 -c \
      "import json; rows=[json.loads(l) for l in open('/tmp/build-gx/ledger.jsonl') if l.strip()]; r=rows[-1]; assert r['status']=='ok' and r['http_code']=='200' and r['mode']=='loopback' and r['template']=='http-probe', r" \
      || { echo "P3 receipt: FAIL - drill receipt is not status=ok http_code=200"; exit 1; }; \
    EXPLOITCTL_DATA=/tmp/build-gx exploitctl sink stop --data /tmp/build-gx >/dev/null; \
    rm -rf /tmp/build-gx; \
    pkill -f '[g]atetools/gxmock' 2>/dev/null || true; \
    echo "P3 bake: exploitctl gate + gxmock drill sink live (refusals proven, marker round-trip proven)"

# Track 4 — Stronger Offensive Arsenal (placed after P3 so cached layers above stay warm):
#   1. Azure CLI (az) in isolated /opt/azvenv (completes AWS/GCP/Azure 3-cloud coverage)
#   2. Schemathesis OpenAPI/GraphQL schema fuzzer in isolated /opt/apifuzzvenv
#   3. spa-recon (Playwright->ARTEX proxy authenticated SPA/BaaS harvester) + gql-audit
#   4. Custom high-signal Nuclei BaaS/GraphQL/OpenAPI/CORS/exposure templates (/opt/nuclei-custom)
ARG AZURE_CLI_VERSION=2.94.0
ARG SCHEMATHESIS_VERSION=4.34.4
RUN set -eux; \
    python3 -m venv /opt/azvenv; \
    /opt/azvenv/bin/pip install --no-cache-dir "azure-cli==${AZURE_CLI_VERSION}"; \
    ln -sf /opt/azvenv/bin/az /usr/local/bin/az; \
    AZURE_CONFIG_DIR=/tmp/az-check az version >/dev/null; \
    rm -rf /tmp/az-check; \
    python3 -m venv /opt/apifuzzvenv; \
    /opt/apifuzzvenv/bin/pip install --no-cache-dir "schemathesis==${SCHEMATHESIS_VERSION}"; \
    ln -sf /opt/apifuzzvenv/bin/schemathesis /usr/local/bin/schemathesis; \
    schemathesis --version
COPY tools/spa-recon /app/tools/spa-recon
COPY tools/gql-audit /app/tools/gql-audit
COPY templates/nuclei-custom/ /opt/nuclei-custom/
RUN set -eux; \
    chmod 0755 /app/tools/spa-recon /app/tools/gql-audit; \
    node --check /app/tools/spa-recon; \
    python3 -c "import py_compile; py_compile.compile('/app/tools/gql-audit', doraise=True)"; \
    install -m 0755 /app/tools/spa-recon /usr/local/bin/spa-recon; \
    install -m 0755 /app/tools/gql-audit /usr/local/bin/gql-audit; \
    spa-recon --help >/dev/null; \
    gql-audit --help >/dev/null; \
    HOME=/tmp/nuclei-val nuclei -validate -t /opt/nuclei-custom/; \
    rm -rf /tmp/nuclei-val

# Agent processes run as the executor with HOME and XDG_CACHE_HOME in the data
# directory (server/execpriv_unix.go); the browsers installed above stay in root's
# cache, which /root's 0711 lets the executor reach.
ENV PLAYWRIGHT_BROWSERS_PATH=/root/.cache/ms-playwright
WORKDIR /app
# Binary compiled from source in the build stage above.
COPY --from=build /out/artex /app/artex
# Daemon startup script: relaunches the process after a crash and forwards SIGTERM
# to artex — docker stop only signals PID 1; without forwarding, artex never receives it,
# cannot shut down gracefully, and is hard-killed by SIGKILL after 10 seconds.
COPY start.sh /app/start.sh
RUN chmod +x /app/artex /app/start.sh && mkdir -p -m 0700 /app/keys \
    && chmod 0711 /root
# No setuid or setgid programs (su, passwd, mount, bbot's chrome_sandbox, ...): an
# agent process runs as the executor and must not regain root through one, even
# when the container runs without docker-compose.yml's no-new-privileges.
RUN find / -xdev -perm /6000 -type f -exec chmod a-s {} +
COPY skills/ /app/skills/
RUN rm -f /tmp/bbot-dry.log /tmp/ids.py
# persistence points: data/ (traffic index, task files, transcripts) and keys/ (jwt.key, secret.key, via ARTEX_JWT_KEY_DIR)
VOLUME ["/app/data", "/app/keys"]
EXPOSE 8787 8788
HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
  CMD p="${ARTEX_PORT:-}"; if [ -z "$p" ]; then a=$(tr '\0' '\n' < /proc/1/cmdline | awk '/^-addr=/{sub(/^-addr=/,""); print; exit} /^-addr$/{getline; print; exit}'); p="${a##*:}"; fi; curl -fsS "http://127.0.0.1:${p:-8787}/api/health" >/dev/null || exit 1
ENTRYPOINT ["/app/start.sh"]
CMD ["-addr", ":8787", "-proxy", ":8788"]
