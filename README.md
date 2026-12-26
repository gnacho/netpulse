# NetPulse

<p align="center">
  <a href="README.md">English</a> |
  <a href="README.es.md">Español</a>
</p>

<p align="center">
  <a href="https://netpulse.cloudless.club"><img alt="Website" src="https://img.shields.io/badge/Website-netpulse.cloudless.club-blue"></a>
  <a href="https://demo.netpulse.cloudless.club"><img alt="Live demo" src="https://img.shields.io/badge/Live%20demo-demo.netpulse.cloudless.club-blue"></a>
  <a href="https://github.com/gnacho/netpulse/releases"><img alt="Release" src="https://img.shields.io/github/v/release/gnacho/netpulse"></a>
  <a href="https://github.com/gnacho/netpulse/releases"><img alt="Downloads" src="https://img.shields.io/github/downloads/gnacho/netpulse/total"></a>
  <a href="https://github.com/gnacho/netpulse/actions/workflows/release.yml"><img alt="CI" src="https://img.shields.io/github/actions/workflow/status/gnacho/netpulse/release.yml?branch=main"></a>
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/github/license/gnacho/netpulse"></a>
</p>

<p align="center">
  <a href="https://trendshift.io/repositories/223305"><img alt="#7 on GitHub Trending for Go, Nov 16, 2026" title="#7 on GitHub Trending for Go, Nov 16, 2026" src="https://trendshift.io/api/badge/repositories/223305" width="250" height="55"></a>
</p>

<p align="center">
  <strong>The pulse of your home network. Real time. No cloud.</strong><br>
  Watch your routers, draw your topology, score your network's health and get
  alerted, from a single self-hosted binary. Nothing ever leaves your LAN.
</p>

<p align="center">
  <a href="https://demo.netpulse.cloudless.club"><strong>Try the live demo</strong></a> ·
  <a href="https://netpulse.cloudless.club/features"><strong>Full feature tour</strong></a>
</p>

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/hero-en-dark.png">
    <source media="(prefers-color-scheme: light)" srcset="assets/hero-en-light.png">
    <img alt="NetPulse overview with a network health score, live traffic chart, AdGuard Home stats, WireGuard peers and the alerts feed" src="assets/hero-en-light.png" width="800">
  </picture>
</p>

## See it before you install it

You don't need a single router to see NetPulse working:

