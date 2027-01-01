# Security and access

This page lists what NetPulse is allowed to access on your network, how it
authenticates to each device, where credentials live, and how to run a unit
without root SSH.

## Channels

### Agent (recommended)

The native agent (`netpulse-agent`) runs on the OpenWrt unit, polls locally and
POSTs a payload to `/api/ingest/agent`.

- **Auth**: a per-unit token (64 hex) sent as `Authorization: Bearer`. The
  server stores only its SHA-256 in the `kv` table (`agent.token.<slug>`); the
  token is shown once when it is created.
- **Commands**: the agent keeps a long-lived `GET /api/agents/<slug>/stream`
  (SSE) connection and only accepts four events: `refresh` (poll now), `apply`
  (approved configuration changes), `upgrade` (self-update), `firmware_upgrade`
  and `config_backup`. Anything else is ignored.
- Agent self-upgrade verifies the SHA-256 sent by the server before swapping,
  keeps the previous binary and only reports success once the restarted binary
  confirms to the server; otherwise the previous binary is restored.

### SSH (root)

When a unit is not agent-only, the server polls it over SSH as root, because on
OpenWrt the data the panel reads (ubus, iwinfo, `/etc/config`, package tools and
`owut`) is root-only.

- **Key**: the server generates an Ed25519 pair at
  `<DATA_DIR>/.ssh/id_ed25519` (private key mode 0600). Only the public half is
  exposed, through the admin-only `GET /api/config/sshkey`;
  `POST /api/config/sshkey/rotate` replaces the pair. Host keys are pinned in
  `<DATA_DIR>/.ssh/known_hosts`; if a host key changes, polling stops until an
  admin accepts the new one.
- **No router password and no personal SSH key are stored anywhere.**
- **Polling only reads.** Every write is a separate endpoint that requires an
  admin session (or an admin-scoped API token):
  - agent install/reinstall and rearm (over SSH, or over the agent stream when
    the agent is connected)
  - firmware backup over SSH (`POST /api/firmware-backups/{routerId}`) and
    firmware upgrade (`POST /api/firmware-upgrades/{routerId}/upgrade`, over SSH
    or through the agent stream)
  - configuration backup, over SSH or through the agent stream
  - SSH key rotation and host key acceptance
- On an **agent-only** unit, polling and those commands use the agent path and
  SSH is not used.

### SNMP

Read-only polling: bridge FDB, LLDP neighbours, port state, bridge address and
MikroTik temperature. Community strings and v3 credentials live in the server
database per unit. SNMP is never used to change a device.

### External pushers and beacons

- External pushers POST to `/api/ingest/agent` with a per-unit token (same
  SHA-256 check as the native agent).
- Realtek switches send UDP beacons. Pairing uses a one-time token; the server
  never connects to the switch.

### Browser and API tokens

- The panel authenticates with an `HttpOnly`, `SameSite=Lax` session cookie
  (marked `Secure` when served over HTTPS). Sessions last 30 days.
- API tokens (`Authorization: Bearer`) are hashed at rest and carry a `read`,
  `write` or `admin` scope. Mutations validate the `Origin` header (CSRF
  defence).
- Share links are read-only, expire, and only reach a closed allowlist of `GET`
  routes (optionally scoped to one unit, one site or one device).

## Defaults

- Polling is read-only. Every write needs an explicit request from an admin
  session or an admin-scoped token.
- NetPulse needs no cloud account.
- The daily instance count is off in new installations. When it is on, the
  server sends a request once a day to `netpulse.cloudless.club` with a random
  installation id, the version, and the OS and architecture. It was on by default
  up to 2.62.0, and **an installation that was already sending it keeps sending
  it after an update**. `NETPULSE_TELEMETRY=0` turns it off for good, and
  `NETPULSE_TELEMETRY=1` turns it on.
- Besides the units you configure, NetPulse connects on its own to:
  - `netpulse.cloudless.club`, every 6 hours, for the announcements shown in the
    panel. Nothing about the installation is sent.
  - GitHub, to check for new versions of NetPulse and NetGrip.
  - `downloads.openwrt.org`, for the public OpenWrt releases index.
  - `1.1.1.1` and `9.9.9.9`, pinged once a minute by the main router for Internet
    health. Settings changes the addresses or turns it off.
- Speed tests, notification channels and integrations connect to their own
  services when you use them.
- All server state lives in `<DATA_DIR>`: the SQLite database, the SSH key and
  configuration backups.

## Running without root SSH (agent-only)

- Per unit, set the inventory mode to `agent` (the `agent_only` flag). Polling
  then comes only from agent pushes, with no SSH fallback. The agent stream
  carries self-upgrade, firmware upgrade and config backup.
- The initial install still needs root once: `install-agent.sh` copies the
  binary, init script and environment file over SSH. After that the unit can be
  hardened and SSH access removed.
- A non-root SSH user is not supported. OpenWrt's rpcd ACLs cover part of ubus,
  but not `/etc/config` reads, package installation or `owut`, so it would drop
  panel features (agent install and firmware upgrade from the panel). If that
  trade-off is needed, put an SSH proxy in front of the units.

## Reporting a vulnerability

Please open a private security advisory from the Security tab of the GitHub
repository instead of a public issue.
