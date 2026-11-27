---
name: firmware-iot
description: "Invoke this skill when the target ships firmware or an IoT/edge device image (router, camera, PLC gateway, ESP device, embedded Linux, U-Boot) as a downloadable binary or as a scoped physical unit, and the questions are: what runs in it, what credentials are baked in, what the web UI and network services expose, and how deep the local attack surface goes. Static firmware analysis first; live device testing only with the scope naming the unit and its network."
---

# Firmware and IoT Analysis

Firmware is a closed appliance with someone's credentials baked in and a web UI that has been the same since 2019. The lane has two distinct shapes and the report must separate them: **static analysis of the provided image** (no device needed) and **live analysis of a scoped unit** (authorized, on a scoped isolated network). Start static; escalate to live only when the scope explicitly names the device and its network.

## Boundaries

- Static: work only on the firmware image the client provides. No flashing, no JTAG/UART, no physical access without a separate signed scope.
- Live: the device must be on a **scoped isolated network** (no path to the production LAN), the scope must name the unit by serial/model, and the window must be agreed. No DoS against the unit, no brick-inducing config changes, no writes to NVRAM/flash that persist across reboot — if a check requires it, stop and ask.
- Baked-in credentials are reported redacted (4+4) and **never reused** against anything other than the scoped unit. "The default admin password is X" is the finding; logging in with it against a *production* instance is not part of this lane.
- Extracted filesystems are analyzed read-only. No execution of extracted binaries unless the scope explicitly allows sandboxed execution (in which case: a disposable VM/container, no network egress).

## Checklist

### 1. Image inventory (static)

- [ ] `file <image>` for the container type; `binwalk <image>` (binwalk 2.3.4, the last Python release, baked from the pinned v2.3.4 tag / commit `cddfede7` with a visible 2-file importlib shim for Python 3.12; check with `binwalk --help`, there is no `--version` flag in 2.x) for the full signature map — firmware layout, filesystem offsets, compression.
- [ ] Extract: `binwalk -e <image>` or `binwalk --run-as-root -M <image>` (MEGA extraction) into a scoped working dir. Note every filesystem (squashfs, cramfs, ubi, ubifs, jffs2, ext4), every filesystem's mount point in the extracted tree.
- [ ] Bootloader: U-Boot banner in the image, `env` section, `bootdelay`, `uart` enablement, `console=` in the kernel cmdline — a reachable UART or an enabled console is a physical-access finding.
- [ ] Kernel: extract, note version, and `strings` for `CONFIG_*` that leak build options (`CONFIG_DEBUG_FS`, `CONFIG_KEXEC`, `CONFIG_MODULE` for a module-loadable kernel).

### 2. Embedded credentials and secrets

- [ ] `rg` over the extracted tree for: default `admin`/`root` password strings, hardcoded API keys, SSH host keys (a shipped known host key is a finding), TLS private keys (a private key in firmware is critical), hardcoded `snmp` community strings, hardcoded database DSNs.
- [ ] Config files: `/etc/passwd` (uid 0 with a password hash — crack it offline with `hashcat` against the baked hash, report the plaintext), `/etc/shadow`, `shadow` for a web UI session secret, `httpd.conf`/`nginx.conf` for a default backend.
- [ ] Encryption at rest: is the config partition encrypted? A "secure" appliance shipping its config in plaintext is the finding.

### 3. Services and web UI (static)

- [ ] `strings` + `file` on the init scripts and the web server binary: what listens on what (port, protocol, bind address — `0.0.0.0` vs `127.0.0.1`).
- [ ] The web UI: extract its routes, note every parameter that reaches a privileged action (`?cmd=`, `action=`, `page=`), and the auth check for each — a missing or bypassable auth check on a config endpoint is the headline finding.
- [ ] `telnetd`, `sshd`, `dnsmasq`, `tftpd`, `upnp` (SSDP), `snmpd`: each enabled service is an entry point; note default ports and whether the service is `0.0.0.0`-bound.
- [ ] UPnP/SSDP: a device exposing UPnP on a user-facing interface is a classic lateral-movement path (a host on the LAN can open ports on the device's NAT).

### 4. Network behavior (static inference, live confirmation)

- [ ] From the binary: outbound endpoints the device phones home to (telemetry, update check, NTP). A hardcoded update server that the client cannot control is a supply-chain finding.
- [ ] Live (scoped unit only): `nmap -sV -p-` on the scoped IP, capture one boot to see what it connects to, and confirm each static finding against the running service. A static finding that does not reproduce live is downgraded to informational.

### 5. Update path and supply chain

- [ ] Firmware update mechanism: is it signed? A plain HTTP or unsigned update path is a critical supply-chain finding (anyone on the network path can replace the image).
- [ ] `strings` for the update URL; confirm whether the device verifies a signature or a checksum (a SHA-1 checksum is not a signature).
- [ ] `trivy` against any extracted container/OS package list if the firmware is containerized.

## Evidence standard

Each finding states: the image sha256 (reproducibility), the exact file and offset in the extracted tree, the extraction command, the credential/secret redacted to 4+4, the service/port/protocol, and the one demonstrated scope-check. Static findings are marked **static** and live-confirmed findings are marked **live** — a static finding that was not reproduced on the scoped unit must say so explicitly, because the client needs to know which ones are theoretical. The report separates "what is in the image" from "what is reachable on the network," because they are different risk classes and different fixes.