- **[demo.netpulse.cloudless.club](https://demo.netpulse.cloudless.club)** is the real app
  with a full sample network loaded, read-only, no sign-up. Click around, change
  the theme, switch languages, watch the live updates.
- **[netpulse.cloudless.club/features](https://netpulse.cloudless.club/features)**
  is the complete feature inventory: every screen and feature, with the
  technical decisions and the honest scope of each one.

## What you get

**Fleet overview and a health score that means something.** One 0-100 score
condenses latency, loss, uptime and temperature per router and for the whole
network, updated live every 5 seconds over SSE. Live WAN traffic against your
contracted plan, alert feed, AdGuard Home stats and WireGuard peers on the
same screen (that's the screenshot above).

**A topology map that draws itself.** Inferred live from the bridge FDB (and
LLDP where available, including LLDP-MIB on SNMP-managed switches): wired and
wireless clients under the router and port
they actually talk through, managed and inferred switches, Proxmox hosts with
their VMs nested, and WireGuard tunnels drawn from peer to Internet. Quiet
devices keep their place; nothing jumps around on refresh. Drag nodes to
arrange it and the layout stays yours.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/screenshot-topology-en-dark.png">
    <source media="(prefers-color-scheme: light)" srcset="assets/screenshot-topology-en-light.png">
    <img alt="Topology map with the gateway in the center, three access points, wired and wireless clients, an inferred switch and the WireGuard tunnel to Internet" src="assets/screenshot-topology-en-light.png" width="800">
  </picture>
</p>

**Every device, classified.** Hostnames, IPs, type detection (hostname
patterns + OUI), first seen, band and signal for Wi-Fi clients, and the router
each one is attached to. A static host that nothing else names, typically a
switch or a server that never takes a DHCP lease, still gets its name from a
forward-confirmed reverse lookup, done in the background and only for private
addresses. Label devices, reserve IPs, and see when something new shows up.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/screenshot-devices-en-dark.png">
    <source media="(prefers-color-scheme: light)" srcset="assets/screenshot-devices-en-light.png">
    <img alt="Device list with type icons, hostname, IP, band, signal strength and the router each client is attached to" src="assets/screenshot-devices-en-light.png" width="800">
  </picture>
</p>

**Per-router health at a glance.** Model, firmware, CPU, memory, temperature,
uptime and live traffic for each router, with port-level history and per-band
client splits. SNMP-polled managed switches are first-class citizens too, and
any unit can be paused without removing it: no polling, no alerts, history
kept.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/screenshot-router-en-dark.png">
    <source media="(prefers-color-scheme: light)" srcset="assets/screenshot-router-en-light.png">
    <img alt="Routers view with per-router cards showing model, firmware, CPU, memory, temperature and uptime" src="assets/screenshot-router-en-light.png" width="800">
  </picture>
</p>

**WAN speed tests, on demand or on a schedule.** Run a test from the server
whenever you need one, or schedule it by interval, weekly, monthly, or during
the quietest hour based on the previous seven days of traffic. Results stay in
SQLite with a seven-day chart and recent history. Choose M-Lab NDT (the default),
Ookla, Cloudflare, LibreSpeed or a custom HTTP endpoint, and get an alert when
download speed falls below your chosen percentage of the contracted plan.

**What it runs on.** The server is one static Go binary on any Linux box.
The agent is what talks to your routers, and how it gets there depends on
the platform:

| Platform | How the agent runs | Notes |
|---|---|---|
| OpenWrt (incl. GL.iNet) | Native `netpulse-agent` package (`.ipk`/`.apk`) | procd, UCI config, `luci-app-netpulse`, in-app install and upgrade |
| MikroTik (RouterOS) | External `routeros-pusher` in [netpulse-integrations](https://github.com/gnacho/netpulse-integrations/tree/main/routeros) | Read-only over the binary API (REST fallback): system, ports, DHCP, ARP, FDB, temperature, firmware and WAN traffic. Deployed and managed from the Integrations section |
| Asuswrt / Asuswrt-Merlin | External `asuswrt-pusher` in [netpulse-integrations](https://github.com/gnacho/netpulse-integrations/tree/main/asuswrt) | Static binary under `/jffs/netpulse` (Merlin layout), using `/proc`, `iw` and `lldpd`. Deployed over SSH from the Integrations section, key or password sign-in |
| OPNsense (firewall) | External `opnsense-pusher` in [netpulse-integrations](https://github.com/gnacho/netpulse-integrations/tree/main/opnsense) | Read-only API key with minimum privileges: system, interface counters, IPv4 ARP, WAN rates with an explicitly selected interface, memory and temperature. Beta |
| UniFi (self-hosted controller) | External `unifi-pusher` in [netpulse-integrations](https://github.com/gnacho/netpulse-integrations/tree/main/unifi) | Read-only, one site: gateways, switches and APs with ports and uplinks, clients with band and signal, gateway uptime. Deployed from the Integrations section |
| External router families | Separate Go pusher in [netpulse-integrations](https://github.com/gnacho/netpulse-integrations) | See the [external integrations guide](docs/external-integrations.md) |
| Managed switches | SNMP | Port states, speeds and LLDP-MIB neighbours |
| Realtek switches (RTL8372/8373) | Embedded beacon in the [RTLPlayground fork](https://github.com/gnacho/RTLPlayground) | Port state, byte rates and FDB over UDP. Advanced firmware setup, see the [Realtek switch beacon guide](docs/RTL-SWITCH-BEACON.md) |

Vendor integrations live outside the server on purpose. An OpenWrt router never
carries code for RouterOS, Bbox or another platform, and each integration can be
tested and released on its own schedule. Whoever owns the hardware validates it,
while NetPulse maintains only the shared ingest contract.

**And the rest of the tour:**

- **WireGuard**: peers with real names, latest handshakes, transfer per peer and the traffic of the last 30 days, built from persisted per-peer counters because the counters WireGuard exposes restart at zero with every peer.
- **AdGuard Home**: query stats, blocked share, top blocked domains.
- **Wi-Fi and roaming**: signal matrix per AP, 802.11r status, channel
  utilization, persistent roaming events.
- **Wi-Fi channel analyzer**: a real spectrum per radio, every network drawn on
  the frequency axis with a congestion score for every channel. It reads the
  air and advises; it never writes to your routers.
- **Fleet firmware upgrades**: upgrade OpenWrt devices from the UI, vanilla
  OpenWrt only (device list filtered, with an explanatory note).
- **Physical rack (Labs preview)**: draw your 19" rack, place your hardware and
  let NetPulse propose the cabling from the detected topology. Off by default.
- **Alerts that find you**: temperature, new device, firmware available, WAN
  down, agent issues; bell feed plus notification channels (native Web Push,
  ntfy, Telegram and outgoing webhook). Notification channels only carry
  alerts marked as urgent; the feed level (none / urgent / all) is configured
  separately in Alerts.
- **Multi-user**: bcrypt passwords, admin and viewer roles, per-user language
  (ES/EN/ZH/RU).
- **Installable PWA**: phone or desktop, live over SSE, light/dark themes.
- **A good OpenWrt citizen**: native `netpulse-agent` packages (`.ipk`/`.apk`),
  a `luci-app-netpulse` page, UCI config, procd init with self-heal. Or run the
  whole server on-box.
- **Self-updating**: the built-in updater checks for releases and applies them
  with an atomic swap.
- **MQTT + Home Assistant (opt-in)**: publish the fleet state (health, clients,
  per-router vitals and alerts) to an MQTT broker; Home Assistant discovers the
  entities on its own. Routers that expose themselves with NetGrip are not
  duplicated. Off by default and cloud-free: configured from the MQTT card in
  Settings (or with the `NETPULSE_MQTT_*` environment variables, or the
  equivalent `mqtt_*` UCI options on-box). Topics, entities and limits in the
  [manual](docs/manual.en.md#home-assistant-mqtt).

**An MCP server for your AI assistant.** NetPulse embeds a read-only
[MCP](https://modelcontextprotocol.io) server (streamable HTTP at `/mcp`) so
your assistant can query fleet status, per-router health, known devices,
WireGuard peers, AdGuard Home stats, the topology graph and active alerts
with an API token. Token-only auth (never the session cookie), rate limited,
every call logged for audit. Disabled by default: enable it with
`NETPULSE_MCP_ENABLED=1` and mint a token in Settings → API tokens. Keep the
port on your LAN: anyone with the token can read your whole network state.

That is still a selection: **[every feature is on the website](https://netpulse.cloudless.club/features)**,
one by one, and everything above is clickable in the **[live demo](https://demo.netpulse.cloudless.club)**.

## Get started in about five minutes

You need a Linux box with systemd (x86_64, arm64 or armv7; a small LXC or VM
is plenty) and OpenWrt/GL.iNet routers on your LAN. MikroTik, Asuswrt/Merlin,
OPNsense and UniFi controllers are supported through app-managed
integrations, and anything with SSH or SNMP can be added by hand (see the
folded section below).

**1. Install the server** on the box:

```bash
curl -fsSL --retry 3 -o /tmp/netpulse-install.sh https://raw.githubusercontent.com/gnacho/netpulse/main/install.sh && sh /tmp/netpulse-install.sh
```

The installer is plain, readable shell ([inspect it first](install.sh)): it
detects distro and arch, downloads the release verified against
`checksums.txt`, sets up a sandboxed `netpulse` systemd service, allows that
one group to open ICMP sockets so reachability can be measured rather than
guessed, and prints the initial admin password once. Re-running the same line updates;
`sh install.sh --uninstall` removes.

**2. Open the app** at `http://<server-ip>:3000`, log in with the printed
password and the gateway is already there: NetPulse finds it on first boot
via LAN discovery (a TCP :22 sweep with ubus/GL-UI fingerprinting).

**3. Authorize the SSH key.** The server generated its own keypair on first
boot. Copy the public key from **Settings → Fleet** and, on each router you
want to monitor, append it:

```sh
echo "<public key from Settings>" >> /etc/dropbear/authorized_keys
```

**4. Install the agents from the app.** Open **Routers** and scroll to the
agents table: every OpenWrt router gets a row, and routers without an agent
offer an **Install agent** button. One click and the server registers the
agent, pushes the right binary for the router's architecture, writes the
config and starts the service; it shows up as connected within seconds.
Routers the server cannot SSH into use the pairing token instead
(**Settings → Agent adoption**, see the folded section below). Asuswrt/Merlin,
MikroTik, OPNsense and UniFi controllers use the vendor pushers from the
Integrations section instead.

**5. Take it with you.** Install the PWA from your browser (Add to home
screen / Install app) and enable Web Push in Settings: alerts reach your
phone even with the tab closed.

Prefer to see it on your own hardware first? `DEMO_MODE=1 AUTH_PASS=choose-one ./netpulse` runs
the same app with a 67-device sample network, no routers needed. `AUTH_PASS`
is required even in demo mode: it protects the web session.

<details>
<summary><strong>Other install paths</strong></summary>

**OpenWrt packages.** Every release ships `netpulse-agent` and
`luci-app-netpulse` as installable packages (`.ipk` for OpenWrt 24.10,
`.apk` for 25.12, plus x86/64). Grab them from the
[latest release](https://github.com/gnacho/netpulse/releases):

```sh
# OpenWrt 24.10 (ipk)
opkg install ./netpulse-agent_*.ipk ./luci-app-netpulse_*.ipk

# OpenWrt 25.12 (apk)
apk add --allow-untrusted ./netpulse-agent-*.apk ./luci-app-netpulse-*.apk
```

The package ships an empty config, so point it at your server before
starting:

```sh
uci set netpulse-agent.main.server='http://<netpulse-server-ip>:3000'
uci set netpulse-agent.main.slug='<slug>'
uci set netpulse-agent.main.token='<64-hex token>'
uci commit netpulse-agent
service netpulse-agent enable && service netpulse-agent start
```

If the server can already SSH into the router, skip all of this and press
**Install agent** in the app: it does every step for you.

**Pairing token.** For routers the server cannot reach over SSH, Settings →
Agent adoption shows a reusable pairing token:
`install-agent.sh --pairing-token` (run from any machine that can reach both
the router and the server) registers the agent on first contact.

**Asuswrt / Merlin.** Support lives in the external
[`asuswrt-pusher`](https://github.com/gnacho/netpulse-integrations/tree/main/asuswrt)
integration. Build its static binary, create the router as type `external`
and copy the binary and environment file to `/jffs/`, which survives firmware
updates. The integration README covers boot startup and manual upgrades.

The pusher uses the portable probes for system data, wireless, DHCP, bridge
FDB, ARP and LLDP. Features that require `ubus` or GL.iNet services remain
absent, and the native agent upgrade and reinstall actions are not available.

From the Integrations section the app can also install the pusher for you
over SSH. An authorized server key is still the preferred path; when the
router only accepts passwords, like the dropbear of a stock Asuswrt, set the
password in the form and the server signs in with it. The password is stored
in a 0600 companion file next to the integration environment file, never in
the database, and a wrong password reports `ssh_auth_failed` instead of a
generic SSH failure.

**Latency sidecar.** Optional long-term TCP latency probes per router:

```bash
curl -fsSL --retry 3 -o /tmp/netpulse-install-collector.sh https://raw.githubusercontent.com/gnacho/netpulse/main/install-collector.sh && sh /tmp/netpulse-install-collector.sh
```

Each probe is a TCP connection to the router that is closed without authenticating, so a router with dropbear logs it as `Child connection` followed by `Exit before auth: Exited normally`. That is the probe, not a failed login. `PROBE_PORT` (default `22`) points it at a listener that does not log every connection, for example the router's web UI on `80`, and `PROBE_INTERVAL` (default `5s`) sets how often it runs.

The server reads the collector's series from the path in `COLLECTOR_DB`, and the installer writes it for you as a systemd drop-in when the server runs on the same host. When it does not, set it yourself on the server host, otherwise the collector samples into a database nobody reads:

```bash
systemctl edit netpulse-go   # [Service] Environment=COLLECTOR_DB=/var/lib/netpulse-collector/data/metrics.db
```

**Docker.** If you prefer containers over systemd, a server image with the
embedded UI and agent binaries is published on every release:

```bash
docker run -d --name netpulse -p 127.0.0.1:3000:3000 -e AUTH_PASS=choose-one \
  -v netpulse-data:/data --restart unless-stopped ghcr.io/gnacho/netpulse:latest
```

`AUTH_PASS` is required at boot (10+ characters); the port above is
published on loopback — publish on a LAN interface instead if you want the
panel reachable from other machines. Updates are `docker pull` + recreate;
leave the in-app updater alone in this mode. Full guide:
[docs/docker.md](docs/docker.md).

**On-box mode.** No spare box? The server itself runs on an OpenWrt router,
with UCI config and self-signed TLS with SPKI pinning.

</details>

## OpenID Connect (optional)

Register NetPulse as a confidential web client using the authorization code
flow with PKCE (S256). NetPulse appends `/api/auth/oidc/callback` to the public
panel URL. For the example below, register
`https://net.example.org/api/auth/oidc/callback` as the **GET** redirect URI.

Set the following in the server environment or `.env` and restart NetPulse
(recreate the container for Docker Compose):

```dotenv
NETPULSE_PUBLIC_URL=https://net.example.org
OIDC_ISSUER_URL=https://id.example.org/realms/home
OIDC_CLIENT_ID=netpulse
OIDC_CLIENT_SECRET=your-provider-issued-secret
OIDC_ALLOWED_GROUPS=netpulse-users,netpulse-admins
OIDC_ADMIN_GROUPS=netpulse-admins
OIDC_GROUPS_CLAIM=groups
OIDC_SCOPES=openid profile groups
```

Configure the provider to include group membership in the **signed ID token**
as a string or an array of strings. `OIDC_GROUPS_CLAIM` names the top-level
claim (default `groups`). Group names are comma-separated and case-sensitive.
Every login requires a match in `OIDC_ALLOWED_GROUPS`. `OIDC_ADMIN_GROUPS`
grants admin **only when creating an account**. Omit it to create all new
accounts as ordinary users.
`OIDC_SCOPES` defaults to `openid profile groups`; use `openid profile` if
your provider includes groups without a separate scope.

The first successful login creates a passwordless account named from
`preferred_username`, with a distinct name if already taken. Later logins
use the issuer and subject, never an email or username match. Keep `AUTH_PASS`
for local recovery. Changes to HTTPS settings that require a password must be
made by a local administrator. If agents use a different address, set
`NETPULSE_AGENT_URL` separately; it never affects the browser callback.

Use HTTPS (`http` is accepted only on loopback for development). Behind a
trusted TLS proxy, preserve the public host and port, overwrite forwarded
headers including `X-Forwarded-Proto: https`, and set `TRUST_PROXY=1` only
if clients cannot bypass that proxy. Leave `COOKIE_SECURE=auto`.

After the first login, manage roles in **Settings → Administration → Users**.
Changing a role signs the user out of NetPulse. Adding or removing the provider's
admin group does not change an existing account's role, even after signing in
again. To remove admin privileges, turn off **Admin** in NetPulse.

**Allowed groups are checked at login, not continuously.** If the groups claim
is missing or malformed, NetPulse denies sign-in but leaves existing sessions,
API tokens and push subscriptions intact. If the provider returns a valid
group list with no allowed group (including an empty list), NetPulse denies
sign-in, ends the account's sessions, removes its push subscriptions and
**permanently deletes its API tokens**. Restoring group access preserves the
local role but does not restore the tokens.

Until another login, existing sessions can last up to 30 days. For immediate
removal, revoke group access at the provider and delete the account in Settings.
Deletion alone does not prevent an authorized user from signing up again.

Disabling OIDC or switching issuers and restarting revokes sessions, API
tokens and push subscriptions for accounts from the previous issuer, without
deleting those accounts. OIDC sign-in starts are limited to 30 per IP per
minute. This limit does not apply to callbacks or local password sign-in.

## Updates and version history

Releases are signed, checksummed and pushed to your fleet by the built-in
auto-updater; the app shows a short human-readable "what changed" panel
before you update. The full version history lives in
[CHANGELOG.md](CHANGELOG.md) and on the
[releases page](https://github.com/gnacho/netpulse/releases); the plan ahead
is in [docs/ROADMAP.md](docs/ROADMAP.md).

## Documentation

- **[User manual](docs/manual.en.md)** (also in
  [Spanish](docs/manual.es.md)): every screen explained, menu by menu, with
  step-by-step procedures.
- **[Security and access](docs/SECURITY.md)**: what NetPulse can access over
  each channel (SSH, agent, SNMP, pushers), where credentials live, and how to
  run a unit without root SSH.
- **[Docker](docs/docker.md)**: optional container install path for the
  server, with compose and GHCR images.
- **[Website](https://netpulse.cloudless.club)**: the project in five
  minutes, with a [feature tour](https://netpulse.cloudless.club/features),
  FAQ and screenshots.
- **[Translations](docs/translations.md)**: how to add a language to the landing or to the panel, and what we check before merging it.
- **[Roadmap](docs/ROADMAP.md)**: what's done, what's next.
- **[Discussions](https://github.com/gnacho/netpulse/discussions)**: questions,
  ideas and shape-the-future talk.

## Big thanks

NetPulse wouldn't exist without [OpenWrt](https://openwrt.org/). The whole
premise of the project, that you can own and control your network hardware
instead of depending on a vendor's closed firmware, only works because
OpenWrt exists. If NetPulse is useful to you, the real credit goes to the
OpenWrt community.

This project is also shaped by its community: every issue, pull request and
real-hardware test makes it better. Thanks to everyone who has contributed so
far - the people and the work behind each release are named in the
[CHANGELOG](CHANGELOG.md) and in every release's notes.

If you want to send code, read [CONTRIBUTING.md](CONTRIBUTING.md) first: every
PR runs the full build and test suite, and new server code lives in its own
file with its test.

## Star history

[![Star History Chart](https://api.star-history.com/svg?repos=gnacho/netpulse&type=date)](https://www.star-history.com/#gnacho/netpulse&date)

## License

[AGPL-3.0](LICENSE)
