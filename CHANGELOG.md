# Changelog

Todos los cambios notables de NetPulse se documentan en este fichero.

El formato se basa en [Keep a Changelog](https://keepachangelog.com/es/1.1.0/),
y este proyecto se adhiere a [Versionado Semántico](https://semver.org/lang/es/).

## [Unreleased]

### Fixed
- The collector retries after 5 seconds when it cannot read the list of routers. Before, it waited 5 minutes without measuring latency (#2678).
- A manual attach without a port takes it from LLDP or from the bridge table, whichever names the same parent (#2677).

## [2.64.0] - 2027-01-02

### Added
- The page of each router lists what it lets in from the Internet: port forwards, firewall rules and UPnP mappings, with the device each one leads to. It is read from the router's configuration, nothing is scanned. A new opening raises an alert, and the ones found on the first reading do not. Needs agent 3.0.67 (#2671).
- The list of integrations shows when there is a new version and the button says which one it installs. Settings counts the pending updates (#2668).
- Wi-Fi clients of an access point that does not report VLANs get theirs from the gateway (#2663).

### Changed
- The console of an RTLPlayground switch is no longer read when it is registered as an external unit. Register it as a managed switch to get the firmware and uptime of a switch whose beacon does not send them.

### Fixed
- An integration could not be installed or updated when its last release was not among the 30 most recent ones of the integrations repository (#2668).
- A device seen in more than one VLAN is left without one instead of showing an arbitrary one. Needs agent 3.0.67 (#2663).

### Security
- The password of the RTLPlayground switch console is sent only to the address saved for a managed switch. Before, it went to the source of the UDP beacon, so anyone on the network with the agent token of one unit could receive it when `NETPULSE_BEACON_LISTEN` was set (GHSA-qh5g-5cjf-6cr5).

## [2.63.1] - 2027-01-01

Replaces 2.63.0, which was withdrawn the same day. Installations that got it are offered this one.

### Added
- The rack canvas can be exported and imported as a portable JSON file (#2590). The export carries racks, mounts, cables and device profiles with a schema version. A redacted variant replaces MAC addresses, labels and locations with placeholders so a design can be shared. The import validates the whole result before writing (overlaps, unknown ports, cable capacity), has a dry run that reports what would change, can merge with or replace the current canvas, and saves a backup of the previous canvas in the data directory first.
- The rack elevation can be exported as an SVG or PNG image from the Rack toolbar (#2591). The dialog picks the current rack or all of them, dark or light theme, cable labels on or off, and has a redacted variant that hides labels and locations. The SVG comes from `GET /api/racks/elevation.svg` and the PNG is rendered in the browser at twice the resolution from that same SVG.
- A Problems panel on the rack canvas lists what is wrong or contradictory: mounts that overlap or do not fit, cables on a port or device that is gone, stored ports that do not match the ones the device reports, cables that contradict what is detected, detected links with no cable drawn, and manual cables that detection does not confirm. Each entry highlights the mount or cable (#2592).
- The topology map has a full-screen mode, on desktop and on mobile. The search, the filters and the selection are kept, and Esc leaves it (#2599).
- Changing your password offers to revoke your API tokens too. It is off by default, and the form says that the tokens keep working otherwise (#2626).
- The workloads panel of a Kubernetes node shows the role of the node and whether it is ready, when the agent reports them (#2589).

### Security
- Only an administrator can set the address that agents use to reach the server, and it is checked and quoted before it reaches a router. Before, anyone with a session, a read-only API token or a share link of the whole network could plant a command that ran as root on a router the next time an agent was reinstalled or upgraded (GHSA-p8xw-966j-6g4v, #2598).
- The agent no longer sends SAE, RADIUS and WEP secrets, the WPS PIN or the 802.11r key lists with the wireless settings. The server drops them from the pushes of older agents and removes the ones it had stored when it starts. Backups made before can still contain them (#2660).
- The line that installs an agent no longer retries the download without checking the certificate when `curl` is missing and the server uses its own certificate authority (#2661).
- The limit of five failed sign-ins also holds when several attempts arrive at once, and redeeming a share link or an enrollment code no longer resets the count (#2611).
- An API token without the `admin` scope can no longer delete an `admin` token (#2611).
- The helper that applies stable self-updates only accepts a full version and the file the server prepared, and installs the same copy it verified. Existing installations get it the next time `install.sh` runs (#2610).
- The list of switches waiting to be paired holds up to 256 entries (#2630).

### Changed
- Updated the Go modules and the frontend packages, with `framer-motion` 15 (#2658, #2659).
- The daily instance count is off in new installations. Installations that were already sending it keep doing so until you set `NETPULSE_TELEMETRY=0`. The security document lists every connection that NetPulse makes on its own (#2607).
- The uplink of each unit is worked out once from manual attachments, LLDP and FDB, and the map, the unit detail and the client list all use that result. A stale manual attachment can no longer leave two units hanging from each other (#2578).

### Fixed
- The PNG export of the topology works again. The browser blocked the image because of the content security policy (#2594).
- AdGuard Home in standard mode counts and lists its clients, up to the 100 that AdGuard Home reports. The counter was always 0 and the list empty (#2596).
- With "only unread" on, an alert stays listed while it is open (#2662).
- The cable visibility selector of the rack works. All cables were drawn in its three modes (#2605).
- The AdGuard module keeps the DNS servers that the router already had. Turning it on and off deleted them, and while it was on dnsmasq kept using the resolvers of the provider as well (#2614).
- A change that fails after it was saved on the router is undone. The agent reported a failure and left the router with the new settings. The router needs the agent of this version (#2614).
- The agent waits up to 60 seconds for a service to open its port instead of 10. On a slow router AdGuard takes more than 20 to start and the change was given up as failed (#2638).
- The database download includes the latest changes. It could miss what had not yet been moved to the main file, and two downloads at once could mix (#2612).
- A configuration backup over 10 MiB is rejected with an error instead of being cut and stored (#2612).
- The daily history no longer has a gap when the collector was off at the time of the nightly job (#2621).
- The live stream stays open for API tokens. It closed after the first event (#2627).
- An agent can download its package with its own token, and uninstalling an agent uses the SSH port configured for the unit (#2617).
- `install-agent.sh --update-netgrip` works, on every architecture that NetGrip is built for, and checks the sum of the package before installing it (#2619, #2640).
- When one of the changes to a device on the router fails, the ones already staged are discarded instead of waiting for the next save (#2624).
- The API answers with an error when the body of a request is invalid. Thirteen endpoints did not say what was wrong (#2625).

## [2.62.0] - 2026-12-28

### Added
- The panel speaks ten languages: German, French, Italian, Portuguese, Japanese and Korean join English, Spanish, Chinese and Russian, with every catalog complete and the plural forms each grammar needs. Dates, numbers and notifications follow the language picked in Settings, and a test fails when a new string lands without all its translations (#2572).
- Mobile connection panel on the detail page of a unit with a modem managed by `wwand`: signal of LTE and 5G apart (RSRP, SINR, RSRQ, RSSI), the carriers in use with their band and total bandwidth, temperature and warnings for a blocked SIM, roaming or heat, and the history of each figure for 24 hours, 7 days, 30 days and 12 months. Readings are kept for 30 days and then as one average per day. No SIM or device identifier is read or stored (#2408).
- Internet health on the overview: latency and loss to a few addresses, and the list of outages with their start and length, for the last 24 hours, 7 days or 30 days. The agent on the main router pings `1.1.1.1` and `9.9.9.9` once a minute, and it counts as an outage when none of them answers twice in a row. Rounds wait in the router's memory until the server has them, so an outage that also cuts the router off from the server is still recorded with its real times. It is on by default, and Settings changes the addresses or turns it off. The main router needs the agent of this version (#335).
- Each Internet outage says how far the connection got: the router had no connection to the provider, the first hop after the router did not answer, or the route stopped after a given hop. The main router traces the route when an outage is confirmed and compares it with the usual one, which it refreshes every 6 hours (#343).
- An "Internet is back" alert, with how long the outage lasted. It also closes the "Internet down" alert, which used to stay open forever (#335).
- Internet health can check DNS too, to tell a line that is down from a line that works with a DNS that does not answer. The main router sends one query a minute to each of the resolvers you enter, up to 2, and the panel shows their latency next to the ping and warns when the ping answers and no resolver does. It never counts as an outage. It is off by default, and the main router needs the agent of this version (#2576).
- A wireless station can name the AP it is on (`apBssid`, from the agent or from a UniFi controller). When that AP belongs to another unit of the fleet, the station is attributed to that unit. Under one controller, the station also carries the graph node of its AP (#2570).
- Roam events and the presence timeline tell access points apart inside one router: a station that changes AP on the same router writes a roam event with the new AP, and the presence spans are cut by AP. The device detail, the presence tooltip and the roam events show the AP (#2570).
- The panel shows the AP of a wireless station: its name (or BSSID) in the device detail, the AP in the presence timeline tooltip and a chip on each roam event that carries one (#2570).
- The agent reports the 802.11s mesh interfaces of a unit in its payload, the first piece of the mesh topology work still open (#2581).
- Telegram alerts can go to a topic of a group, and through a proxy (HTTP or SOCKS5) in networks that block Telegram. Both are optional fields in the Telegram settings (#2556).
- An optional Apprise channel under Settings > Notifications: an administrator enters a saved Apprise API endpoint (`/notify/<key>`) and an optional destination tag, and can send a test with the saved settings. The endpoint is write-only and treated as a credential, redirects are not followed, the URL is not written to logs or errors, and the channel is off by default with its own urgency setting (#2574).
- Channels marks the access points that are offline, since what it shows for them is their last known data (#2517).

### Fixed
- The "Internet down" alert and the WAN latency work without configuring anything. They depended on a ping that the agent only did when `NETPULSE_WAN_TARGET` was set by hand, which the installer never does. They now come from the internet health check (#335).
- The Telegram bot token no longer shows up in the log or in the settings page when Telegram cannot be reached. The same applies to the webhook URL, which carries the secret in services like Slack and Discord.
- Changing the Telegram settings no longer asks for the bot token again, and Telegram no longer shows as not configured when it is (#2556).
- The About card shows the running server version from `/api/health` instead of the version written in `package.json`, which was never bumped on release (#2521).
- The firmware alert for a version reported by an agent comes back once per unit and names the reported version, instead of repeating every five minutes with an empty target (#2514).
- The Channels, Firmware and Roaming unit selectors sort by name with the gateway first. Their comparator never returned zero, so the name comparison never ran (#2526).
- Alerts that were open before a server restart now close when they should, so a weak client does not stay open forever or get a second alert (#2529).
- Daily history no longer loses the partial day at the edge of the 35-day window, and days already truncated are repaired. The same fix covers the 5-minute rollup and the port and client bandwidth series (#2528).
- A release is no longer offered before its files are uploaded. The release workflow creates the release as a draft until all assets exist, and the updater refuses a version whose checksums or binary are missing (#2530).
- The 24 h WAN total no longer turns missing samples into traffic. Each sample counts for the time since the previous one, up to 10 minutes (#2532).
- After an in-app update, the health check uses the address in `NETPULSE_BIND` instead of only `127.0.0.1`, and an HTTPS-only answer counts as up, so an installation bound to a LAN address no longer rolls back a good update (#2534).
- The update history shows the reason an update failed, including an update that was rolled back after the new version started (#2535).
- The expired share link page shows its texts instead of raw keys such as `share.invalidTitle` (#2536).
- A failed request shows an error with a retry button instead of empty data in port traffic, AdGuard clients and update history, and the port chart ignores a late answer from a previous selection (#2537).
- A unit that does not answer SNMP no longer holds the polling round of the whole network for 240 s. NetPulse asks once and skips the table walks when the unit fails, which takes 12 s at most (#2546).
- Usteer kicks, re-anchoring, DAWN decisions and the roaming event reader use the SSH port configured for each unit instead of port 22 (#2545, #2548).
- A client seen by two satellites stays on one unit instead of moving at random between them, and its port memory follows the same order (#2533).
- The arm64 Docker image ships an arm64 binary, the build fails if the binary does not match the image architecture, and pull requests build both platforms (#2550).
- The collector installer upgrades an existing unit in place and reuses its binary, data directory, database path and port instead of rewriting a unit with a different layout and pointing the server at an empty database (#2524).
- The NetGrip version lookup reads the latest tag from the GitHub redirect and caches failures, so it no longer exhausts the anonymous GitHub API quota for every device behind the same IP (#2561).
- Channels draws each network over the channels it really uses on 2.4 GHz and 5 GHz, and the occupancy strip lines up with the chart (#2527).
- A wired client behind a WDS satellite is attributed to the satellite instead of appearing as a Wi-Fi client of the main access point (#2531).

### Removed
- The WiFi SLE card and its `/api/wifi-sles` endpoints. Nothing ever measured those values, so the card never had data to show (#342).
- The `/api/path/*` endpoints, which were always empty. Internet outages now say where the route stopped (#343).

## [2.61.0] - 2026-12-24

### Added
- Optional OpenID Connect sign-in alongside local accounts, off until configured. Every sign-in needs a group from `OIDC_ALLOWED_GROUPS`, and `OIDC_ADMIN_GROUPS` only sets the role of a new account, so a demotion made in NetPulse survives the next sign-in. The groups check fails closed and tells two cases apart: a readable list with no allowed group is a confirmed loss of access and revokes sessions, push subscriptions and API tokens, while a claim that is missing, malformed or an Azure AD overage reference denies the sign-in without revoking anything. A local administrator is always kept. Changing a user's role or deleting them now signs them out at once, for local accounts too (#2508).

### Fixed
- A host that offers a key type NetPulse has not pinned is no longer reported as a changed host key. The SSH client advertised its default algorithm list, which puts ECDSA ahead of RSA, so a router with both keys presented the ECDSA one while `known_hosts` held the RSA one, and the connection was refused as a security event for a host whose keys never changed. Measured on a live instance: three of four routers refused after a restart, with the pinned RSA key and the presented ECDSA key both live on the same host. The handshake now asks for the algorithms that are actually pinned, and falls back to an unrestricted dial when the host offers none of them, so a genuine re-key still reports as a changed key (#2510).
- During the SSH backoff the error kept the reason the last dial failed. It used to answer with a generic error, so a changed host key showed on the first poll and turned into a plain offline on the next, and integrations got `ssh_failed`. A changed key or rejected credentials now keep their banner for the whole window, and accepting the key or setting a password clears the backoff (#2512).
- A device that was once on Wi-Fi and is now on a cable to the gateway shows as online again. The Wi-Fi memory kept for up to 90 days vetoed the gateway's forwarding table and ARP for that MAC, so the device stayed offline. It now only discards forwarding entries learned on an uplink port, and a confirmed ARP entry always counts (#2516).
- Channels lists every unit with Wi-Fi radios, with or without clients. The selector filtered on the per-band client count, so an access point with nobody on it dropped out of the list and the list kept changing. Units are listed from the radios of their last report, and a unit that has not reported yet stays listed. The Roaming access point filter had the same check (#2517).

### Security
- `es-toolkit` updated to 1.54.0 for a high severity advisory in `compat.template`, a transitive dependency of the charts library (#2515).

## [2.60.0] - 2026-12-22

### Added
- A fleet spread across two sites is now drawn as two sites. The site label has existed since #2269 and the map already used it for the ring colour, but the drawing ignored it: units in a house kilometres away came out in the local gateway's access point arc, 280 px from a router they share no cable with, with their clients mixed in with the neighbouring AP's. The question a per-site map exists to answer, which site lost its network, could not be asked of it.
- The map now lets you choose which sites it draws, and units in a remote site are back in the links table. Drawing every site at once is the right default for a small fleet and unreadable for a large one; hiding them from the table was never right at all.
- The agent reads WWAN modems from `wwand`, with a cadence of its own. A mobile CPE used to report as if it had a cable: no cell, no signal, no word on whether the module was throttling on temperature. The daemon knew all of it and nobody was asking. The section costs around 840 bytes per push, so it has its own interval and can be turned off where it means nothing.
- A unit behind a metered link can be polled on its own cadence. Measured on the reporter's case, 1048 B every 120 s per router over SSH is some 22 MB a month against a 2 GB cap. The mechanism existed since #414 but only for SNMP.
- And the agent's push cadence is editable from the panel too. The column has existed since #1476 and the reinstaller already read it, but nothing could write it, so the only way to change it was reinstalling the agent by hand with a different `NETPULSE_INTERVAL`. Changing it now reinstalls the agent, because that is where the cadence actually lives.
- NetPulse now notices when one direction of the line stops being measured. It already throws away traffic readings too high to fit through the equipment's own cables, but a direction that simply disappears was watched by nobody, and that turns out to be the case that really goes unnoticed: the audited instance spent nineteen days publishing a download of zero while the upload peaked at 593 Mbps, with a perfect health score and not one alert. Of the ninety hours in the last week with the upload above 20 Mbps, all ninety had the download below half a megabit. The rule is deliberately slow: six hours of evidence with the other direction clearly busy, because an idle line has both directions near zero and that proves nothing, and an alert that fires the first evening somebody uploads a video would not be believed. It works in both directions. And when the cause is known it says so: a unit that has not resolved which interface its counters come from, on a PPPoE line over a VLAN, is the signature of the hardware offloading bug fixed in 2.59.0, where the return path never reaches the logical device and the download reads as zero. In that case the alert says to update that unit's agent rather than sending anyone to check the line.
- The collector now reports its version, so a stale sidecar stops being invisible. It has no update path, so an installation keeps whatever build it was first installed with, and nothing anywhere said so: the audited one was four months and fifty versions behind the server next to it. The version travels through the collector's own database, which the server already reads, rather than through its health endpoint, which listens on loopback and may belong to another machine. Settings shows it next to the app version, flagged when it is older, and a collector too old to report a version at all says precisely that, since not reporting one is itself the answer. Updating the collector is still a manual step.

### Fixed
- An apply interrupted by a crash or a reboot no longer leaves the router on a half-written config. The executor kept its snapshots in memory only: if the agent died, procd restarted it or the router rebooted after the commit, nothing restored anything. Snapshots, affected services and a deadline now go to flash just before the commit, a detached watchdog restores them at the deadline, and a leftover marker is resolved at agent startup before anything else runs.
- A plan built against a device state that has since changed is refused instead of applied. Plans were applied from the diff captured when they were created, with nothing checking that the router config still matched. The server now records a digest of every affected UCI config at creation and the agent re-reads them before staging.
- A site cut off from the server is one alert again, not four. The suppression graph is documented as a parent-child hierarchy and built a star: every unit hung off the local gateway, including units kilometres away behind a tunnel. Since that gateway stays perfectly alive when the tunnel drops, nothing was suppressed and four units there meant four urgent criticals and four notifications.
- The unit that suppresses an alert is named the way the rest of the page names it. The feed said "Suppressed by fam-gw" while the page next to it called that same unit "Family": the field carries a slug and it was interpolated as-is.
- The fleet's modem is a real node on the map instead of an implied cloud. When the way out is a CPE of the fleet, the map drew it in the access point ring and hung the internet node off the gateway, which inverts the direction of the world: the unit everything leaves through appeared downstream of what feeds it.
- A unit at the far end of a tunnel is no longer labelled "Cable 1G". It was drawn with the same uplink as the AP down the hall, carrying the negotiated speed its parent measured on a port that does not exist, and the links table said "Cable, 1 Gbps" of a site that can be hundreds of kilometres away.
- A site tunnel is drawn once, between the two units it joins. It used to appear twice: as a chip hanging off the internet node, like somebody's phone, and again as the link between that unit and the gateway, with two matching rows in the links table for a single WireGuard line.
- A site tunnel stops being drawn as somebody's laptop. The peer type existed since the WireGuard panel was written, but outside the demo dataset it was unreachable: a peer's type is copied from the NetPulse device whose IP matches, and the far end of a site tunnel is not a client of the LAN, so that lookup never hit.
- The fitted view and the exported file frame the whole map. Measured with `getBBox()` on the live demo, the content ran from x 55 to 1051 and y -31 to 750 inside a 1000 by 850 viewBox, so the view everyone lands on cut two client chips off the right and the internet node off the top while leaving 100 units of blank space at the bottom.
- And the fitted view stops being cut when the drawn content exceeds the zoom cap, which is the same symptom arriving by a different route on a large fleet.
- Map text stops shrinking below legibility on narrow viewports. Labels are sized in viewBox units, so their real size on screen is the nominal one times the view scale, and that scale drops with the window.
- A node label no longer sits on top of its corner badge. The badges (LLDP, +N) are pinned to the top right of the icon and the second line of the label landed exactly there, visible in the demo's default view with no zoom or pan.
- On a phone, dragging a node downwards inside the topology map no longer reloads the page. It triggered the app's pull-to-refresh: the page reloaded whole, edit mode switched off and any unsaved layout was lost.
- A connected agent rejected over HTTP no longer reports as "agent not connected". The 409 from agent commands carries two different codes and the client collapsed them into one, so a panel served over plain HTTP, where privileged commands require HTTPS, blamed the agent instead.
- Applying a plan that gets refused shows the reason instead of the server's JSON. The error body was thrown as-is and painted with `String(e)`, so the screen read `Error: {"error":"insecure_agent_transport",...}`.
- The fleet's "upgrade all" summary says what actually happened, in the reader's language. The button printed the server's sentence verbatim, in Spanish, and that sentence said the same thing whatever the outcome: measured in the handler, a fleet already up to date and a unit that never reported both produced "upgrade enviado a 0 de 1 agentes".
- The i18n module can be imported without a browser. It read `localStorage`, the bundler's injected variables and `document.documentElement` at module scope, so importing it from Node blew up before running anything, and with it most of the pure logic that does not live in a component.
- The agent's neighbour scan logs through the embedder's logger instead of the global one. NetGrip embeds the agent and passes a logger precisely to keep informational lines out of its error stream, and the scan's four lines went around it.
- The landing's front page map now comes from the app itself. The page carried its own copy of the topology model, deliberately unbuilt, with nothing to warn when the copy and the product drifted apart. They already had: the modem as a real node, the ordering of urgent and down peers and the tunnel label were in the product and not in the copy, so the page selling the map showed a map the product no longer draws.
- The alert feed no longer accumulates copies of the same alert. A condition that re-fired outside the five minute dedup window was prepended as a second entry with the same id, while the table that persists it keys on that id and kept one row, so the feed and the log disagreed and a restart quietly repaired the feed by rebuilding it from the table. Measured on a live instance: 58 alerts for 57 distinct ids. With a cap of 100 entries, one flapping alert could fill the feed with itself and evict everything else. The id of a failover alert also stopped depending on the wall clock, since a failover and its recovery are two different events and the id is what keeps them apart.
- The three WireGuard entries in the health breakdown are translated again. The score explanation on the front page is built by the server as plain text and the app matches it by shape to translate it; the WireGuard reasons were added later and nobody added their shapes, so a reader in English, Russian or Chinese got those three lines in Spanish while every other line around them was translated.
- The WAN and Wi-Fi bars on the front page measure something. Both were initialised to a hundred and never touched again, so two of the four health bars were constants: a WAN that had been flat for nineteen days still scored a perfect hundred, and so did a Wi-Fi nobody had looked at. WAN now scores packet loss, latency and a dead line; Wi-Fi scores the share of wireless clients below the weak signal threshold already configured in Settings, rather than a new one. A single client at the end of the garden moves its own bar and nothing else, since that is not a network fault, while a quarter of them being badly served reaches the overall score with its own line in the breakdown. When there is no source at all, the bar says so instead of painting a green hundred over a measurement that was never taken: a WAN reporting zero milliseconds because its agent does not send latency is not a WAN with zero latency. The demo, which served fixed values for both, is what kept this out of sight.
- The reachability probe reported every live host as down, and that silenced the SNMP alert it exists to protect. It accepted an echo reply only when the echo ID matched the process id, but on the unprivileged datagram socket the kernel owns that ID and rewrites it with the socket's local port, so the pid never reaches the wire and the match never happened. The read ran out its deadline and returned the one answer reserved for a device that is genuinely down. Reproduced against a switch answering in 0.377 ms: the reply carried 42917, the local port, while the code demanded 22516, the pid. Production logged "3 consecutive failures and no ping response (device down), no SNMP alert" for a switch that was reachable throughout and was at that moment still pushing its nine ports every 12 seconds. It stayed hidden because the audited instance had no unprivileged ICMP at all, which returns "not tested" and raises the alert correctly, so the bug only appeared where ICMP works, which is the normal case. The ID now comes from the socket, the pid is still accepted because a raw socket leaves it intact, and the reply is matched by sender and payload so another probe sharing the socket cannot vouch for a host it never reached (#2442).
- The warning shown when ICMP is unavailable told the operator to run a command the kernel rejects. It recommended widening `ping_group_range` to every gid, and a container maps a bounded range of gids and refuses a range outside it, so the remedy failed with "Invalid argument" precisely where the warning tends to appear, a container being the normal deployment here. An operator who copied the line got an error and reasonably concluded it could not be enabled, which is how the audited instance spent months with no ICMP. The probe needs one thing, the group the service runs as, and that gid is by definition inside the mapping: measured, a single gid is enough to ping. The installer now grants it and uninstall removes it, so it stops being a prerequisite nothing stated, and a box that refuses the write keeps the TCP fallback. The log line derives the command from the running gid, so it prints what will actually work on that host, and it is in English now like the rest of the log, along with three other Spanish lines (#2445).
- The SNMP failure alert sent the operator to check a community string on a switch that was reporting every one of its ports. A device can fail SNMP polling while delivering its data through another route, which is what happens when its firmware carries no SNMP agent, and there is no community to fix in that situation. The alert now says the polling is redundant for that device and offers the two real options, fix SNMP on the device or turn its polling off, instead of a dead end (#2434). The rewritten sentences also had to be taught to the interface: alert text is translated by key, so wording changed only on the server never reaches the screen, which is why the previous round of fixes was invisible where it mattered (#2435).
- The same alert claimed the device answered ping on hosts where the probe had never run. It now says how liveness was proved, by ICMP or by a TCP connection, or says plainly that it could not be verified, rather than asserting a measurement that did not happen (#2430).
- Installing the server did not connect it to the collector database, a step that had to be done by hand and failed silently when it was not, leaving an installation with a collector gathering data nobody read. The installer now wires it (#2429).
- A collector running behind the server said nothing about it. The alert now names the version gap and carries the remedy, which is to re-run the installer, since it already upgrades in place, and a collector too old to report a version at all counts as behind, because not reporting one is itself the answer. The server does not update the collector: it is the only writer of its own database and that stays deliberate (#2419).
- An SNMP device that stops answering while staying perfectly alive raised no alert at all on installs where this process cannot send ICMP. The reachability probe reported "the device does not answer" and "I was not allowed to test it" as the same answer, and that answer suppresses the alert, so on such an install the SNMP failure alert was unreachable code. Measured on the audited instance: a switch seven days into a broken SNMP agent, answering ping in 0.35 ms from the very same host, with nothing raised. Not being able to test something is now its own state: the probe falls back to a TCP dial, where even a refused connection proves the host is alive, and when nothing can be concluded the alert is raised rather than dropped, since a false alert is recoverable and a withheld one is not. The reason ICMP is unavailable is now said once, with the fix, instead of repeating a false claim about the device.
- The updater could report a clean upgrade without having checked anything that mattered. Three faults, all in the window right after a build: a freshly published asset answers 403 for a few seconds and the script gave up on the first try, falling back to another commit and losing the sha256 digest with it; that fallback claimed to pick the most recent asset but took the first one listed, and the API sorts assets by name, which starts with the commit sha, so it could install an older build than the one already running; and the post-update healthcheck queried `/api/health` right after requesting a deferred restart, so the old process answered it and signed off on a binary that had not started yet. The download now retries with a growing wait, the fallback picks by publication time and says out loud when it lands on a different commit, the release metadata is re-read before giving up on the digest, and the healthcheck requires an uptime consistent with a restart, telling "it never restarted" apart from "it restarted and sees nothing". The functions are now covered by a test suite and ShellCheck in CI, which `deploy/` did not have (#2414).
- A fix in `agent/` could be released without ever reaching the units that are polled through an embedded agent, because `agent/` is also a Go module and such consumers stay on its last published version rather than following `main`. The release gate now fails when `agent/` changed and no `agent/v*` tag carries that code, and `CONTRIBUTING.md` spells out the three steps a change in `agent/` takes. While adding it, the existing gate turned out to be comparing against the wrong tag: `git describe` without `--match 'v[0-9]*'` returns the nearest tag of any kind, so once module tags existed it compared a release against an agent tag instead of the previous release, which silently disabled the check that `agent/VERSION` was bumped. v2.56.0 compared against `agent/v1.5.7` instead of `v2.55.1` (#2421).
- Renaming a router split its collector series in two: the metric key carried the visible name, so a rename started a fresh series and the previous history stayed behind under a key nobody queried. Series are now keyed by the router id, which never changes, and the history saved under the old key is reattached on startup, merging the two halves instead of leaving one orphaned. Measured on a live instance: unreachable buckets dropped from 47,929 of 397,236 (12.1%) to 4,249 (1.1%), recovering 43,680 buckets, with the merged series continuous from August to December and no duplicates (#2417).
- A router can show a comfortable RAM percentage (RSS-based) while `MemAvailable` is actually tight, because reclaimable cache and kernel buffers do not count as used processes. Health score and a dedicated alert now also watch that real headroom, and the router page shows it as a subtitle next to the RAM used figure (#2407).
- The in-app What's new page shows the cards for 2.56.0 to 2.59.0 again, with demos of the new interactions and copy in the four languages, and the release checklist requires them before tagging (#2401).
- The firmware end-of-support alert no longer fires on managed switches or external units, which do not run OpenWrt, and an existing episode is resolved on the next poll (#2403).
- Port traffic history no longer shows impossible spikes after a server restart: agent samples use the payload timestamp, and rates above the link speed are dropped on read, which also hides points already stored (#2287).
- The traffic card no longer reports a 30 day peak above the capacity of the line. A single implausible sample used to be copied into the five minute rollup, which is kept for a year, so it kept distorting the peak, the average and the total long after the raw sample behind it was purged: a measured instance showed 1310083.8 Mbps of peak and 212 TB of total on a 1 Gbps line, with an average of 428.4 Mbps where the real one was 0.1. Router rates above what the unit can move through its own ports are now dropped when polled, and already stored rows above that ceiling are excluded on read, so an instance that already holds them recovers right after upgrading (#2410). On the gateway the ceiling is the contracted line speed when it is configured, since the sum of the router ports is the bound of the equipment and not of the line: on a unit with a 2.5G port and three gigabit ones it lands near 6 Gbps and still let a 2.5 Gbps reading through on a 1 Gbps line. Download and upload are judged against their own ceiling, and the same filter now applies to the 24 hour and 7 day chart, where an impossible sample used to flatten the whole curve until the raw row behind it was purged (#2412).
- WAN download used to read as zero on a PPPoE line with hardware flow offloading, which is the OpenWrt default: once a flow is offloaded, the return path never traverses the logical device nor its VLAN, so their rx counters stop seeing it while upload, encapsulated on the way out, is still measured. A measured instance showed a full day with `rx_max = 0.0 Mbps` next to `tx_max = 318.4 Mbps`, and a forced 79.8 MB download appeared whole on the physical port and as 0.0 MB on both `wan.20` and `pppoe-wan`. The traffic published for a PPPoE WAN on a VLAN now comes from the physical port underneath, shared by the native agent and the SSH poller so both report the same figure, and the WAN panel states which interface the figures are measured on, since that port can carry more VLANs than the internet one (#2418).
- The collector used far more disk and memory than its work needs. Its nightly job ran the WAL checkpoint before the `VACUUM`, and since a `VACUUM` rewrites every page inside the WAL, the file was left at the size of the whole database until the next night: a measured instance carried a 68 MB WAL next to a 68 MB base. The checkpoint now closes the job, and a WAL size limit bounds any other spike. The `VACUUM` threshold was also an absolute page count, which one day of retention purging passes on its own, so the full rewrite was happening every night to reclaim 6 MB out of 68, which is the last thing you want on router flash; it is now a fraction of the database size. The page cache asked for 64 MB, measured at 56 MB of resident memory over an 8 MB cache for no difference in duration (#2415).

## [2.59.0] - 2026-12-16

### Added
- The connection panel and the Internet node of the topology now show the ISP name and connection type you declare in Settings (fiber, cable, DSL, cellular, satellite, fixed wireless, other), instead of the hardcoded "fiber" label. Both are manual, stored per server, and fill the `isp` field that the topology already rendered but never populated in live mode (#2371).
- New `netpulse-agent doctor` command: in one pass it reports the config seen (token never printed), optional binaries, ubus objects, a local probe summary, server health and whether the agent SSE stream opens, with `--json` and a single `--report` line for the hardware matrix (#2372).
- The agent payload wire format is pinned by golden fixtures for each pusher kind (native full push, native wireless-only event push, NetGrip embedded with MQTT, external pusher): byte-for-byte `json.Marshal` comparison plus unmarshal roundtrip, regenerable with `go test ./probe -run TestPayloadGolden -update-golden` (#2372).
- An agent self-upgrade now keeps the previous binary (`<binary>.prev`) and only counts as successful once the restarted binary confirms to the server: the ok is no longer reported before the restart. If the new binary does not confirm within the window, a detached rollback guard (or the process itself without procd) restores the previous binary, restarts the service and the failure is reported with the reason. A failed restart restores the previous binary immediately (#2372).
- A router running an OpenWrt series that no longer receives security fixes is flagged on its own, independently of the configured target: the supported series is derived from the cached releases index (highest series with a final release; rc-only series do not count), and an unknown list never claims the unit is fine. It raises its own alert and badge with the series name and links to the device support list rather than promising an upgrade (#2346).
- Enrolling a new unit starts in the Add unit form: once the router is created, the 8-character code and its curl are generated there (creating the agent token if needed), and both the form and the unit page show a live countdown to the 10 minute expiry with an explicit expired state (#2268).
- Shared links can be single use: the link is redeemed once for a read-only session (same expiry and scope as the link) via `POST /api/share/redeem`, so the dashboard polling does not consume it; the link itself stops working afterwards. The share list now shows single-use links and their last use (#2266).
- Insights in Reports: an outage timeline built from gaps between 5-minute buckets with the last data measured just before each gap (context only, never a cause, and a warning when latency was already rising), the busiest hours of the last 30 days ranked by traffic, CPU or latency from the rollup, and a typical-week presence heatmap (weekday by hour, client-hours) from the existing presence history. Backed by `GET /api/reports/outages`, `/api/reports/busiest` and `/api/reports/presence-week` (#2374).
- Shared links can now be scoped to one site or one device besides the whole fleet or one unit, with read-only views for each scope. A device link only ever returns that device's MAC and a site link filters units and devices to that site, both enforced in the API and the route allowlist (#2266).
- Privacy mode toggle in the topbar (remembered per browser, presentation only): blurs data text across the UI, covering IPs, MACs, device names, hostnames and SSIDs while interface labels stay readable, so a screenshot can be shared as is. Anything whose text is not a UI translation string is treated as data, and the blur is reapplied after React re-renders (#2372).
- The topology draws every internet connection of a multi-WAN gateway: the primary stays where the WAN sits today and each backup runs beside it, dashed while it carries no traffic and labelled with its state (active, idle or down). The links table lists one row per backup. A unit with a single uplink renders exactly as before (#2343).
- The topology has a search box over the canvas that matches a router, node or device by name, IP or MAC (MAC also without separators). Typing selects the first match, centres and frames the map on it without moving any node, Enter cycles through the matches and Escape clears the search and restores the previous view (#2344).
- The topology can be exported as a self-contained SVG or PNG for a ticket or forum post. A notice before the download states that the file drops MAC and IP addresses: only device names, links, ports and bands stay, and the export keeps the current theme and layout (#2345).

### Changed
- A name changed in the switch firmware reaches the panel on its own: the adopted hostname is remembered, and the console is read again only while the row still carries it and at most once every six hours, so a rename on the device propagates without turning into periodic logins against a console that holds a single session. A name typed in the panel is never overwritten, and from that moment the unit is out of the path (#2366).
- The dashboard now alerts when the interface carrying a unit's default route changes (the Internet exit of its site): the change must be confirmed in two consecutive probes, the first observation is silent so a server restart announces nothing, and an empty value from old agents is ignored (#2269).

### Fixed
- The managed-switch firmware panel now has the complete Chinese translation, matching every key and placeholder of the English catalogue (#2396).

## [2.58.0] - 2026-12-14

### Added

- A unit is flagged when it runs more than one tunnel stack (WireGuard, Tailscale, ZeroTier, OpenVPN, Tor), with the stack that owns the default route. The agent reads interfaces and processes from `/proc`, and `tun`/`tap` only count as OpenVPN when an `openvpn` process is running (#2271).
- Every agent has a state of its own, not just online or offline: `rejected`, `online`, `reconnecting`, `stale`, `pending` and `never_seen`, with the time it changed. `fresh` stays for old clients (#2267).
- A unit can be labelled with a site. The fleet groups by site when there is one, inter-site links are drawn apart in the topology, two units of different sites on the same LAN subnet are flagged, and the unit page says which interface carries its default route, so it is clear which unit is the Internet exit of its site (#2269, #2270).
- Read-only share links to show the fleet without an account: expiring, revocable, hashed at rest, with a closed allowlist of GET routes, a management card in Settings, and a unit scope that renders a read-only view of just that unit and its devices (#2266).
- Enrolling an agent with a short code instead of a token: 8 characters, 10 minutes, single use, redeemed atomically at `POST /api/agents/enroll`. `install-agent.sh` accepts `--code` and installs with the returned slug and token (#2268).
- The agent reports the kernel it runs (`/proc/sys/kernel/osrelease`) and the panel warns when it is below the version that fixes a known CVE. The first advisory is CVE-2026-139281, in IPv6 fragment reassembly, and it says it only applies with a global IPv6 address on the WAN. A router whose kernel is fixed shows nothing and an agent that reports no kernel is treated as unknown, never as safe (#2314).
- Managed switches running RTLPlayground firmware can be updated from the firmware page, where they were previously excluded for having no agent: the image is uploaded to the server, checked locally (size, alignment and the CRC16 `0xb001` the updater itself requires) and only then written to the switch through its web console, with confirmation by slug, one flash at a time per switch and console polling paused while it runs. The card states that this board has no A/B slot (#2354).
- WireGuard peers that are not connected are hidden on the topology map by default, like the router card already did, and a map control called Disconnected peers brings them back. The legend still counts every peer, so an outage is still reported while the icons are hidden, and the choice is remembered in the browser (#2347).

### Changed

- Updating an agent goes over SSH when the server can reach the unit and knows its base URL, using the reinstall path: one copy in the overlay (an atomic rename when there is room, removing the old binary first when there is not), the previous binary kept in `/tmp` as a fallback, a `-version` check before starting and a restore if it fails. The in-app SSE command stays for units without SSH (#2310).
- The agent reports the interface that carries its default route (`Route` in the unit), independent of tunnels, so the panel can name the Internet exit of a site (#2269 phase 2).
- The boot pass that propagates a new agent version also uses that path, remembers the last base URL an operator used when `AGENT_URL` and `PUBLIC_URL` are unset, falls back to SSE where SSH is not available, and only records the version as done when every outdated unit was actually applied (#2315, #2319, #2321).
- Settings > Device names lists only the name sources the fleet can produce, so GL.iNet no longer appears without a GL.iNet router, and the saved order is partial: a source missing from it comes back at the end instead of staying off (#2307).
- Five-minute series and the purge are unchanged, but the manual now documents what is stored and for how long (#2293).
- A managed switch takes the name its firmware reports (`hostname` in `/information.json`) as its unit name, as long as nobody renamed it in the panel: the console is read only while the row carries the automatic name (the slug or an empty one), so an operator's rename always wins, an empty hostname changes nothing, and once the name is adopted the switch is not polled again. A beacon that already carries `fw`/`up` also feeds the firmware card, without logging into the console (#2356, #2361).
- The workload chips of a facet on the topology map and the facet panel show a glyph by species: pod, container and VM each have their own, and a census guest no longer falls back to the unknown-client icon. The facet identity mark on the host tooltip and the panel is a generic ship wheel (#2265).

### Fixed

- A managed switch whose clock is not synchronised no longer loses its firmware and hostname: the console poll treated the `time` command as mandatory, and a `Time not synchronised` answer discarded the whole read. The uptime is now optional and no uptime is reported when it is unknown (#2363).
- The login page no longer offers "Enter as demo" on a live server. The button follows `mode: demo` from the public health endpoint, and a stale demo flag in `sessionStorage` is cleared on a live server (#2309).
- `luci-app-netpulse` declares `ucode` and `ucode-mod-fs`. Its rpcd plugin is a ucode script that loads `fs`, and on vendor firmware without ucode in LuCI the page installed and the plugin could not run (#2316).
- A slow link no longer turns a live server into the demo. The client read a timeout on `/api/health` or `/api/auth/me` as "there is no backend", which is the demo signal, so a 3-5 s round trip showed the simulated dataset while pages that fetch on their own showed real data. Demo now requires a response that proves there is no API (a non-JSON body or `mode: "demo"`), and a timeout, network error or 5xx is an unreachable state with a retry: the auth gate has its own screen, the data provider stays reconnecting without mock data, and the login keeps the form (#2325).
- Chained managed switches no longer leave ghost distribution nodes on the map or hang devices off the wrong switch. A switch uplink that learns the whole LAN is no longer painted as a local branch, a port that learns devices of another unit does not claim them as local clients, a hypervisor host must carry a universal MAC, and a PVE host sits where its guests are (#2348).
- The Rack page builds again after `@xyflow/react` 13 removed `forceColorMode`, which left `tsc -b` and the app build failing on main. The light and dark classes replace the prop (#2265).
- `docker build` uses the Go version `go.mod` requires by default: the Dockerfile default moves from 1.26 to 1.27 (#2265).

## [2.57.0] - 2026-12-06

### Added

- The order in which name sources win can be set once for the whole fleet, in Settings: the five sources a name can come from (DHCP reservation, DHCP, GL.iNet, mDNS and reverse DNS) are reordered with two buttons and the server resolves clients with the first one that has something to propose. A manual name and a known-MAC alias always win, a client with its own source chosen in its sheet is not affected, and the automatic default is the precedence the server already had (#2163).
- A client can use the name of a chosen source instead of the precedence the server picks, from the edit sheet: the options are only the sources that client actually has (DHCP reservation, DHCP, mDNS, reverse DNS and the rest), so picking one is always meaningful. The choice is stored per MAC next to the icon, the name and the type, `automatic` clears it, and a manually written name still wins over any source. The detail keeps showing the source in use and the full candidate list (#2163).
- Alert exceptions that expire: an exception can silence one kind of alert for one host or target until a date, with a comment. The engine checks it after the dedup window and before inserting, so a matching alert is neither added to the feed, nor stored, nor notified, and the exception counts its hits and its last hit. The alerts panel lists them with hits, expiry and an expired badge, while creating, editing and deleting is admin only (#2292).
- Baselines per hour of the week, now fed and used: the poller writes `cpu`, `ram`, `temp`, `wan_latency`, `wan_rx_bps` and `wan_tx_bps` on every live tick, missing readings are skipped instead of stored as zero, the maths runs on `ln(1 + x)` so a 10x change weighs the same at any magnitude, Welford covers the first 500 samples and EWMA takes over after that, a floor per metric drops changes that are valid but irrelevant, and a one-sided CUSUM reports the drift (#2296).
- New PWA icons and a dedicated maskable one: `icon-192.png`, `icon-512.png` and `apple-touch-icon.png` carry the new artwork, `icon-maskable-512.png` keeps the safe margin Android expects and is declared as `purpose: maskable`, and the service worker precaches it like the rest (#2290).
- The landing and the web app hero play the new 40 second promo, with a poster and a muted play fallback for the browsers that block autoplay (#2302).

### Changed

- Five-minute series are kept 40 days instead of 90: `clientbw` and `portseries` drop their retention, the 35 day window of the nightly 5m to daily rollup becomes a named constant with a test that fails if retention ever reaches it, and the purge tests now check 45 days against 35. No view read five-minute data beyond 30 days, and the two series were 74% of a 455 MB database (#2297).
- The manual has a **Datos que guarda NetPulse** / **What NetPulse stores** section: what is stored, in which table or kv key, and for how long, with every retention citing the constant that sets it, plus what is deliberately not stored and how backups and `VACUUM` work (#2293).

### Fixed

- The agent reports the WAN IPv6 on a dual-stack PPPoE gateway. The parent `wan` interface only carries a link-local address and the global one lives in the dynamic `wan_6` child on the same device, so the gate now checks for a usable global address instead of an empty list. Agent 3.0.54 (#2288).
- The nightly `VACUUM` no longer needs the database size in RAM. Every deployment opened SQLite with `temp_store=MEMORY` since #1700, and `VACUUM` builds its copy in the temp store, so a container with a memory limit was OOM-killed in the middle of the rollup. The `VACUUM` runs with `temp_store=FILE` and the configured mode is restored afterwards, also when it fails (#2285).
- Baselines survive a restart. The shutdown save registered `defer Flush()` before closing the database, so the flush ran after `Close()` and the error was ignored. The store is flushed and closed in order now, and after the deploy that exposed it the `kv.baselines.v2` key only held the first tick (#2300).
- zh is no longer 15 keys behind en: the facet badges, the singular neighbour count, the workloads panel and its topology chip are translated (#2289).

## [2.56.1] - 2026-12-02

### Fixed

- The container image is built with the Go version `server-go/go.mod` requires. The Dockerfile pinned 1.26 and the image workflow never passed a version, so after the module moved to 1.27 every tag failed at the first `go build` and 2.56.0 shipped without an image. The workflow reads the toolchain from the module now (#2282).

## [2.56.0] - 2026-12-02

### Added

- A manual topology override of kind `switch` can now say where the switch hangs: pick `switch` and either the unit and port (`routerId:port`) or the device it sits behind. Before, the switch was placed only where its MAC had been learned, so a switch with no FDB entry yet, or one behind another switch, could not be put anywhere. `routerId:port` sets its place and the managed node appears on that port with the rest of the port nested under it; a device or a unit hangs the switch without inventing a node. The parent stays optional and `attach` and `facet` still require it (#2179).
- The client detail lists every name a source proposes for that client, not only the one in use: DHCP hostname, reservation, known-MAC alias, manual override, GL.iNet, mDNS and reverse DNS, in the precedence order the server follows, without duplicate values. The name in use stays highlighted. This is the evidence a global source preference and a per-client choice will need, and it answers the request to see all candidates now; selection does not change yet (#2163).
- The client list and the device detail show the VLAN a device sits on when a source resolves it (the bridge FDB for wired and bridged clients, the `tag=` of a Proxmox guest), and the detail keeps the difference between "no VLAN known" and "not in any VLAN". The identity was already MAC-based, so a device that moves between VLANs keeps its row and the badge follows; what was missing was the number on screen. The topology already coloured chips by VLAN, this closes the same gap in the list (#2178).
- The native agent fills the WAN IPv6 it already had in hand: `ipv6-address` comes in the same ubus dump as the IPv4, and the parser now publishes the first global address (link-local and ULA skipped, a deprecated address only when nothing else is left) in `data.wan.ipv6`. A modem uplink gets it from the child netifd creates for it, and an uplink with no IPv4 still reports its v6. The SSH poller shares the parser, so both paths gain it at once, and a router without v6 keeps the field absent (#2275).
- The WAN section accepts an optional `ipv6` field, so an external pusher that reads the uplink's global IPv6 (the gfiber pusher does) can push it instead of journalling it. The server passes it through to the WAN panel and to the WAN port tile, and a unit that reports only IPv6 keeps its address instead of being treated as having no WAN data (#2226). Thanks to @brainnoms for the contract.
- The vendor catalog accepts a third mode, `node`, for pushers that must run on the monitored host itself: a Kubernetes node that reads its own kubelet and `/proc`, a Docker host, a storage box. The Integrations page registers the row, issues the token and shows the environment to set, and the server never downloads, installs, starts or stops anything there. Start and stop answer `not_managed`, update only refreshes the published version so the page can point at the download, edit keeps to the label and the interval, and the row stays `pending` until the pusher's first push makes it live (#2272).
- A host that runs other machines - an RKE2 node, a PVE box, a Docker host - can report the guests nested inside it through an optional `workloads` section in the push: stable id, name, kind and state per guest. The server keeps the census as reported and shows it on the unit's detail page, a count and a list with each workload's state. It is detail data, not graph data: a node with a hundred pods does not draw a hundred clients (#2227). Thanks to @brainnoms for the contract.
- A unit that is not the gateway can keep the neighbours of its uplink out of its client list. The agent reports its logical networks with their Linux devices, the router detail page shows a Client discovery panel with Automatic, On or Off per network, and Automatic ignores the network that carries the unit's uplink (`br-*` bridges excepted, where an AP's uplink is its own LAN). Only devices attributed from ARP alone are filtered: a wireless association or an FDB entry still wins (#2235).
- An invalid MAC that a poll, a push or a beacon drops is now logged once per value instead of silently. Each subsystem keeps its own logger, forgets after 24 hours, and caps at 64 keys before a single suppression line (#2240).
- A topology override can declare an agent row a `facet` of an existing device (target = agent slug, parent = the host's MAC): the agent stops being a second box on the map and becomes a face of the host it describes. The fold drops the row from `routers[]` and the canvas, hangs a `facet` pointer on the parent device (`{routerId, label, online}`) and renders the agent's panels - system vitals plus its workload census - inside the device's detail view. A stopped agent badges the device ("RKE2 agent down") instead of resurrecting the box, and health keeps scoring the full fleet (#2227).
- A switch fed only by the Realtek beacon can report the LLDP neighbours it receives, as an optional `lldp` section in the datagram, so the topology gets the chassis name, the local port and the management address from the unit that really sees those frames. The section is bounded (64 neighbours, 128 characters per text field), an old build keeps working unchanged, and an absent section keeps the last known neighbours (#2184).
- A rejected push says why. The server answered `unauthorized`, `invalid_signature` or `stale_payload` and kept only a timestamp, so the panel showed the same "token rejected" badge for a stale token, an agent older than the server and a unit whose clock is minutes off. The reason is stored next to the timestamp, returned by `/api/agents` as `rejectedReason`, shown in the badge tooltip with what to check, and quoted in the auto-rearm alert, which no longer says "restarted but did not come back" when the pushes never got in (#2211).

### Changed

- The "Unread only" filter of the alerts page carries the number of unread alerts it would show. When the filter is the only thing emptying the list, the empty state says so and offers one click back to the full log in all four languages (#2214).
- Marking an alert as read has a bigger target, 32 px (36 px on touch), in the feed and in the home card, so the main action of the row is no longer its smallest button (#2214).
- The unread-only view preference is one setting shared by the alerts log and the home card, and it starts on. The card kept its own key and its own default, so on a fresh install it listed read alerts. This restores the default of #1122 and reverts the off-by-default from #2215 (#2217).

### Fixed

- A port that receives LLDP announcements from more than one neighbour now lists all of them instead of naming only the first, which is what an uplink towards a switch that speaks on several of its ports looks like. The tile names the main peer and marks the extra ones with a `+N`, and the hover lists the whole set with each management address and remote port. A port with zero or one neighbour answers exactly as before (#2182).
- Neighbours that the client discovery rules leave out are no longer listed as offline devices when an older version stored them. They stay hidden while they are in the unit's ARP table and are never deleted, because an explicit Off must not erase a network's history (#2242).
- A MAC that arrives from SNMP in more than six bytes is rejected instead of truncated into a plausible but wrong MAC, and the FDB index octets are parsed strictly (#2243).
- The usteer kick and the device link and impostor routes accept any MAC form, like the rest of the API, and answer 400 with `invalid_mac` when the value is not one (#2244).
- Wi-Fi scans, presence people and DNS activity normalise MACs on read and on write, drop invalid values with one warning per value, and presence removes duplicates (#2245).
- The `workloads` census has a ceiling and an expiry. The server keeps at most 256 items and 128 runes per text field, drops the excess and logs it once per unit, and hides the cached census when the unit has not pushed for 15 minutes. A dead pusher no longer leaves yesterday's pod list on the detail page (#2236).
- Frame counters of a beacon-fed switch no longer lose the interval where the 32-bit counter wraps. The ingest unwraps it to 64 bits and uses the datagram uptime to tell a wrap from a reboot, so a reboot still contributes no rate instead of a spike of 2^32 frames (#2221).
- The supervisor no longer restarts an agent or rotates its token when the server is rejecting its pushes as `stale_payload`. That reason means the unit clock is outside the freshness window, and neither a restart nor a rotation can move a clock: the loop just restarted the panel once per cooldown and dropped its buffered pushes. It now leaves an alert naming the clock and stays hands off (#2238).
- A token rotation that succeeds but does not get the agent pushing is logged. Before it fell through both branches and the journal showed the attempt and then nothing (#2238).
- `POST /api/alerts/silence` requires `duration` or `until`. A body with neither fell through to `forever`, so a client that forgot the field silenced the alert with no expiry and no signal. `forever` still exists, but only when it is asked for by name (#2223).
- A push with a bad token for a slug that was never registered no longer leaves two rows in kv. Any host that can reach the ingest could fill the table with invented names, and nothing cleans those keys: the badge exists for agents that exist (#2219).
- The minimum signal filter of the device list applies on the click that sets it. It was read inside the memo but missing from its dependencies, so the list only changed with the next poll, and never on a static one (#2220).
- The alert card of the home summary no longer lists read alerts and drops one as soon as it is marked read. When the filter leaves it empty it says so, offers one click back to the whole list and a link to the alert log, and its badge no longer subtracts the same read alert twice (#2217).
- A WAN port that the user bridged into `br-lan` to run the unit as an access point stops being painted as the WAN port. The label already said LAN N, but the port kept the `wan` id and the panel draws every port with that id as the internet link, so a FRITZ!Box 4040 in AP mode showed its fifth bridged jack as "WAN" while the real uplink was another LAN port. The port now takes the id that matches its label, moves to the end of the chassis and keeps its traffic counters (#2181, reported by @fsolak47).
- A NetGrip panel whose embedded agent carries an old token never recovered. The rearm restarted the panel and then rotated the token in the native agent's environment file, which NetGrip does not read, so the panel kept answering 401 every cycle and the supervisor kept restarting it on each cooldown. The token now goes into `/etc/netgrip/netpulse.env`, the file the embedded agent reads, and the panel is restarted after it (#2208).

## [2.55.1] - 2026-11-28

### Fixed

- A file inside `.ssh` that the service cannot read, such as a backup left by a session running as root, no longer aborts the whole backup: the archive is written without it and the journal names what stayed out. A persistent backup failure is also logged once and then once an hour instead of every retry, so the one minute scheduler no longer fills the journal with the same line (#2205).
- IPv6 neighbours learned on the gateway's WAN port are marked WAN-side like the IPv4 ones, so an ISP CPE seen only in the NDP table no longer appears as a LAN cable client. The confirmed neighbour now carries its interface, both from the agent and from the server's own SSH poll (#2200, reported by @arypien).
- The Chinese catalogue covers the DNS panels and the SNMP hints, which stayed in English after the DNS activity work (#2204, by @Bann-DEV).
- The changelog page of the site serves the release captures from the site itself, so they load again (#2195, #2196).

## [2.55.0] - 2026-11-27

### Added

- Every alert row now has three explicit actions: mark as read, snooze and view more (#2185). Snoozing pauses notifications and escalation for 1 hour, 2 hours, 8 hours, until tomorrow at 9:00 or 7 days without hiding the alert: the row stays in the log with a "snoozed until" marker, monitoring continues and the resolution is still detected. Clearing a single alert moved into the expanded details.
- The client detail and API expose the source of the selected name: DHCP, mDNS, reverse DNS, reservation, known-MAC alias, GL.iNet or manual. The attribution persists through retention and server restarts without changing name selection (#2163).
- Remote AdGuard Home connections can use HTTPS, with an explicit opt-in for a private instance's self-signed certificate. Existing configurations keep HTTP and strict certificate verification by default, and `ADGUARD_INSECURE_SKIP_VERIFY=1` provides the same opt-in for environment-based setups (#2167, reported by @tam481).
- mDNS TXT model and manufacturer metadata can now disambiguate products that share a service. Real fixtures distinguish LG TVs from Marantz speakers over AirPlay, and old agents keep the existing generic behavior (#2158).

### Fixed

- Neighbours learned on the gateway's WAN port are no longer devices of the LAN. On a public subnet shared with the ISP the table holds dozens of foreign hosts, and only the default-route peer is a WAN-side device now: the rest stay out of the inventory, the registry and the unknown-device alerts, and rows older versions stored are purged (#2183, reported by @arypien).
- The ubus JSON-RPC transport posts to the unit's web port instead of the SSH port, and stops retrying after a transport failure. On units polled only over SSH, every `UbusCall` sent an HTTP request to dropbear first, which is the three `Exit before auth` connections per cycle in the report (#1893, diagnosed with @crowedavid and @fsolak47).
- The agent skips interfaces that are down before calling `iwinfo`, so a MediaTek `mt_wifi` unit no longer fills its log with `RT_PRIV_IOCTL interface is down` on every cycle. The classic iwinfo pass also stops running again when the combined pass already answered (#2176, reported by @danielz1z).
- The ports tile is sized by port count: a chassis of five or more jacks gets a full row instead of a horizontal scrollbar, and the radios card beside it follows (#2180, reported by @fsolak47).
- MACs are stored upper case in the remaining tables (client bandwidth, topology overrides and the device registry), so per-client traffic and overrides match again after a restart (#2170, by @mgrupenhoff).
- An agent push no longer publishes an empty uplink list that erased the uplinks the server already knew (#2171, by @mgrupenhoff).
- No goroutine writes into the agent or overview data another one is reading, which could corrupt a payload or an overview under load (#2164, by @mgrupenhoff).
- Wired clients learned through a BATMAN backhaul port are attributed to the mesh node that really owns them (#2154, by @aloneangel45).
- `owut download` keeps the HTTP response open during remote ASU builds and returns the full command output on failure, shown in the unit card (#1978).
- The early language choice now runs from the external `boot.js` instead of an inline script blocked by the production Content Security Policy (#2173).
- The update history header no longer nests its download action inside another button. Expand/collapse and download are separate keyboard-accessible controls (#2168).
- Devices named only by mDNS now use that hostname in the existing type rules, so a vacuum or console without a DHCP hostname no longer stays unknown (#2157).
- Useful mDNS names now replace generated DHCP placeholders without overriding reservations, aliases or manual choices. The improved name and inferred type stay when mDNS temporarily disappears (#2159).

## [2.54.0] - 2026-11-21

### Added

- The device detail shows how much traffic a client used over 1 hour, 24 hours, 30 days and 12 months (#2076). Down, up and total for the window, plus the series for the same period. It reads the per-client history the server has been storing since #551.
- Units that route now sweep their subnets every five minutes to find hosts that leave no neighbour entry (#2110). The agent sends a UDP datagram, which makes the kernel resolve the neighbour by ARP, so no raw sockets and nothing to install. Units polled only over SSH use `ping`. It runs only when IPv4 forwarding is on and the unit has more than one subnet of its own. `NETPULSE_PRESENCE_SCAN=on|off` forces it or turns it off. One /24 per subnet at most, 32 addresses at a time.
- A host that only has IPv6 and has gone quiet is confirmed through the NDP table, the same way the ARP recheck works (#2109). The unit sends an echo, with `-I` when the address is link-local, and re-reads `ip -6 neigh` to confirm the address and the MAC together.
- A Wi-Fi client with no IP is marked as such in the list (#2111). After two minutes associated without an address it also leaves one info entry in the activity log, one per MAC, never urgent, and the unknown-device counter is untouched. The association already proves the device is there. What was missing was saying so.
- The app has a What's new page (#2116): one section per release and one card per change, each with an animation of the real interaction, in all four languages. The version stamp in the sidebar shows a dot until you open it, and a banner under the header says which version is running and links to the page, so a dot is not the only clue that something changed. How to add a release: `docs/whatsnew.md`.
- The device icon picker is searchable and grouped in ten categories, with 60 smart-home icons and their name translated (#2107, by @Bann-DEV).
- Optional Docker image of the server, with the UI and the agents inside, published to GHCR on every tag for amd64 and arm64 (#2101, #2105, by @sers88).
- Per-device DNS activity from the AdGuard query log: the domains a client resolves, how often, and what was blocked, in 1 hour and 24 hour windows (#2081).
- Chinese and Russian in the interface, with dates and numbers following each language and not only the labels (#2070 by @Bann-DEV, #2083 by @sers88).

### Changed

- Journal lines carry one timestamp, the one from systemd, and every prefix follows `[netpulse:<subsystem>]`, including `mqtt`, `firmware`, `speedtest`, `rack`, `pve` and `agent` (#2058, reported by @crowedavid).
- The client table rebalances its column widths, contains overflow and uses a single line in the 2xl tier (#2106).
- The agent is built without `encoding/json/v2`: 7,848,096 to 7,393,440 bytes on amd64, 5.8% smaller, with no trace of the package in the binary (#2096).
- The SNMP community field says it is read-only and the poll hint explains the real interval (#2080).
- The unit column is translated and the Russian catalog has it (#2098, #2100).
- The splash background follows the theme instead of staying dark (#2099).
- The landing page counts demo clicks as a GoatCounter event (#2093).
- Ten hand-written MAC helpers now build on `agent/macaddr`, with one parser and three new primitives, so the boundaries cannot drift apart again (#2135).

### Fixed

- Responses from handlers that wait on a unit no longer die at the 15 second write timeout (#2112). Reinstall, uninstall, rearm, reemit, integration installers, config backup and UCI actions each get their own ceiling.
- The per-device DNS panel shows queries again. Ingest stores the MAC in upper case and the query went out in lower case, so nothing with a hex letter matched (#2119).
- The rack offers cables between fleet units again, from the FDB of the designated unit. The provider interface and the implementation had drifted apart silently (#2120).
- MACs are normalised with one parser at the boundaries: GL clients with hyphens, `?mac=` filters on events, known MACs and beacons (#2121).
- Discovery no longer marks an authorised host as "Key missing" when its board has no `model` field (#2122).
- A chain of nested device hubs draws every level, each device once (#2123), and its cable is emitted once instead of twice (#2124).
- A bridge unit only names the peer on a port when its FDB makes it unambiguous. Otherwise the port stays empty instead of picking the first MAC in alphabetical order (#1976).
- owut stops aborting because `-r` is repeated when the exclusion list is already in UCI (#2102).
- A polled switch is no longer drawn twice in the topology and distribution ids are unique (#2104).
- Data tables hidden for screen readers no longer stretch the page scroll area (#2103).
- BATMAN-adv LOOP DETECT frames (source MAC `BA:BE:xx:xx:xx:xx`) stop showing up as clients and stop holding topology nodes. They are mesh probes, not hosts, and every unit's FDB learns them (#1818, reported by @tam481 and @crowedavid).
- External pushers that send MACs in lower case or with hyphens no longer lose their clients and fleet links: the payload is normalised once on ingest, in every section, without emptying anything or turning a missing section into an empty one (#2134).
- Log messages that were still in Spanish are in English, including the agent reinstall script, the one-liner installer and the agent init (#1955).

## [2.53.0] - 2026-11-16

### Added

- Soporte SNMPv3 (USM) para dispositivos sondeados por SNMP (#2042).
- Los contadores por peer de WireGuard se persisten, así que el tráfico de 30 d es medido y no estimado (#2019).
- La gráfica de tráfico de 24 h pinta 96 puntos en lugar de 24, y la de 7 d pinta 28 en lugar de 7 (#2046, reportado por @fsolak47).
- La tarjeta de información de la unidad muestra la versión del agente y si va por detrás de la embebida (#2007, @crowedavid).
- Guía para quien quiera traducir NetPulse a su idioma (#2031).

### Changed

- El resumen de tráfico bajo las gráficas sigue el rango seleccionado en la gráfica y no una ventana fija (#2047, @fsolak47).
- El tráfico WAN se lee de las interfaces WAN y no de todas las físicas, así que los totales dejan de contar dos veces bridges y VLANs (#2048, @fsolak47).
- La página de integraciones y la tabla de plataformas del README listan OPNsense, que la app ya ofrecía (#2025, #2028).
- La pista de integración caída ya no nombra RouterOS para cualquier fabricante y muestra el error crudo del sondeo (#2039).

### Fixed

- Una actualización de agente fallida borra el binario descargado y su fichero de staging en todas las salidas (#2037).
- El widget "Transfer 30 d" de WireGuard muestra el tráfico real del peer en lugar de un valor fijo, y solo cae a `wg0` cuando el listado se ejecutó en el propio router (#2017, #2041).
- Un AP de un solo puerto ya no etiqueta un puerto como WAN cuando la placa no declara ninguna, y la WAN declarada sobrevive cuando el uplink es miembro de un bridge (#2033, #2034).
- Una MAC sin datos de lease deja de figurar como reserva estática mientras está online y como expirada al desaparecer (#2029).
- Un host con interfaces virtuales ya no lleva la insignia de switch (#2032).
- El mapa de topología solo ofrece el enlace de detalle en los nodos que navegan de verdad (#2049, @fsolak47).
- Los perfiles de rack creados antes de 2.51.0 muestran puertos vivos y ofrecen limpiar los puertos LAG y virtuales que quedaron atrás (#2010, @Bann-DEV).
- Una copia de configuración programada servida por un agente se registra como programada, igual que las que lanza el servidor (#2011, @crowedavid).
- La interfaz de CPU del switch ya no se cuenta como puerto físico del panel frontal (#2009, @Bann-DEV).

## [2.52.0] - 2026-11-11

### Added

- The WAN traffic chart alternates Curve and Bars, with Curve as the default (#1975). Curve is the smooth monotone line the chart had before #1790; the stepped variant is gone and the choice is remembered per browser.
- The fleet traffic sparkline is a smooth curve too, matching the WAN chart (#1975). The stepped shape made every hourly bucket look like a stair without adding information.
- A Send test button next to the push switch (#1973). Turning notifications on could not be checked: a push only leaves when a real urgent alert fires, so a broken setup stayed silent until an alert was missed. The button sends one notification to this device through the same path as real alerts and reports what the push service answered, including the reason on a rejection. An expired subscription is removed and the switch turns off. One test per user every ten seconds.
- The WAN traffic chart can draw bars instead of the line (#1975). A switch next to the range selector picks Linear or Bars and remembers the choice in the browser. Nothing changes on the server.

### Changed

- The UI uses unit for an enrolled box and client for a network client (#1980). The Fleet summary, the comparison caption, the fleet filter, the Reports labels and the manual tagging panel said router or device depending on the screen. Both locales follow the Fleet/Unit convention from #1896 now.
- Speakers count as entertainment and servers as computers in the client type filter (#1981). The entertainment group also replaced the TV label, and the Infra row left the filter because no live path assigns that group.

### Fixed

- Web Push works on iPhones again (#1974). The VAPID subject was `mailto:netpulse@localhost` and Apple rejected every push with `403 BadJwtToken`. The subject now comes from `NETPULSE_VAPID_SUBJECT` or an https `NETPULSE_PUBLIC_URL`, with the project page as fallback, and the push service reason is logged on 4xx.
- Removing an agent no longer leaves the unit alerting that the agent is down (#1979). Uninstall and token delete forgot the in-memory registry but left the persisted state, so the next server start restored it and the unit emitted "Agent down - falling back to SSH" with no agent installed.
- `owut check` evaluates the target picked in the UI (#1978). Without `-V` it compared against the installed release and answered that no upgrade was needed. Each check also writes a journal line with the target, the duration and the result, and a run without output says so in the card instead of showing nothing (#1977).
- A unit without a temperature sensor no longer draws a flat 0 C (#1947). The SSH poll never marked which readings it really got, so a zero was persisted as a measurement. An unconfirmed zero is now dropped from the fleet card and from the metrics series.
- The manual tagging form has a Save and a Cancel button (#1982). It showed an Add toggle and an Add submit at the same time, and closing the panel silently discarded the draft.
- The agent card refreshes after an install finishes (#1894). It kept the state from before the operation, so a finished install looked stuck until the page was reloaded.
- A deleted client comes back when it returns with an IP (#1984). The tombstone also blocked a client that reattached and got a DHCP lease or an ARP entry. A cached station without an IP stays buried.
- Access points and NAS units stop wearing the switch badge (#1892, partial). The badge read the same flag that lets a unit claim clients with its forwarding table, so every external pusher with no routing duty looked like a switch. It now follows the payload: wireless clients and no WAN is an access point, a managed switch or SNMP is a switch, a pusher with several ports and no radios is a switch, and the rest stays external. The claim pass keeps its own rule.
- A node drag in the topology no longer turns into a pan or opens the tagging panel on touch screens (#1983). A second pointer could arm a pan or a pinch during a drag, and the click that ends a chip drag opened the tagging sheet.
- SSH to the whole fleet survives a corrupt known_hosts entry (#2014). Three writers touched the file without a shared lock, and the re-onboard path rewrote it in place after truncating, so an append landing inside that window left a half-written line. One malformed line makes the host key parser reject the entire file, which took out install, rearm, config backup and polling for every unit while agent pushes kept working. Writes are now serialized and the file is replaced with an atomic rename, so a reader never sees a partial file, and unreadable lines are dropped before loading with a log entry instead of being fatal. A test reproduces the corrupt file and checks that the connection path recovers.

## [2.51.5] - 2026-11-07

### Added

- The networks panel shows who is on each network (#1942). The clients column only filled when the client carried a VLAN tag, so a plain `br-lan` with no VLAN filtering, which is the normal home setup, showed an empty column even though the panel is the natural place to see who sits where. The server now attributes each client to exactly one network: by the wireless network its AP interface declares in UCI, by the switch port its MAC was learned on, or by the observed VLAN tag, which also disambiguates a trunk port present in several networks. A client whose network cannot be determined shows under none instead of being guessed. The count expands into a list with each client's name, IP and MAC.
- Tagging a client now tells you who the MAC belongs to (#1945). The tag list and the MAC field worked with bare addresses, so tagging a handful of clients meant keeping a second window open to look each one up. The list shows the known device name next to the MAC, and the MAC field offers the inventoried clients as suggestions, so an existing client can be picked instead of typed.

### Changed

- The server and agent journal is now written in English (#1955). Log entries mixed both languages, which made the journal harder to read next to the English UI and to search when reporting a problem. 148 log calls were translated across the server and the agent, keeping every format verb, structured key and prefix untouched. Nothing else changes: API error bodies, UI strings and the results an agent reports back keep their previous wording, and no i18n layer was added to the journal.

### Fixed

- The first automatic topology layout no longer overlaps inferred switches with other nodes (#1957). The collision resolver treats routers and distribution nodes as fixed and only pushes chips, so an inferred switch whose fan landed on a neighbour stayed overlapped until it was dragged by hand, and a chain fan could even place a node outside the canvas. A relaxation pass now moves only the distribution nodes before the chips are derived: away from routers, the Internet node, hypervisor hosts and each other, with a soft pull towards the position the fan chose and a clamp that keeps every node inside the viewport. It runs before the pinned positions are applied, so a manually placed node still wins.
- A Proxmox guest without a VLAN tag no longer inherits one from the switch (#1757). The device builder fills an empty VLAN from what the router's forwarding table learned for that MAC, which is fine for a plain client but wrong on a trunk port: the hypervisor's own MAC and every untagged guest were filed under whatever VLAN the switch happened to see, and the Proxmox pass only corrected guests that carried an explicit tag. The guest's configured tag is now applied even when it is empty, and the host itself is left without a VLAN, because neither of them lives behind a single tag.
- The only ethernet port of an access point is no longer presented as a WAN link (#1949). Units like the WAX220 still declare a WAN device in board.json even though that port is a member of the LAN bridge and the box has no WAN interface. The port builder relabelled it as LAN but kept the internal id `wan`, which is what the UI uses to paint the Internet link, and a unit that also listed the port as LAN emitted the same jack twice. A layout WAN port that sits in the bridge now keeps its own device name as the id, and the duplicate is skipped. A router whose WAN is a real, separate port is untouched.
- A config backup made by an agent now leaves a line in the server journal (#1899). The SSH path already logged the archive name and size, but agent backups arrive through their own upload endpoint and were stored silently, so a scheduled run only showed the SSH-only units. The upload handler logs the unit, the archive name and its size, which covers both the manual button and the weekly schedule.
- The roam event collector no longer dials units that cannot run `logread` (#1944). It received every unit with a host, SNMP-only switches included, so each pass opened an SSH session that was reset before authenticating and the pool kept redialling with its backoff, which is what the "handshake failed" bursts in the journal were. The callback now carries the unit type and its disabled flag, and only units that can actually answer over SSH are polled.
- A temperature of zero is no longer shown as a reading (#1947). The probe parsed whatever the unit printed and a `0` came back as a valid value, so a unit without a readable sensor displayed a flat 0 C next to real CPU and memory figures. Zero now means "no sensor" and the field is left empty, while negative readings, which do exist, are kept.
- The iOS home-screen app keeps its header and tab bar inside the safe areas (#1943). Both bars had a fixed height with the safe-area inset padded inside it, so the standalone mode pushed the header under the status bar and the tab labels under the home indicator. Their heights now include the inset, the page padding accounts for the taller tab bar, and in standalone mode the header drops its backdrop blur for an opaque background, which is what makes the top strip readable again.
- The agent install script defines its output helpers before it uses them (#1894). `say()` and `warn()` were declared in the environment block near the end of the script but called from the architecture detection near the top, so with `set -e` a reinstall died with `sh: say: not found` before doing anything, and the operator only saw the failure the previous fix had just made visible. Both helpers now live in the script preamble and a test checks that no call appears before its definition.
- An external unit created by an integration keeps a bare host instead of the URL (#1968). The integration form asks for `https://host` because the pusher needs it, and that value went straight into the router record. The unit form only accepts an IP or a hostname, so the unit could not be edited and could not be set as the gateway until the host was retyped by hand. `AddRouter` now takes the scheme, userinfo, port and path out of whatever it receives, and the units already stored with a URL are normalized on startup. The integration row keeps the URL.
- A Proxmox host and its untagged guests no longer show another client's VLAN (#1757). The server already left their VLAN empty, but the topology chip could not tell "no VLAN" from "no data" and fell back to the PVID of the port, which on a trunk is whichever VLAN the switch lists first. The server now marks when a source resolved the VLAN, including the answer "none", and the chip only falls back to the port when no source spoke. A tagged guest keeps its own VLAN.
- One unit is one SSH connection again (#1893). The pool used the host string as its key, and the same unit arrives both as the configured host and as `host:22` from `SSHAddr`, so it held two entries, two connections and two handshakes. The default port no longer takes part in the key, and a dropbear on another port still gets its own entry. Fewer handshakes per unit, and one line per unit in the journal.
- An unknown uptime is no longer shown as "0d 0h" (#55). A payload without `system.sysinfo`, which is the case of a pusher that does not collect it yet, left the counter at zero and the card rendered a real-looking zero. The server now tracks whether a source declared the uptime and shows "—" when none did, while a genuine zero still reads "0d 0h".

### Thanks

- **@crowedavid** for #1893, #1894, #1899, #1944, #1945, #1947 and #1949.
- **@MassiPi** for #1757.
- **@mgrupenhoff** for #1943.
- **@harpyeagle** for #55 and the OPNsense reports in #1056.

## [2.51.4] - 2026-11-06

### Added

Each unit now reports where its inventory came from and how old it is (#1917). The server already knew the difference internally: a unit without an agent is inventoried over SSH on every tick, and an SNMP switch comes from its own collector, but that detail never left the process, so a client list pushed by an agent a minute ago looked exactly like one read over SSH four hours ago. The router page now shows the source (agent, SSH, SNMP or an integration) next to the age of the last poll. It also matters for units that will never run an agent: a readable inventory is still useful, as long as the operator can see it is not live.

An inventory mode per unit decides what NetPulse expects from it (#1917). `auto` behaves as before: the agent when it pushes, SSH when it does not. `agent` is the old "agent only, no SSH" flag. `ssh` is new: the unit is inventoried over SSH and a missing agent is not treated as an outage, which is what a unit that cannot run the agent needs. The setting replaces the boolean in the router form, and the server keeps the old column in sync so every existing check keeps working untouched.

### Fixed

- The networks view reads the unit configuration again (#1936). The UCI probe filtered out the section type lines (`network.lan=interface`) and the parser only accepts sections that declare one, so every named interface was skipped and the card added in #1889 stayed empty on every unit, agent or SSH. The filter keeps them now, and a new test takes the pattern from the command itself and applies it to a capture of a real unit, so editing it breaks the suite instead of passing against a fixture that hand-writes the line the command could never produce.
- The SSH config backup works on stock images (#1935). The archive was piped through `base64`, an applet the factory OpenWrt image does not ship, so the feature answered `ash: base64: not found` and stored nothing on units that never install extra packages. The tarball now travels raw behind a marker line, which is safe because the pool reads stdout as bytes, and the server checks the gzip header before storing it. Verified on an OpenWrt 25.12.6 unit with no agent: manual backup of 2.9 MB and the weekly pass copying the same unit over SSH.
- A partial router update keeps what it was not sent (#1937). `gateway` and `agent_only` were plain booleans while every other field was a pointer, so a request that changed one setting read the missing flags as `false` and cleared them, quietly demoting the gateway or dropping the agent-only mode. Both are optional now, which is what the store already expected.
- The scheduled config backup now covers units that only answer over SSH (#1924). The weekly tick walked the connected agents and sent them the command, so a unit that cannot run the agent could be backed up by hand but never on schedule, which is the case the schedule exists for. The same pass runs the SSH path afterwards for every OpenWrt unit that is not agent-only and that its own agent did not already serve, and the archive lands where the firmware page already lists it. One unreachable unit logs a line and the pass continues with the rest, the week is only marked as done when at least one unit was copied, and the SSH pass is spaced ten minutes apart so a unit that is down is not dialled twice a minute.
- An agent install keeps its output even when the script fails (#1894). The install script narrates everything it does on stderr, error messages included, and the SSH pool returned stdout only and an empty string whenever the command exited non-zero, so a successful install left no line in the journal and a failed one still arrived as "exit status 1" with the reason thrown away one layer below the handler that had just been fixed to keep it. Script runs now merge both streams and return what was captured whether they succeed or fail, uninstall writes to the journal as well, and the script says what it is doing on stdout, so a normal install leaves a trace in the journal and in the box on the page.
- A slow install is no longer reported as a network failure (#1894). The browser gave the reinstall request ninety seconds while the handler waits for the script, which can take five minutes when the router has to download the binary, and then forty seconds more for the first push, so the page gave up on an operation that was still running and painted the bare word "network" in red, keeping it until a manual reload even after the agent was up and reporting. The limit now sits above the server's worst case, a timeout is told apart from an unreachable server, and both are translated instead of shown as a code.
- A release reuses the agent binaries again when the agent did not change (#1916). The step that downloads the previous release runs inside a temporary directory, and `gh` resolves the repository through git, so every attempt died with "not a git repository", printed a warning and fell back to compiling five architectures that were already built. The download now names the repository explicitly, so the previous assets are really reused and the embedded agent stays bit for bit the published one. Reusing also writes the version stamp of #1914, which the compile path produces but this one did not, otherwise the guard that reads the stamp would disable agent self-upgrade on every release that reused the binaries.
- The networks card added in #1889 never rendered on a live server (#1918). The API was sending the field all along, but `getRouterDetail` rebuilt the response from an inline type that had no `networks` member and dropped the key, so the guard in the router page never saw any data. TypeScript does not flag a field that is simply never copied, and this repo has no frontend test runner, so nothing caught it.
- The OpenWrt package now ships a compressed agent as well (#1891). #1902 packed the binaries published in a release, but the ipk built from `deploy/openwrt/netpulse-agent/Makefile` still compiled a plain binary, and that is the path that matters on a router with little flash. The build removes any previous output first, packs the result with `upx --best --lzma` and runs `upx -t` to prove it still decompresses. Building the package now needs UPX on the build host, which the comment states.
- The configuration backup is offered in the fleet agent list too, not only on the firmware page and the router header (#1899). Both of those have passed the SSH permission since #1911, but the agent table rendered the button without it and keyed it on the agent's own router id, so a unit managed over plain SSH, which has no agent row to hang the action on, never showed it. The row now falls back to the router id and applies the same OpenWrt-only rule as the header.
- Every SSH probe that does not go through the connection pool now leaves a line in the server log (#1893). A unit reported dropbear pairs of "Child connection" and "Exit before auth: Exited normally" every half minute and there was nothing on the server side to match them against, because the pool is the only path that logged. Host key pinning with `ssh-keyscan` opens one connection per algorithm, the LAN scan opens a bare TCP connection to port 22 per host and the gateway probe opens another, and all three close before authenticating, which is exactly what dropbear reports. Each one logs now, and the LAN sweep writes a single summary line so a /24 port scan cannot be mistaken for a unit being polled.

## [2.51.3] - 2026-11-06

### Fixed
- Agent self-upgrade works again on servers built after the binaries were packed with UPX (#1914). The #1246 guard scanned the embedded bytes for the version string, and compression hides it, so every release since the packing change started with self-upgrade disabled and logged a mismatch that did not exist. The build now writes the agent version in a stamp file next to the binaries and the server reads that stamp first, keeping the byte scan for hand-copied or unpacked sets.

## [2.51.2] - 2026-11-06

### Added
- The router page can now be read as the networks the unit declares, not only as a chassis with jacks (#1889). A networks card lists each OpenWrt network with its device, its subnet, its VLAN, its member ports, how many clients sit on it and the traffic of its device. Both ways of segmenting a box go through the same code: a bridge with VLAN filtering, where the network device is br_switch.999 and the members come from its bridge-vlan section, and one bridge per network fed by a tagged subinterface, where br-iot learns its VLAN from eth0.999. Traffic is the counter of the network device rather than a sum of its ports, a unit without per-interface counters shows no figure instead of an invented one, and clients are counted only when their VLAN is known. Reading the configuration also fixed a quiet parsing bug: a UCI list written as 'eth1 lan1 lan2' was being treated as one single port name.
- A configuration backup no longer needs an agent on the unit (#1899). The button only rendered for a unit with an agent, so a router managed over plain SSH had no way to keep a copy of its config even though the server can already reach it. The server now builds the archive itself with `sysupgrade --create-backup`, brings it back base64 encoded over the SSH channel, always removes the temporary file on the unit, whose /tmp is RAM, and stores it where the agent backups already live, so one list and one download serve both kinds. A unit that does have an agent still prefers the event stream and only falls back to SSH when the agent is not connected.


- Reinstalling an agent now shows what the install script actually said (#1894). The handler discarded the script output with `_`, so the operator got a red "exit status 1" that vanished after eight seconds and the server journal had nothing at all. The output is captured and returned with the response, on failure and on success, it is written to the server journal either way, and the UI shows it in a collapsible frame under the message. A failed reinstall no longer hides itself: the error stays until the next attempt, so it can be read, copied and attached to a report.
- The SSH pool writes what it does to the system log (#1893). A unit showed bursts of "Exit before auth" in dropbear and there was nothing on the server side to correlate them with: no host, no reason, no rhythm. Every new connection is now logged with its host and user, every discarded connection is logged before the redial that follows, and every dial failure is logged with the real cause, whether that is a host key problem, an authentication rejection, a timeout or a network error, together with the consecutive failure count and the backoff. Failures are rate limited to the first and every tenth so a dead unit cannot fill the journal, and a recovery line closes the episode.

### Fixed

- An unmanaged switch behind a managed one is inferred again (#1791). The inference required a managed distribution node whose MAC matched the bridge address of the switch exactly, and it only accepted units of type managed-switch. An SNMP switch usually announces an LLDP chassis MAC that is not its bridge address, and a unit declared as external with SNMP did not pass the type check at all, so the leaf switch never appeared and its clients stayed in the fan-out of the managed switch. Every managed unit with a forwarding table is walked now, and when no node matches its MAC the leaf hangs from the fleet unit itself, keeping the physical port on each client. Access points with an agent are still excluded, because their multi-MAC port is their uplink.
- Wired clients fan away from their unit instead of always to the west (#1791). The fixed arc sent every chip towards the gateway when the unit sat on the right edge, on top of the links between units. The arc is now centred on the direction from the gateway to the unit, so a unit on the right fans its clients to the right and a unit on the left keeps the layout it had.
- Traffic charts no longer invent a ramp between two buckets (#1901). A point in these series means "the highest rate seen inside this bucket", so a straight segment to the next point claims the link spent the whole gap climbing, and a one minute burst inside an hour renders as a triangle that spans the neighbouring hours. The WAN chart, the fleet sparkline and the aggregated port ranges now draw steps, which say exactly what was measured and no more. The 24h port chart keeps its straight segments because it reads raw instantaneous samples, and the latency chart is untouched since it is not a max-per-bucket series. One detail differs from the report: every WAN range is bucketed, including 1h, whose points are three minute maxima, so the step applies there too instead of only to the hourly view.
- Discovery no longer offers a unit that is already in the fleet (#1895). A candidate was marked as already added only when its IP was byte-identical to the host string in the configuration, so a unit added by DNS name, by a name with different case or a trailing dot, or by an IP with a port showed up with an Add button while the gateway, added by plain IP, was the only one recognised. The comparison now normalises case, port and the trailing dot, resolves configured names to their addresses, and also matches the reverse DNS name of the candidate, with name resolution bounded so a stale name cannot slow the scan down.
- A config backup no longer stays on the unit after it is uploaded (#1897). Every manual or scheduled backup wrote its tarball under `/tmp` and left it there, and on a router `/tmp` is RAM, so each snapshot took memory away until the next reboot. The agent now deletes the local file once the operation ends, whether the upload succeeded or not, since the copy that matters is the one the server keeps with retention. The firmware flow keeps its local backup on purpose: that one is reported in the result so it can be recovered by hand when sysupgrade fails.
- The target version chosen on a firmware card stays where it was left (#1898). The selection lived only in the local state of the page, so a refresh, leaving and coming back, or the ten second auto-refresh that runs while an upgrade is in flight put the dropdown back to whatever the server had stored, and nothing was saved unless the separate Save button was pressed. Choosing a version now saves it, a reload no longer overwrites an edit that is still local, and scheduling a recurrence saves the target shown in the dialog before saving the schedule. That last case mattered beyond the dropdown: a scheduled run flashes the target stored on the server, and a unit with none had its recurrence disabled when it fired, with "no firmware target saved" as the only explanation.
- A client is tagged with the VLAN its bridge actually sees (#1757). The forwarding table was read from one bridge only and every port carrying a dot was thrown away, so a router that segments with 802.1Q subinterfaces, where the real ports are `eth0.777` and `eth0.999`, lost its wired clients altogether: no port, no VLAN and no line in the topology. Every bridge the unit has is read now, a subinterface counts as a port, and each MAC carries the VLAN the bridge learned it on, which is the only evidence of where a client lives. A forwarding table without that field leaves the client without a VLAN instead of guessing one from the default of the port.
- A wireless client keeps the interface and the SSID that served it (#1757). The hostapd path built each station without either, so on any OpenWrt that answers over ubus every WiFi client arrived with an empty interface, and the topology, which resolves the VLAN of a station through its AP interface, had nothing to colour. The interface is taken from the object that was queried and the SSID from `iw dev`, and the VLAN of an AP interface now carries the name and the subnet of the network it serves.
- An upgrade that swaps the binary but cannot restart says so instead of leaving the unit lying (#1900). On a host without a procd script there is nothing to ask for a restart, so the new binary stayed on disk, the old one kept running from memory, and the UI reported the unit as up to date until the next reboot. That covers the Merlin-style installs under `/jffs`, Synology and any manual or Entware deployment, which are exactly the units that ended up as external in 2.49.x. The agent now replaces its own process with the binary it just installed, keeping the PID, the arguments and the environment, which starts the new build in place and leaves the OpenWrt path untouched. If even that fails, it reports the failure with the reason while it is still alive. The availability flag now uses the same criterion as upgrade all, a live agent stream rather than the row type, so the badge and the command stop disagreeing. And a restart that never completes stops sitting at restarting: after ninety seconds the row shows a terminal failure that names the cause and lives longer than the ordinary progress state, so an operator sees it instead of an empty slot.
- A guest without a tag is no longer painted with a VLAN it does not have (#1757). When Proxmox declares no `tag=`, the guest sits in the native VLAN of the bridge of the host, not in the VLAN of the port where the host is plugged. Inheriting the VLAN of the host chip marked those guests with an unrelated network, so a container on an untagged bridge showed up in the VLAN of a segmented one.

### Changed

- The link out of an alert reads View unit instead of View router (#1896), which is the wording the rest of the interface already settled on. The device list link was renamed with it, and the Spanish strings say Ver unidad.
- An agent ships compressed, so a router with little room can install it (#1890). The update downloads the new build to `/tmp` and moves it over the installed one, which means a unit needs twice the size of the agent free before it even starts: 15 MB for a 7.5 MB agent, on a flash of 16 MB. The report came from a unit with 10 MB where the upgrade could not begin. Every architecture is now packed with UPX in `--best --lzma`, which takes the five binaries from 6.9-8.3 MB down to 2.0-2.4 MB, and the cost is about 170 ms at start-up on x86. The build refuses to produce agents without UPX instead of skipping the step in silence, a test fails when an embedded agent is not packed, and the release checks the mark and the size before publishing. The embedded sha256 is computed over the packed bytes, so integrity checks are unchanged.

## [2.51.1] - 2026-11-05

### Fixed

- A guest of a Proxmox host shows the VLAN its own configuration declares (#1757). A container or a virtual machine hangs from the bridge of the host, never from a port of the router, so the forwarding table and the bridge VLAN table of the router cannot say which VLAN it is on, and every guest painted as unlabelled no matter how it was segmented. The inventory already read the configuration of each guest to get its MAC, so it now takes `tag=<vid>` from the same line and seals it on the device, and a guest without a tag inherits the VLAN of the host chip: that is the port the host is plugged into, which is where its guests actually live.
- The router card lists WiFi interfaces with their traffic and VLAN (#1757). The AP interfaces an agent reports (`phy0-ap0`, `wlan0`) were grouped as plain virtual interfaces, mixed with bridges and tunnels, so the WiFi of an access point could only be read by guessing which row was which. They have a WiFi group of their own now, each row carries its rate and the VLAN the interface serves, and that VLAN comes from the same table the topology uses, so the SSID that feeds a segmented network can be matched to it without leaving the card.
- The VLAN panel reads the configuration even when the kernel answers (#1757). A router that segments with 802.1Q subinterfaces reports every bridge and every subinterface on VLAN 1, an answer valid enough that the configuration was never consulted, so the panel showed a flat list of ports with no name and no subnet, and the topology had nothing to colour. Both views are merged on every poll now: the kernel keeps the flags, the configuration adds the network name, its subnet and the VLANs that only exist as a subinterface, and a default answer no longer shadows them.
- Reinstalling an agent no longer fails on a dropbear router (#1737). The script now carries the pinned CA and reaches about 14.7 KB, and dropbear rejects any command line longer than 9000 bytes, so it closed the connection before exec and the server saw an EOF with no exit status. The script is sent over stdin now, measured on an OpenWrt 25.12.6 unit where 15108 bytes as an argument broke and the same bytes through `sh -s` worked. The one-liner also gained a `wget` branch, since BusyBox images ship `wget` and not `curl`.
- Upgrade all counts a unit whose agent holds a live stream (#1883). The command asked the router row whether the unit could upgrade, and that row says external for anything that is not OpenWrt or GL.iNet, so a native agent moved to external in 2.49.x was reported as not upgradeable and had to be handled by hand. What the command needs is an SSE stream, which is what the hub holds, so a live stream now counts and the row type stays as the fallback.
- A unit that only pushes wireless data keeps its router association (#1875). An event-driven push carries no system section, so resolving the association with the payload left the router without an id and the agent list showed the agent as not installed while it was alive. The hostname and the bridge MAC the registry already retains are used now, and a push that does carry them still wins.
- A manual update no longer installs a release that is already superseded (#1882). The target was the last check, which can be a day old, so the update landed on an older build and cost a second restart. A target older than ten minutes is refreshed before choosing what to install, and a failed check keeps the previous one, so applying never depends on GitHub answering.
- Editing the TLS settings of a Proxmox instance takes effect without a restart (#1880). The cache key that decides when to rebuild the clients held the URL and the token only, so changing the CA, the fingerprint or the insecure flag kept the old client until the service was restarted.
- A unit that reports through a pusher gets its 24 hour line on its own page too (#1876). The fallback that fills it from the port series was only reachable from the overview, so the same unit showed a line on the fleet card and an empty one on its detail page.

### Added

- The WireGuard card can hide the peers that are not connected (#1886). A gateway with a dozen tunnels listed them all, so the ones actually in use sat under the ones that had not handshaken in weeks. A settings chip in the card header holds a switch, off by default, that drops them from the list, and the connected counter keeps reporting the real total so hiding a row does not change the reading. When rows are hidden a muted line says how many and brings them back, and the choice lives in the browser like the refresh interval, since it is a view preference and not a server setting.
- A MAC that only a forwarding table sees leaves a note after ten minutes (#1877). The alert side now ignores it, which is what the report asked for, but a device could then sit on the network for hours with nobody noticing. One info event per MAC is recorded in the activity log, category clients, not urgent, so the urgent counter and the push path stay out of it. The clock is real time rather than poll ticks, and the note survives a restart.
- The channel lens draws from the scans when a unit has no survey (#1878). The survey supplies noise and occupancy, not neighbours, yet the lens treated it as its only source, so a unit without one got an empty panel even with scan data available. The own network now comes from the channel plan and a line says why the unit has no survey. With survey the view is unchanged.

### Changed

- An unknown device alerts only when something proves a host is there (#1818). The unnamed MAC that appears in a bridge or switch forwarding table for a few seconds is now ignored, which is what a Netgear unit does while it reboots to flash firmware: NMRP announces an address that never asks for a lease and never answers ARP, and every firmware update used to leave a stranger in the client list. The alert now needs an address resolved by DHCP, ARP, ND or mDNS, a wireless association or an LLDP neighbour, so a laptop that really joins the network still reports on the first poll. The three-tick grace stays, since at the default 30 second cadence it already covers the minute of dwell the report asked for.

## [2.51.0] - 2026-11-04

### Added

- A radio with no neighbour scan now says why (#1848). A scan can end in three ways and the plan used to show the same empty table for all of them: the radio answered and found nothing, the radio refused the scan, or the agent never ran it. The agent already knew the reason, since `iw` writes it to standard error and the shell runner used to drop it, so it now keeps the last line and sends one outcome per radio with the interface it ended up using and the number of BSSes it saw. The server stores the last outcome per interface and the channel plan shows it under the radio, which turns an empty table into a sentence that names the errno.
- A managed Netgear switch reports its chip again (#1835). The FastPath family publishes the model, the chip and the firmware in its private subtree, and nothing in the SNMP path read it, so the detail row stayed blank on a unit that has no agent to read `/proc/cpuinfo`. The identity is polled only when `sysObjectID` sits in the Netgear enterprise subtree, so no other vendor pays for a private query, and a unit that does not answer keeps whatever the generic readers found. Firmware and short model are used as fallbacks only, because ENTITY-MIB already answers those two. Memory is deliberately left empty: the subtree has `MemFree` and `MemAvailable` but no total, and a percentage built from those two measures the reclaimable part, not the used one.
- The agent push interval is a per-unit setting (#1476). Units differ in how often they should report: a busy access point wants a short cadence, a modem on a metered link does not. The reinstall now writes the value into `/etc/config/netpulse-agent` through `uci`, next to the server and the token, so it lands in the conffile that survives a sysupgrade. Leaving it empty removes the key and the agent falls back to its own default of 30 seconds, so nothing changes for a unit that never sets it.
- The ASU exclusion list can be written on the router from the firmware card (#1769). When `owut check` reports packages missing in the target version, the card offers to append them to `attendedsysupgrade.owut.remove` with `uci` and commit, after a confirmation. That makes `owut download`, `owut install` and `owut upgrade` behave exactly like running them by hand on the unit, instead of keeping a second list in the browser. Package names are validated before they reach a shell line, and packages already in the list are not duplicated.
- The server can serve the OpenWrt agent as an installable package (#1476). It builds the `.ipk` on the fly from the embedded binary and serves it from `/api/agents/{slug}/package`, so a reinstall installs the agent with its own init script and `/etc/config/netpulse-agent` as a conffile that survives a sysupgrade. Routers on OpenWrt 25.12 get the same treatment through `apk`: the package format of apk-tools 3 is signed, so the server does not fabricate it and instead serves the `.apk` the release workflow already builds, once it sits next to the binary in `agents/`. The script tries `opkg` first, then `apk`, and falls back to the previous loose-file install if there is no package manager or the download or the install fails, so nothing that worked before can break.
- The firmware card can reset the upgrade state of a router (#1776). An attempt stuck in `running` or `rebooting` for more than fifteen minutes used to need an API call to clear, because the dismiss button only handled finished attempts. The status badge now offers a reset that drops the stale record, and a genuinely live upgrade is still respected.
- Clients in the topology show their VLAN, wired and wireless (#1757): the router list carries the bridge VLAN filtering table, and each chip is coloured by the VLAN of the port it sits on, with the id and the LuCI name in its tooltip. The agent now also reports the access interface and the SSID of every wireless station, so a wireless client resolves its VLAN through the AP interface listed in the bridge table, the same way a wired client resolves it through its port. A client with neither a port nor an interface stays unlabelled instead of guessing.
- Configuration backups can now run on a schedule (#1795): a card on the Firmware upgrades page picks a weekday and a time, and the server keeps the last and next run so a restart does not lose the cadence. The archives are isolated from the firmware uploads, which also makes them visible from the upgrades page instead of being buried in the generic backup listing.
- Pending upgrades show their configuration backup (#1795): the upgrade card exposes the archive that belongs to the unit, so restoring after a flash no longer means hunting for a file by date.
- The exclusion list for an ASU build is offered from the router itself (#1769). `owut check` now also reads `attendedsysupgrade.owut.remove`, the list the owner already maintains for packages that are not in the OpenWrt feeds, and the firmware card fills the exclusion field with it when the field is still empty. The list is never sent on its own: it lands in a field you can edit, and `owut -r` only carries what you leave there. A router without that option behaves exactly as before.

### Changed

- An automatic backup is a single `.tar.gz` holding the database, the `.ssh` directory and `tls/` (#1864). It used to carry only `netpulse.db`, so restoring on a fresh host brought back data and settings but left the server unable to SSH into the routers: every agent reinstall and self-heal failed until the key was regenerated and copied to each router by hand. Restoring is `tar -xzf netpulse-<timestamp>.tar.gz` inside the data directory. The retention keeps purging old `.db.gz` and `.db` backups, and the settings page now says what a backup contains.
- Five-minute buckets are kept for 90 days instead of a year, and the copy the updater takes before an update is compressed. On a live install the database had reached 419 MB, 182 MB of it in five-minute buckets that were only 64 days old, and the three copies the updater keeps were full uncompressed dumps: at a year of history that is about 1.3 GB of database and 3.8 GB of copies on a container with a couple of gigabytes free. Ninety days keeps the quarter view, and the copies shrink to a third (419 MB to 130 MB measured on the nightly backups). A rollback restores from the compressed copy, dropping the stale `-wal` and `-shm` first so no writes from the previous version land on the restored file (#1862).
- Every page now shares the same width and the same header gap (#1823). Alerts and Settings capped their content at their own width while the rest used the shell, so Alerts looked narrower than the menu it sits in. The breadcrumb also sat outside the block that holds the explanation, which is why the gap under it differed from page to page. Both now come from the same shell width and the same header block.
- The in-app help covers integrations and certificates (#1823). Two flows are new: one walks through the add-ons group in Settings, the vendor catalog and what a pusher is, including the units that already push without a record; the other covers the HTTPS card, from the certificate or private CA source to the agent pin and the extra options for connection strings and plain HTTP. Both cite the real UI labels as chips, like the rest of the page.
- The Channels page no longer repeats its name (#1823). The top bar said Canales and the page said Analisis de canales right below it, because it was the one page that kept its own title and had no breadcrumb. It now follows the same header as the rest. The extra margin that pushed the explanation away from the breadcrumb on Routers, Devices, Reports and Roaming is gone too, so the gap is the same everywhere.
- Every page header now uses the same layout as the topology one (#1823). Alerts, Devices and Settings still placed the breadcrumb and the explanation differently, with a slash separator and a caption-sized line, so the text landed in a different spot on each page. They now share the chevron separator, the caption breadcrumb and the body-sized explanation, aligned the same way.
- Firmware upgrades no longer repeats its own name (#1823). The page was the only one still printing the section title under the top bar, and the line below it opened with the same words. The title is gone and the line now says what the page does: track each unit, start the flash and keep a copy of the configuration first.
- Page headers follow the topology one (#1822): the breadcrumb keeps its small caption size with the same chevron separator, and the line under it grows to the body size in the secondary colour, so the explanation reads before the controls. Every refresh control is icon-only now, square and with the accessible name kept, which also matches the height of the rest of the header actions.
- The page title is no longer printed twice (#1815). The top bar already shows it, so the copy under the breadcrumb is gone and what stays is the breadcrumb plus a one-line explanation of what the page is for. Refresh actions in the page header are icon-only now, with the accessible name kept, and every header button shares the same height.
- The per-unit actions live together now (#1803). **Regenerate token** moved from Settings > Fleet to the Actions column of the agents card, and **Forget host key** moved from the unit detail to the same card, so a unit's configuration is not split across three screens. Both keep their confirmation dialog and only appear where they apply: the token for netpulse agents, the host key for units NetPulse polls over SSH.
- The settings group goes back to its Integrations label and the section that hosts the vendor integrations manager is the one called Complementos (Add-ons in English), which is how the code comment already described it (#1784).
- The rack picker names its groups the way the rest of the UI does (#1804): **Fleet units** instead of Routers and **Clients** instead of Devices.
- A unit can be mounted at full width, half width or a third of the rack (#1804). Two or three devices now fit on the same shelf: the placement dialog asks for the width, and the slot search already worked in columns, so the free-space check and the drag respect it. Patch panels keep the width of their template.
- A rack is created with any height you type instead of picking from six presets (#1804). Home-built racks are rarely 6, 9, 12, 18, 24 or 42 U; the field accepts 1 to 45 and keeps the same validation as before.
- Ports of a racked fleet unit show their name in the tooltip instead of the SNMP ifIndex (#1804): the port keeps its id as the key for cables and profiles, but the label the unit publishes (`ifName`/`ifAlias`) is what you read. Existing profiles get the label from the live unit detail, so a switch placed before this change reads the same as a new one.
- Patch panel ports are numbered the way the panel is (#1804): the tooltip and the accessible name say 1 to 48 instead of the internal `p01` key, which is what a person reads off the hardware.
- The rack picker favours the unit name over its model (#1804): the model tag used to hold its full width and truncated the hostname first, so two units of the same family looked identical. The tag now gives way and caps at under half the row, and both show their full text on hover.
- The rack picker lists every wired client that can be racked (#1804), not a short list of guessed types. The old filter only offered switches, servers, desktops and cameras, so modems, single-board computers, printers and anything the classifier could not name stayed hidden: the reporter saw 7 of their 32 clients and could not mount three of them. Phones, tablets, laptops and room appliances are still left out, and the panel says so.
- The front panel of a racked unit only shows its physical ports (#1804). SNMP units publish their VLAN interface and their LAG as ethernet, so a TP-Link Omada put `vlan1` (ifIndex 1) and the port-channel (32769) on the faceplate next to the 28 real ports. The poller already classifies each interface by its IANA `ifType`; the faceplate now skips anything with a family, so VLANs, LAGs, bridges and tunnels stay out of the drawing while cables and profiles keep resolving by ifIndex.

### Fixed

- An automatic backup no longer fails with `archive/tar: write too long` on a live server (#1866). The archive sized the database entry from a `stat` and then copied until EOF, so a database that grew mid-copy overran the header and the backup aborted, which on a busy install meant no backup at all. The copy now comes from a `VACUUM INTO` snapshot, which has a fixed size and is a valid database on its own, and the tar entry is copied up to the declared size so a growing file can never overrun it again.
- An agent whose SSE stream is cut by a server restart reconnects in seconds instead of minutes. The reconnect delay only went back to its minimum when the stream ended cleanly, and a restart, a dropped connection or a proxy timeout all end it with a read error, so every deployment doubled the wait until it reached five minutes. During that window the server reported no agent on SSE while the agents kept pushing over plain HTTP (#1859). Agent 3.0.35.
- The init written by the installer no longer registers a service whose binary is missing. After a sysupgrade, when the self-heal could not fetch the agent (no environment file, unreachable server, digest mismatch), the init still handed procd a path it could not execute: the service reported as started, procd retried and gave up, and the agent never ran. It now says why and leaves the service alone, so the failure shows instead of hiding behind a started unit (#1857).
- A reinstall that cannot finish its setup now says so and still brings the agent back. After the binary was swapped the service was still stopped, and any failing step of the remaining setup (writing the environment file, installing the init script, clearing the old watchdog, enabling the service) aborted the script with `set -e`, leaving the new binary installed and nothing running. Those steps now report on stderr and carry on, the environment file and the init script are written to a temporary file and moved into place so a failure cannot truncate the one in use, and the restart is attempted even when a step fails, exiting with a distinct code if the agent does not come up (#1855).
- A reinstall that fails no longer leaves the agent down. The installer stopped the service before it had anything to install, so a download that could not reach the server or a binary whose digest did not match exited with the previous agent already stopped and nothing to start it again. The download and the digest check now happen first, the service stops only to swap the binary, and a failed swap restarts the previous agent and says so. The three diagnostics that still went to stdout (unknown architecture, endianness, digest mismatch) now go to stderr, which is what the server reads to explain a failed reinstall (#1853).
- A reinstall that cannot download the agent binary or install the package now says so on stderr, instead of dying silently on the first failing command (#1737).
- An SSH reinstall that fails now reports the last line the router printed on stderr, not just "Process exited with status 1", so the reason (a failing curl, a full filesystem, a missing command) reaches the operator (#1737).
- Addresses that come and go within a minute are no longer clients (#1818). Randomised MACs, phones that probe once and mesh units that bounce an association all reached the device table, the counters and the new-client alert within a single poll. A MAC the database has never seen now has to stay online for a minute before it is stored, counted or alerted, and when it finally lands the row keeps the moment it was first seen instead of the moment it was promoted. The wait is kept in memory on purpose: it is a judgement about the current poll cycle, so a restart costs one extra minute at most, and a device that already exists in the table is never held back. Without a database the check steps aside and the old behaviour returns.
- The neighbour scan survives a radio whose AP interface refuses to scan (#1839). On Asuswrt and other Broadcom firmwares every radio exposes an AP interface and a managed one, the AP one answers `Operation not supported (-95)` to a scan, and the picker preferred AP, so those units reported no neighbours at all while the managed interface on the same radio would have answered. The agent keeps the AP first and, when the scan fails, retries on another interface of the same radio within the same cycle, at most twice, which leaves the uplink alone on units where AP works and fixes the ones where it does not. Each radio also reports the outcome of its scan, the interface that answered and the reason when none did, so a refusal and an empty band no longer look the same on the server.
- The channel plan stops moving a wide radio to the other half of the channel it already uses (#1844). The current block was matched by equality, so a 40 or 80 MHz radio on a channel that is not the block primary matched no block, kept the "this channel cannot be recommended" flag and fell into the DFS path, which suggests a channel without looking at the neighbour count. A radio on 48 at 80 MHz got 36 with every score at zero, and 36 to 48 is the same block, so the advice was not even a different channel. The block is now found by coverage and the plan will not suggest the primary of the block the radio is already on. The 2.4 GHz overlap rule and the DFS rule keep moving a radio without measurements, because there the move is the point.
- A reinstall no longer downgrades an agent that is ahead of the server (#1840). The binary and the package endpoints compare the version the router last reported with the one embedded in the server and answer with a conflict when the router is newer, because serving an older build would revert fixes without a word. A unit that is down or has never reported is not blocked, so self-heal keeps working, and `?force=1` is the explicit way to reinstall anyway. The release workflow also fails when `agent/VERSION` goes backwards, which is how a server ended up embedding an agent older than the fleet.
- A gateway without AdGuard no longer leaves half a row empty (#1834). The row width was decided by the two visibility checkboxes while the AdGuard card decided on its own whether to render, so on a unit without AdGuard the WireGuard card kept half the row and the other half stayed blank. The span now follows the cards that actually render: one card takes the full row, two split it. WireGuard is held to the same rule as AdGuard and only appears when the unit has a tunnel, which leaves a configured but idle tunnel visible because the interface is still there.
- An owut upgrade that finishes updates the stored firmware target (#1825). The target row only got the new version from the agent callback, so a unit upgraded through the owut flow kept showing the previous version on every surface that reads the stored column while the board already reported the new one. The confirmation after the reboot now writes the version the board reports.
- A locally administered MAC with no address and no lease is no longer remembered (#1818). The NMRP address a Netgear unit announces while it reboots to flash firmware never asks for an IP, so nothing but the memory of the previous cycle kept it in the client list with a lease that did not exist. The entry is still persisted as soon as it has an address, a DHCP lease or a previous record, so virtual machines and phones with MAC randomisation are untouched.
- Locally administered MACs are recognised by the server itself (#1818). The flag only came from the agent discovery scan, a snapshot taken at one moment, so a MAC that lives in the switch FDB for a few seconds (the NMRP address a Netgear unit announces while it reboots to flash firmware) was never marked and entered the client list as an unknown device. The bit is now read from the address, so those entries are identifiable even when discovery never saw them.
- Rotating the agent token now reaches the configuration the agent actually reads (#1816). The packaged init prefers the UCI config and only falls back to the environment file when the UCI token is empty, while the rotation rewrote the environment file alone. A router that still carried a token from an older install kept pushing with it and got a 401 on every cycle, forever, while SSH polling made it look healthy. The hot rotation now writes server, slug and token through `uci` when the config file is present, before restarting the service.
- The served installer is always LF (#1812). A checkout with `core.autocrlf=true`, which is what Git for Windows picks by default, put CRLF in the embedded `install-agent.sh`, and the busybox ash on the router rejected the script with a syntax error. The embedded copy is normalised before it is served, and `.gitattributes` now forces LF on the shell files that travel to a router. The copy check compares both sides normalised, so it still catches a real divergence on a Windows checkout.
- The pre-flight checks speak the language of the UI (#1811). Their detail text was written by the server in Spanish, so an English interface showed "3393 MB libres" next to a translated label. Each check now publishes a stable code with its numbers and the frontend translates it, leaving the server text as a fallback for older clients.
- A resolved alert now shows what it resolved (#1466). The closing event used to list a bare internal id, because the original alert is removed from the live feed the moment it resolves and the lookup ran against that same list. The details are read from the persisted log instead, which keeps the title, the moment it fired, the type and the variables, so the block reads like the alert it closes.
- A reinstall now keeps the UCI configuration of the packaged agent in sync (#1476). On a router that already carries the `.ipk`/`.apk`, `/etc/config/netpulse-agent` is the conffile the init reads and the one that survives a sysupgrade, but the SSH reinstall only rewrote the agent environment file, so the native config kept the old token and could point at a server that no longer exists. The script now sets server, slug, token, SPKI fingerprint, scan interval and both ping targets through `uci` when the config file is present, deletes the target keys when they resolve to nothing, and adds the config and its uci-defaults to the sysupgrade list. Routers without the package are untouched: they keep working from the environment file.
- Units now report the MACs of all their interfaces (#1765). Only the bridge MAC was absorbed, so the CPU port of a DSA switch, a VLAN interface or a radio could be learned by a neighbour and published as an unknown client forever. The agent sends the list and the server absorbs it; the field is optional, so older agents and pushers keep working unchanged and an external pusher will populate it when it is updated in its own repository.
- The default route of the gateway no longer appears as a client (#1791). Its MAC sits in the ARP table and nothing else claimed it, so it showed up as an unknown device with no name and inflated the client count. It is now absorbed by the WAN gateway IP learned from the router, and the Internet card shows that address as **Default route** next to the public IP.
- Topology links now end on the client node (#1791). Collision separation moved the chips after their cable paths were built, so the links kept pointing at the old coordinates and ended in empty space. Separation now runs first and every wired link lands on its chip.
- Clients behind an inferred leaf switch now hang from it (#1791). The inferred node was created but its clients kept pointing at the gateway that handed them their IP, so the node showed up empty and the cables went straight to the router. They are attached to the inferred node now, which in turn hangs from the managed switch.
- Chips of right-edge units now fan to the right (#1791). The old bias pushed them inward and piled them over the incoming links. The right edge uses the outward arc, so the cluster clears the center of the diagram.
- TP-Link switches now report model, firmware, CPU and memory through their enterprise MIB (#1802). The firmware answers neither ENTITY-MIB nor HOST-RESOURCES-MIB, so `sysObjectID` selects the vendor and four private OIDs fill values that used to stay empty. The private MIB wins over the generic fallback, and a missing OID leaves the field unknown instead of zero.
- SNMP switches now read the generic ENTITY-MIB (#1767): the chassis row supplies `entPhysicalSoftwareRev` as the firmware (falling back to `entPhysicalFirmwareRev`) and `entPhysicalModelName` as the short model. Units that only advertised a long sysDescr now show a real firmware version and a usable model name.
- The packaged OpenWrt agent now receives its UCI configuration (#1772): the procd service passes server, token, slug, interval, scan interval, ping targets and SPKI fingerprint in a single `procd_set_param env` call. Bare `export`s never reached the daemon, so setting the ping targets in LuCI left the latency cards empty.
- Opening the Channels page no longer starts a WiFi scan (#1794): with the periodic scan off, stale data used to trigger one automatically after six hours. Scanning happens only when you press **Scan now**, so beacon-sensitive clients keep their association.

### Thanks

This release exists because people filed good issues, attached logs and tested builds until the fix held.

- @Bann-DEV for ten issues and five pull requests, including the Netgear FastPath chip and identity read from its enterprise MIB (#1835), plus the interface MACs a unit reports, the MikroTik health table, the UCI configuration that never reached the process and the CRLF installer.
- @crowedavid for eight issues that shaped the release: the resolved alerts that lost their detail (#1466), the traffic peaks (#1786), the topology work (#1791), the Channels page that scanned on its own (#1794), the backup configuration (#1795), the SNMP vendor quirks (#1802), the fleet review (#1803) and the rack diagram (#1804).
- @MassiPi for the custom certificates and the interface, VLAN and MQTT reports behind the VLAN chips (#1756, #1757, #1764).
- @jeffarndt for catching the pre-flight checks answering in Spanish while the UI was in English (#1811).
- @edwardally for the question about the temperature alert threshold that led to reviewing that path (#1736).

## [2.50.0] - 2026-10-31

**Router integrations are here.** This release completes the Integrations section that deploys, runs, updates and edits vendor pushers for you: MikroTik RouterOS, Asuswrt and Asuswrt-Merlin (installed on the router itself over SSH, the Merlin way under `/jffs` or with a password sign-in on stock dropbear), UniFi controllers, and a vendor catalog that grows without touching the core. The integration code lives in a separate repository, [netpulse-integrations](https://github.com/gnacho/netpulse-integrations), and each vendor ships as its own standalone binary speaking the same signed ingest contract as the native agent. You only ever download and run the code for hardware you actually own: no UniFi controller, no UniFi code on your box. That is the deal that makes NetPulse compatible with more platforms every release while the server binary carries no vendor code inside and the shared code stays a small contract anyone can review.

### Added

- UniFi controller vendor (#1695): a read-only `unifi-pusher` for self-hosted UniFi Network controllers, both UniFi OS consoles (UDM, UDM Pro, UNVR and similar) and classic standalone ones; ui.com cloud accounts are not supported, the pusher only speaks to a controller reachable on the LAN. One site per integration: gateways, switches and access points with their ports and uplinks (the topology hangs together without LLDP), wired and wireless clients with band and signal, MAC-to-IP mapping, and gateway uptime and identity. Surfaces with no verified read-only match (DHCP leases, per-interface counters, VLANs, roaming, CPU, temperature) are not emitted. It deploys from the Integrations section like RouterOS, on the host that runs the server.
- The Integrations vendor catalog ships as a manifest (#1706): `vendors_seed.json` names each vendor with its release tag prefix, binary and architectures, so adding a vendor or an architecture is a manifest entry instead of a compiled table in the core.
- Integrations in ssh mode accept password authentication (#1708): when the optional companion file `<data-dir>/integrations/<slug>.sshpass` (0600, same discipline as the environment file) exists, the server signs in to the router with the integration username and password; without it the server key stays the default and preferred path. The create and edit forms reuse the same password field for it (empty on edit keeps the current one), the password never reaches the database or any API response, deleting the integration removes the file, and an authentication rejection reports its own `ssh_auth_failed` code instead of the generic `ssh_failed`. Stock Asuswrt (dropbear with password auth only) now works with no manual key setup.
- Inactive agents in the fleet table now offer Rearm, Reinstall and the copyable install command next to Remove, so a rejected token (HTTP 401 after a reboot or a server move) can be fixed without removing the agent or losing its history. NetGrip rows offer Rearm only and external pushers keep Remove only.
- The card and the detail of a unit pushed by an integration (RouterOS and other vendors) show why it is offline: authentication rejected, missing API endpoint (old firmware, REST needs RouterOS 7+), connection refused or pusher stopped, with the raw pusher error on the tooltip.
- The on-box server init script now refuses to start when its data dir is not a real mount (default overlay paths excluded), so an unmounted USB stick can no longer leave a fresh SQLite database on flash. It also moves to `START=99` to let USB mounts settle first.
- The agents table marks a rejected-token agent with its own badge the moment the pusher authenticates with a stale token (a reboot or a server move does it), and the badge clears itself on the first valid push. The Integrations rows carry the same offline classification as the unit detail, so a dead integration explains itself in place (#1719).

### Changed

- The manual documents the agent recovery flow (Rearm restarts the agent service, Reinstall rotates a rejected token) and the agent tooltips and banners point to the agents section on Devices, which hosts the reinstall action, instead of the router detail page.

### Fixed

- Integrations in ssh mode on procd vendors (#1709): the generated init now loads the router environment file into the pusher process with a single `procd_set_param env` call (extra calls overwrite each other, so only the last variable survived), refuses to start when the environment file is missing or unreadable, and keeps the file watcher so an env change still restarts the service with the new values. Before, a procd vendor started its pusher with no `NETPULSE_*` or vendor variables at all.
- Heavy write volume on-box (#1700): the on-box server now runs SQLite in WAL mode with `synchronous=NORMAL` and `temp_store=MEMORY`, the same engine as every other deployment. The previous on-box choice (rollback journal DELETE + synchronous FULL, Fase 9 R6) rewrote pages and journal on every transaction and tripled the measured write volume (45 GB/day on a USB stick with a 107 MB database, versus 13.7 GB/day in WAL with the same fleet). WAL with `synchronous=NORMAL` cannot corrupt on a power cut; only the commits not yet synced are rolled back. The hourly checkpoint and nightly jobs now run for on-box installs too, so the `-wal` file stays bounded.
- SQLite aggregation spills (the `etilqs_*` temp files) no longer hit disk by default. The report measured two ~3.16 MB temp files per 60 s window, about 9.1 GB/day and two thirds of the server's process writes with a ~100 MB database; with `temp_store=MEMORY` the same aggregation happens in RAM (a few MB per query).
- Asuswrt over SSH installs the Merlin way (#1705): binary and environment under `/jffs/netpulse`, a small pidfile control script for start, stop and status, and the boot hook as a managed block inside `/jffs/scripts/services-start` (removed cleanly on uninstall) instead of a procd service, which Asuswrt does not have. Nothing is written outside `/jffs` except the hook line.
- Enabled local integrations resume on boot (#1704): after a server restart every enabled pusher starts again, and rows left stale by a crash or a kill reconcile to what is actually running.
- Pre-pin pusher environments heal on update and edit (#1699): an integration created before the SPKI pin change gets its environment rewritten by the next update or edit instead of staying pinned-less until it is deleted and recreated.
- Pusher environments ship the server SPKI pin (#1685): external pushers verify the server TLS certificate against the pinned public key, the same trust model as the native agent.
- The greeting line on the Overview ("N important alerts") now counts the same alerts as the bell and the Alerts page (unread, level-filtered), instead of the health score breakdown. A health penalty without a visible alert, such as a down VPN peer with the vpn category set to "Nada", used to leave a phantom counter that could not be cleared from anywhere (#1707).
- OpenWrt 21.02 on-box package (GL.iNet GL-MT6000 report): the `.ipk` now installs `/etc/init.d/netpulse`, the agent init and the uci-defaults scripts as executable (`0755`), and the packaging scripts verify the modes inside the built `.ipk`.
- OpenWrt 21.02 on-box package: the procd init now uses ONE `procd_set_param env` call with all variables (in 21.02 each extra call overwrote the previous one, so `NETPULSE_ONBOX` and `DATA_DIR` never reached the process), and `stdout`/`stderr` are set as boolean params so server logs show up in `logread`.
- Gateway autodetection no longer picks the ISP-side (public or CGNAT) address on an on-box server: when the default route's via is not a private LAN address, the gateway is the router itself and its LAN IP is taken from the private subnet route. Dedicated LAN servers keep the previous behavior.
- The server generates its SSH keypair in-process (crypto/ed25519 + x/crypto/ssh) instead of calling `ssh-keygen`: on OpenWrt 21.02 the available keygen is Dropbear's and writes a format crypto/ssh cannot parse, which silently degraded the server to the demo dataset. An existing unparseable key is backed up and regenerated, and the public key fingerprint is computed in-process.
- The default on-box port is now 3100 instead of 3000, which collides with the AdGuard Home UI shipped by GL.iNet firmware. Existing installs keep their configured port.
- The initial bootstrap password is removed from UCI after a password change, so the generated plaintext no longer stays in `/etc/config/netpulse` forever.
- README: `DEMO_MODE=1` requires `AUTH_PASS` even in demo mode, and the settings section holding the SSH public key is called Fleet (formerly documented as Network).
- `NETPULSE_DB_ROLLBACK_JOURNAL=1` restores the previous on-box SQLite journal engine (DELETE + synchronous FULL) after the #1700 default change; `NETPULSE_DB_TEMP_STORE` (`memory` | `file` | `default`) controls where SQLite aggregation spills go, and is also settable on-box via the new `db_rollback_journal` / `db_temp_store` UCI options.

### Security

- Dependencies: `minimatch` forced to 11.0.3 through overrides (#1721, Dependabot alert 37). The globparts amplification advisory has no 10.x patch and the package only reaches the build through the lint toolchain, so the override is the only path.
- Dependencies: pick up the gonzalop/mq audit fixes (#1693).

## [2.49.4] - 2026-10-30

### Added

- The client view can pin its filter set as the default. The pin in the filter bar stores the current fleet, band, type, status, weak signal, minimum signal and AdGuard filters in the browser of that device, and they are restored every time the view is opened. Free text search stays out on purpose because it arrives from deep links.
- `CONTRIBUTING.md` requires a recap of every open issue and pull request before cutting a release, saying what ships and what waits.

### Fixed

- Clearing the client filters now also resets the weak signal and minimum signal controls, which were previously left behind.
- The manual describes every control of the client filter bar, including the weak signal, minimum signal and AdGuard filters, and documents the pinned filters.

## [2.49.3] - 2026-10-30

### Added

- Devices that nothing else named, typically servers, switches and access points with a static address that never takes a lease, now fall back to the forward-confirmed PTR record of their address. Lookups run in the background with a cache, only private, CGNAT and link-local addresses are queried, and `NETPULSE_RDNS=0` turns it off. The device type is guessed again from the new name, and a host named this way is no longer counted as an unknown device.

### Fixed

- The fleet root port is resolved from the elected parent's MAC, falling back to the gateway MAC, so the topology guard no longer degenerates into "the deepest candidate wins" when the gateway MAC never shows up in a downstream switch FDB.

## [2.49.2] - 2026-10-29

### Added

- Router integrations can now be edited in place. Changing the host, the username, the password or the interval rewrites the pusher environment and restarts it, so a wrong value no longer forces deleting and recreating the integration. The editor covers both the local and the SSH deployment modes and keeps the current password when the field is left empty.

## [2.49.1] - 2026-10-29

### Fixed

- Router integrations wrote the pusher interval as a bare number (`30`) while the external pusher parses it with Go durations, so every integration stopped on start with `invalid NETPULSE_INTERVAL`. The value is now written with its unit (`30s`). Regression test added.

## [2.49.0] - 2026-10-29

### Added

- Integrations section to add external router pushers (MikroTik RouterOS and Asuswrt) from the app: it resolves the latest published release of each vendor, verifies the SHA-256 before running anything, keeps the credentials in a 0600 env file, registers the router as external and starts, stops or updates the pusher.
- Tests for the vendor manifest, release resolution, checksum verification, safe tar extraction, env escaping and the store.

## [2.48.6] - 2026-10-29

### Fixed

- **Los valores por defecto de las alertas coinciden en frontend y backend (#1672)**: el frontend declaraba `clients` en "Solo urgentes" mientras el backend usaba "Todo". Ese valor no era solo del demo: rellena las categorías que falten al leer o escribir `/api/alerts/config`, así que si la lectura fallaba el panel mostraba un nivel que el servidor no usaba, y guardar desde ahí persistía el valor equivocado. Ahora las dos copias son iguales y un test compara las seis categorías para que no vuelvan a separarse. Se elimina además `passesAlertConfig()`, que ya no usaba nadie desde el arreglo del nivel "Nada".

## [2.48.5] - 2026-10-29

### Fixed

- **El historial del demo respeta los niveles de categoría (#1662)**: el primer arreglo filtraba la lista de entrada, pero el feed del demo añade por su cuenta un conjunto de eventos, así que las categorías en "Nada" seguían apareciendo. Ahora el filtro se aplica al feed ya construido: con señal y VPN en "Nada" el historial pasa de 18 a 13 eventos.

## [2.48.4] - 2026-10-29

### Fixed

- **La tarjeta de alertas recientes respeta los niveles de categoría (#1662)**: el panel del inicio listaba los primeros eventos sin mirar la configuración, así que una categoría en "Nada" podía asomar ahí mientras el historial y la campana la ocultaban. Ahora las tres vistas comparten el mismo criterio.

## [2.48.3] - 2026-10-29

### Fixed

- **El nivel "Nada" de una categoría la oculta del historial y de la campana (#1659)**: antes el nivel solo decidía qué se notificaba, así que una categoría en "Nada" seguía guardando eventos, apareciendo en el historial y sumando en la campana. Ahora "Nada" no registra el evento, no lo persiste y oculta los ya guardados sin reiniciar, mientras "Solo urgentes" sigue registrando todo y avisando solo de lo urgente. El contador del servidor y el del frontend usan el mismo criterio.
- **El demo respeta los niveles de categoría (#1662)**: la lista de alertas del demo se filtra con la configuración vigente, así que la campana y el historial dejan de contradecirse y cambiar un nivel en los ajustes del demo se ve al instante. Al volver a "Todo" la categoría reaparece con sus eventos.

## [2.48.2] - 2026-10-29

### Added

- **Tercera vía de sonda WiFi en nodos Asuswrt con dhd (#1529)**: cuando ni `iw` ni la tabla de estaciones devuelven clientes o bandas, el agente recurre al binario Broadcom `wl` para listar las estaciones asociadas con su banda y ancho de canal. Corre solo como último recurso, así que no añade coste en los routers que ya funcionan con las vías normales. El agente sube a 3.0.30.

### Fixed

- **Instalador del agente: comprobación previa del servidor y copia atómica del binario (#1654)**: antes de tocar el router, el instalador verifica desde el propio router que alcanza `api/health` del servidor y aborta con un mensaje claro cuando no lo alcanza, por ejemplo si el servidor tiene TLS activo y se pasó la URL en HTTP. La copia del binario va a un fichero temporal que después se renombra de forma atómica, con códigos de error propios en lugar de un `scp` directo al destino final, de modo que una copia cortada ya no deja un binario truncado.
- **Interfaces fantasma Broadcom fuera del panel de puertos (#1542)**: los puertos internos de los nodos Asuswrt que se anuncian como `dormant` o `unknown` y nunca suben dejan de contarse, así que el panel y los totales reflejan solo puertos reales. Los puertos caídos de verdad se siguen mostrando.

## [2.48.1] - 2026-10-29

### Fixed

- **UI inaccesible desde la LAN tras actualizar a 2.48.0 (#1647)**: el listener HTTP pasaba a `127.0.0.1` en cualquier instalación sin TLS, así que la actualización cortaba el acceso desde otros equipos sin ningún aviso. Ahora el loopback queda reservado a instalaciones nuevas (todavía sin base de datos), las que ya tienen `netpulse.db` conservan todas las interfaces, la decisión se guarda en `data/.bind-mode` para que un reinicio no abra una instalación nueva, el `.env` nuevo escribe `NETPULSE_BIND=127.0.0.1`, el arranque registra la dirección real y avisa cuando es solo local, el instalador deja de anunciar una URL de LAN que no responde y `NETPULSE_BIND` sigue mandando.

### Changed

- **Dependencias actualizadas**: se actualizan las dependencias directas de la app y de los tres módulos Go, incluidas `mq`, `gosnmp`, `mcp-go`, `x/crypto`, `x/net`, `x/text` y `modernc.org/sqlite`. `govulncheck` no encuentra vulnerabilidades alcanzables y no hay cambios de comportamiento previstos.

## [2.48.0] - 2026-10-28

### Security

- **Listener HTTP en loopback por defecto sin TLS (#1607, #1608)**: sin TLS ni HTTPS on-box el servidor escucha en `127.0.0.1`, de modo que una instalación nueva no acepta acceso desde la LAN. `NETPULSE_BIND=0.0.0.0` lo abre a propósito. Las instalaciones que ya existen mantienen el listener abierto (ver #1647).

### Added

- **Errores por puerto en el beacon (#1620, #1622)**: el switch envía los contadores de errores RX y TX de cada puerto (`ie`/`oe`, los mismos valores que `ifInErrors`/`ifOutErrors` de la IF-MIB) y el servidor los guarda en `port_series_raw`, de modo que la salud del puerto deja de calcularse con errores a cero. Los beacons antiguos siguen valiendo: los campos son opcionales y se leen como cero.

### Changed

- **Asuswrt/Merlin pasa a integración externa (#1579)**: el tipo nativo `asuswrt` se migra a `external` conservando el token, las sondas portables siguen compartidas y el nuevo `asuswrt-pusher` vive en `netpulse-integrations`. Desaparecen el alta como `asuswrt` y su actualización desde la UI. La instalación y actualización pasan a ser manuales, como en las demás integraciones externas.

### Fixed

- **Self-heal del agente sin binario por HTTP**: el init solo descarga el binario si el servidor es HTTPS o si `NETPULSE_ALLOW_INSECURE_COMMANDS=1` está activo. Antes aceptaba un checksum que viajaba por el mismo canal HTTP, así que un intermediario podía sustituir binario y digest. La guarda está en el init instalado, en el heredoc del instalador y en el init que genera la reinstalación.

## [2.47.0] - 2026-10-23

### Added

- **El agente sale de OpenWrt (#1481, #1500, #1501)**: sysinfo portable sin ubus (uptime, RAM desde `/proc/meminfo` con campos en crudo, zona horaria IANA desde `/etc/localtime`), clientes WiFi vía `iw station dump`, vecinos LLDP en texto cuando el JSON no existe, temperatura vía hwmon como último recurso y uplink resuelto por ruta default/LLDP. Tipo de router **asuswrt** con rol AP, badge de agente y actualización desde la UI (sin SSH ni procd). Probado en ASUS GT-BE98 Pro y Synology DS1821+.
- **Historial de presencia por cliente en Informes (#1493)**: tramos online de un cliente en 7/30 días, tiempo total, número de tramos, conexiones en 24 h y el router donde estuvo. El cálculo arrastra el tramo abierto si el cliente ya estaba online antes de la ventana (los equipos fijos ya no salen vacíos).
- **Acción "olvidar clave SSH" en la ficha de la unidad (#1477)**: tras un reflash o un upgrade que regenere las claves, el admin borra la clave registrada desde la UI con confirmación explícita; el siguiente sondeo re-registra con TOFU. Los errores del botón ya no se tragaban en silencio.
- **Tipo de dispositivo Módem/ONT (#1495)**: familia de hostnames de ONT clasificada automáticamente y disponible en el editor de dispositivos.
- **Evidencia ARP del puerto WAN (#1485)**: un ONT/módem en bridge tras PPPoE se dibuja como peer WAN bajo Internet en vez de fantasma u "otro cliente"; el agente y el poller SSH reportan la interfaz de cada entrada ARP y las unidades de flota sin MAC de bridge se fijan por id de router.
- **Copia de configuración standalone desde la tarjeta (#1462)**: el agente (3.0.19+) sube un snapshot de `sysupgrade -b` bajo demanda, descargable desde la propia unidad.

### Changed

- **Temperatura de CPU en x86 (#1484)**: se elige la zona térmica por tipo (`x86_pkg_temp`, `cpu-thermal`…) en vez de la primera legible, que era el ambiente ACPI; los equipos sin zonas caen a hwmon (`k10temp`/`coretemp`).
- **Velocidad de uplink desde la boca del hijo en enlaces LLDP (#1471)**: cuando el padre no determina la velocidad, manda la tabla del extremo hijo; enlaces sw1↔sw2 dejan de salir "—".
- **Refresco de releases con backoff y aviso de fallo (#1478)**: los fallos consecutivos esperan 5 min doblando hasta 1 h, el índice no se pisa con basura y la tarjeta distingue el último chequeo bueno del último intento fallido.
- **RAM legible y zona horaria en la ficha (#1501)**: la RAM total se muestra en MiB (2048, como el chip), la figura de usada la calcula el server desde los mismos bytes (deja de derivarse del porcentaje redondeado) y la zona horaria deja de estar siempre vacía.
- **README con colaboradores (#1499)**: quienes reportan y envían PRs están nombrados en los dos READMEs.

### Fixed

- **El agente sobrevive a sysupgrade (#1476)**: binario, env, init y symlinks de `/etc/rc.d` se añaden a `/etc/sysupgrade.conf` al instalar y reinstalar (el self-heal necesitaba su punto de entrada); el desinstalado limpia sus entradas. Vía API y one-liner.
- **Los switches ya no se listan a sí mismos como clientes (#1489)**: las MAC aprendidas en su puerto interno/CPU salen del FDB y se absorben como identidad propia, aunque las aprenda un vecino.
- **Uplink runtime manda sobre board.json (#1482)**: cuando netifd dice otra boca, la WAN se re-etiqueta y la del layout vuelve a su netdev (management en eth0, PPPoE en eth2 → WAN en eth2).
- **Alertas resueltas con su propio título (#1466)**: los cierres narran qué se resolvió aunque el evento original haya salido del feed, y sobreviven al reinicio del server.
- **Preflight SSH del one-liner con la identidad del server (#1473)**: el chequeo usa la llave que pasas con `--ssh-key`, no la por defecto.

Gracias a **Bann-DEV** por ocho issues (#1481, #1482, #1484, #1485, #1489, #1500, #1501, #1502) y dos PRs (#1490, #1491), con mediciones en hardware real (ASUS GT-BE98 Pro, Synology DS1821+); a **sweetlazyboy** por #1493; y a **crowedavid**, **pl-komuch** y **juflo** por sus informes y pruebas (#1430, #1410, #1325, #1475, #1474).

## [2.46.0] - 2026-10-20

### Added

- **Urgencia por peer WireGuard (#1441)**: no todos los peers importan igual. Marca un peer como *Urgente* (tarjeta del mapa o panel WireGuard) y sus caídas avisan como las de una unidad; los demás solo quedan en el registro. El mapa prioriza sus ranuras y el health score penaliza sus caídas (#1442). Y los peers caídos **siguen visibles** en el mapa: borde discontinuo, etiqueta y tarjeta con sus datos (#1440).
- **Roaming e itinerancia en flotas agent-only (#1431, #1450)**: las vistas de usteer y 802.11r se alimentan ahora del payload del agente, igual que el resto de la telemetría. Una flota gestionada solo por agentes (sin SSH) ya no ve el roaming vacío.
- **Chequeo periódico de releases publicados (#1444)**: NetPulse consulta cada día (configurable, 6 h a 7 d) el índice oficial de releases y la alerta de firmware desactualizado solo salta cuando el target configurado **existe de verdad**. Un target inventado es ahora un aviso de configuración propio, no una alerta permanente. Tarjeta en la página de firmware con el último chequeo y "comprobar ahora".
- **Velocidad en enlaces entre unidades resueltos por FDB (#1429)**: cuando el padre no reporta velocidad, se lee la tabla de puertos del extremo hijo (la evidencia FDB ya conocía su boca). La tabla de enlaces deja de mostrar "—" en sw1↔ap1, sw2↔ap2, sw1↔sw2.
- **Auto-resolución de la alerta de señal débil (#1452)**: la alerta se cierra sola cuando el cliente se estabiliza por encima del umbral + margen de histéresis durante N muestras consecutivas (ambos ajustables en *Datos y umbrales*). El episodio cerrado conserva duración y valor de recuperación; un cliente que desaparece no cuenta como recuperado.
- **SHA256 de referencia en la subida local (#1414)**: al subir una imagen propia puedes contrastar el hash calculado por el server con el de la publicación; si no coincide, aviso de no instalar.

### Changed

- **Topología: clientes cableados tras switches gestionados, reclamados por su switch (#1417)**: los clientes que la FDB de un switch de flota aprende en sus puertos de acceso cuelgan de él, no del gateway (los Sonos tras sw1, por fin).
- **WireGuard conecta de verdad (#1443)**: los eventos de conexión de túneles iniciados por la propia unidad ya no se pierden, cada reconexión emite su connect (sin coalescing), y el seguimiento usa la clave pública estable del peer (el índice del dump fabricaba pares fantasma de caída+conexión).
- **Health score con VPN (#1442)**: una interfaz WireGuard caída (-10) o peers urgentes caídos (-6, tope -12) ya no dejan la nota en 100; el desglose explica cada penalización.
- **Detección de bridge del agente 3.0.19 (#1435)**: unidades cuyo bridge no se llama br-lan/br0 (p. ej. switches con bridge `switch`) reportan FDB real de nuevo.
- **Nombres de peers GL.iNet y cables de Internet (#1433)**: los peers con nombre del servidor wgserver del firmware GL.iNet se muestran con su nombre, y las curvas VPN terminan en el borde del nodo Internet sin solaparse con el WAN.
- **Botón "Actualizar NetGrip" (#1436)**: la acción de flota sobre unidades NetGrip explica que dispara el self-update del panel y "actualizar todo" compara contra la última release de NetGrip, no contra el agente embebido.
- **Hosts Proxmox sin invitados (#1446)**: un nodo PVE con 0 CTs se dibuja como hipervisor (anillo e icono), no como cliente cableado.
- **Landing migrada a TypeScript (#1425)**: los catálogos de traducción se verifican en build (ES debe cubrir EN).
- **El feed de alertas se sincroniza al instante (#1434)**: marcar leídas, limpiar o resolver ya actualiza Resumen y la campaña por SSE en el momento, sin esperar al ciclo de sondeo.
- **Revisión del selector de método (#1414, feedback)**: pasos owut agrupados y con tooltips, "Guardar" oculto en modo owut (era un resto del flujo URL) y aviso cuando se sube una imagen sin SHA256 de referencia.

### Fixed

- **Aristas del flag de urgencia (#1445)**: dos urgentes cayendo a la vez notifican ambos; las claves urgentes de peers borrados se recogen tras 3 sondeos seguidos sin verlos (a prueba de dumps parciales); un peer que desaparece del dump al caer conserva su aviso urgente.

## [2.45.0] - 2026-10-19

### Added

- **Actualizaciones de firmware a tu manera (#1414)**: cada unidad elige su método — owut (ASU), imagen por URL o **subida local** de una imagen construida fuera (el server la guarda, calcula el sha256 y la flashea verificada). El flujo owut gana pasos explícitos: *check* para revisar qué cambiaría, *download* para construir y bajar la imagen al router sin flashear, e *install* para flashear la descargada; el "Actualizar ahora" de siempre sigue ahí para quien quiere todo en uno.
- **Copia de configuración en el server, no en el olvido (#1414)**: antes el backup de `sysupgrade -b` se quedaba en el `/tmp` del router y moría con el reinicio. Ahora el agente (3.0.18) lo sube al server antes de flashear: se conservan las 5 últimas por unidad y se descargan desde la propia tarjeta de firmware.
- **Push en tu idioma, por suscriptor (#1334)**: cada suscripción de push recuerda el idioma en que estaba la interfaz al darse de alta y la notificación se compone en ese idioma. Y las suscripciones tienen dueño: dar de baja solo borra la tuya.
- **Emparejamiento de agentes con criterio físico (#1334)**: cuando varios APs puente idénticos comparten hostname, la MAC de bridge decide (es la identidad física); un hostname ambiguo ya no inventa una asociación, y la MAC aprendida en un sondeo se usa en caliente sin esperar a un reinicio.

### Changed

- **Los niveles de alerta son política de notificación, no de visibilidad (#1413)**: antes, poner una categoría en "Solo urgentes" hacía desaparecer lo demás del registro. Ahora todo se guarda siempre en el log y en el feed; el nivel solo decide qué notifica. Para ocultar categorías visualmente están los filtros del feed.
- **Alerta de firmware: un episodio por unidad (#1411, #1412)**: la alerta de "firmware desactualizado" deja de re-dispararse cada 5 minutos: se abre una vez por unidad, se actualiza si cambia la versión o el objetivo, y se resuelve sola cuando coinciden. La comparación ahora entiende versiones (25.12.6 > 25.12.5) y un objetivo **más viejo** que lo instalado alerta aparte como posible downgrade, no como "hay actualización".
- **Manual de firmware a la par de la página (#1415)**: documentados el botón de refrescar, el de detectar imagen, el `>_ check` de owut y dónde vive de verdad la copia de configuración.

### Fixed

- **Topología: todos los switches, no solo tres (#1422)** y **clientes de unidades en el borde hacia dentro (#1416)**: el mapa ya no descarta los switches gestionados a partir del cuarto (se reparten en la tangente del hueco libre) y las unidades pegadas a un lateral abanican sus clientes hacia el centro del lienzo en vez de fuera.
- **SSID impostor: tu propia flota ya no se denuncia sola (#1402)**: una unidad cuyo agente no reporta sus BSSIDs propios se reconoce ahora por su MAC de flota y las de sus radios derivadas.

## [2.44.0] - 2026-10-18

### Added

- **Domar la regla de SSID impostor (#1400, #1401)**: una regla que da falsos positivos es peor que ninguna. Desde la fila de la alerta, el botón del escudo **aprueba el BSSID** como propio (se resuelve al momento, queda en una lista persistida y no vuelve a saltar; revocable desde la misma lista). Y en los ajustes de alertas hay un **interruptor global** de la regla entera: al apagarla se resuelven también las alertas de impostor activas. Pensado para redes con APs de terceros que saltaban en cadena.
- **La vista de rack sale de Labs (#1407, #1408)**: toggle propio siempre visible en Ajustes → Servicios (sigue desactivado por defecto), el item del nav pierde el badge LABS y ya no exige Labs activo, y la copy suelta el "no usar en producción".

### Fixed

- **Cadenas que se pintaban como clave cruda (#1408)**: el selector de unidad de uplink del rack y su toast (`uplinkUnit`, `uplinkUnitNone`, `uplinkUnitSet`), el aria-label de cerrar en Itinerancia (`common.close`) y el aviso ámbar del diálogo de confirmación owut cuando la imagen viene del repositorio del fabricante (`owutConfirmVendor`). Auditoría completa de claves `t()` literales contra los locales (con plurales): 0 ausentes.

### Changed

- Landing pública (#1403, #1404, #1405, #1406): las tarjetas de /features se pliegan en filas compactas con frase de gancho (el detalle se despliega al clic), la sección de instalar va a ancho completo con columnas internas, las capturas EN muestran la app en inglés de verdad y el dataset del demo se anuncia como 65 dispositivos (era lo que dice el test, no 67). Sin cambios en el binario.

## [2.43.0] - 2026-10-14

### Added

- **Alertas de seguridad WiFi desde los scans que ya existían (#1358, #1359, #1393, #1394)**: dos detectores nuevos sin nada que instalar ni configurar. El de **SSID impostor** avisa urgente cuando un BSSID que no es de la flota anuncia un SSID que sí lo es (firma clásica de evil twin); confirma con dos scans reales separados 20 min para no levantar falsos positivos, y se auto-resuelve cuando desaparece. El de **SSID vecino nuevo** avisa (info) cuando un nombre de red nunca visto aguanta 4 h cerca: un router nuevo enchufado, un IoT en modo pairing, un hotspot fijo; los vecinos de siempre se siembran como conocidos la primera vez para no inundar, y cada SSID avisa una sola vez.
- **Alerta cuando un cliente se ve por primera vez (#1323, #1397)**: el hueco que dejaba "dispositivo desconocido" (que solo cubre clientes sin nombre): un equipo con reserva DHCP o nombre estático entraba en la lista sin ruido. Ahora cualquier MAC que entra al registro por primera vez con nombre genera su alerta (clients, urgente, push), una sola vez por MAC; la siembra del primer arranque no avisa de los ya presentes.
- **Los eventos resueltos se conservan en el registro (#1349, #1396)**: al resolverse una alerta (desactualizado → actualizado, SNMP fallando → recuperado), el evento original ya no desaparece del log: queda marcado con su fecha de cierre y la pestaña Resueltas lo lista. El evento de cierre referencia los que resuelve y, al expandirlo, muestra el desplegable con ellos. Una reincidencia reabre el mismo episodio sin heredar el leído.
- **Arrastrar un switch o AP mueve también a sus cableados (#1377, #1390)**: en el mapa de topología, los clientes cableados siguen a su padre al arrastrarlo, igual que los CTs siguen a su hipervisor. Las posiciones guardadas llevan ahora marca de tiempo: un hijo reubicado a mano después que el padre conserva su sitio hasta la próxima vez que muevas el padre.
- **lldpd configurado en puertos físicos al instalar el agente (#1369, #1392)**: en OpenWrt (qualcommax/nss-dp verificado, DSA probable), un lldpd escuchando en el bridge no ve vecinos nunca y nadie avisa. El instalador lo deja escuchando en `lan*,wan` (idempotente, nunca instala paquetes por sí solo) y, si detecta el caso, el agente lo reporta y la ficha del router muestra el aviso con el comando exacto para arreglarlo.
- **Tabla de enlaces con columna de ping y leyenda a lo ancho (#1387)**: la leyenda del mapa ocupa una fila completa con muestras de enlaces en tres columnas, la tabla de enlaces lista también los uplinks de switches gestionados con su latencia sondeada, y los cables de hipervisores muestran la velocidad medida por su padre.
- **Retirar agentes de la flota desde la UI (#1385)**: un agente sin pulso (equipo apagado o retirado) ya no ofrece actualización (imposible sin pulso) y su fila se marca en rojo con la acción Retirar, que revoca su token y lo saca de la lista con confirmación en app.

### Fixed

- **Topología: evidencia LLDP endurecida (#1371, #1376, #1379, #1381, #1372, #1398)**: parser compatible con el JSON keyed-array de lldpd 1.0.x (sin él, cero vecinos en OpenWrt 25.x); los uplinks se anclan a la verdad del puerto raíz y los nodos fantasma del switch gestionado se absorben en vez de duplicarse; los CTs de hipervisor ya no salen duplicados; las velocidades medidas cruzan a los uplinks con evidencia LLDP; y cuando varios candidatos de flota llegan por el mismo puerto raíz (switch que inunda la multicast reservada, no 802.1AB), el candidato se corrobora por FDB en vez de ganar por orden de scan.
- **Tooltip WAN solo en el gateway (#1386)**: las bocas `wan` de routers no-gateway mostraban la IP pública y DNS del gateway sobre un enlace local; ahora solo la unidad principal muestra esa información.
- **Tabla 802.11r de Itinerancia sin columna MAC (#1391, #1395)**: un tag JSON duplicado (resto de un renombrado) hacía que el BSSID nunca se serializara y la columna salía siempre "-".
- **Scans de vecinos por interfaz con su propio timeout (#1388)** y **servir la arquitectura de agente correcta o fallar en voz alta (#1367)**.

### Changed

- **Agente embebido 3.0.17** (#1375, #1389): parser de ping sin redondeo a entero (pings LAN sub-milisegundo ya no salen como 0 ms), sonda LLDP con detección de binding bridge-only y scan de vecinos por interfaz. Los agentes se actualizan solos desde el servidor al detectar la diferencia de versión.
- Documentación: repaso de cobertura de la web y README más ligero (#1365).

## [2.42.0] - 2026-10-11

### Added

- **Aviso opt-in cuando un cliente se desconecta (#1354, #1355)**: check "Avisar si se desconecta" en el editor del dispositivo. Al confirmarse la caída (tres ciclos seguidos offline, sin avisos por flapping corto ni por el arranque del server) entra una alerta urgente con push, y al volver la entrada se retira sola del feed, como la de agente caído.
- **Desconexión de túneles WireGuard en el registro (#1348, #1361)**: el panel ya registraba la conexión de un peer; ahora también su desconexión, con la duración de la sesión. Solo en sondeos correctos: un fallo de lectura nunca marca desconexiones espurias.
- **Badge de categoría por fila en el registro de actividad (#1357, #1362)**: las filas se tiñen por severidad y la categoría solo existía en los chips de filtro; el azul de info coincide con el de Internet y confundía la categoría de un evento. Cada fila muestra ahora su categoría con icono y etiqueta.
- **Evidencia real en los enlaces de topología y switches hoja inferidos (#1325, #1356)**: cada enlace de unidad de flota declara su procedencia (LLDP, FDB, device o manual) en la label; antes el front la deducía con un heurístico del router y un enlace resuelto por FDB podía etiquetarse "LLDP". Los switches no gestionados colgados de un puerto de un switch gestionado con dos o más clientes cableados aparecen como nodos inferidos colgando del switch. Las hover cards de puertos de switch colapsan la línea duplicada cuando ambas vías nombran al mismo vecino.
- **Política de seguridad** (`SECURITY.md`, canal privado de reporte) y **Dependabot mensual** para Go y npm (#1350, #1351).

### Changed

- **Tabla de clientes más aireada (#1360, #1363)**: la columna de dispositivo cede peso (3.4 -> 2.8fr) a las de fecha, que suben a 1.0fr con nowrap y cabeceras españolas más cortas ("Primera vez" / "Última vez"); dejan de partir el texto en dos líneas. Recordatorio: el selector de columnas permite ocultar cualquiera y el espacio se reparte entre las visibles.
- Dependencias: `gonzalop/mq` al tag oficial v0.9.12 (#1352) y 31 actualizaciones npm minor+patch agrupadas (#1353), ambas vía Dependabot.

## [2.41.0] - 2026-10-09

### Added

- **Iconos dedicados para aire acondicionado, caldera y placas SBC (#1340, #1345, discusión #1337)**: tres tipos nuevos (`clima`, `caldera`, `placa`) con sus glifos Lucide (AirVent, Heater, CircuitBoard), estrictamente aditivo: los tokens que ya pertenecían a otra regla se quedan donde estaban, así que ningún dispositivo existente cambia de tipo ni de icono. Los tres glifos entran también en el picker manual (mapa del front y allowlist del server en lockstep).
- **URL local para instalaciones desatendidas de agentes (#1335, #1336)**: nueva variable `NETPULSE_AGENT_URL` que sustituye al dominio público en la URL con la que cada agente conecta (línea de instalación, reinstall, re-emit y auto-reinstall) cuando el server vive detrás de un reverse proxy. Cadena de resolución: AGENT_URL > PUBLIC_URL > host de la petición.
- **Integración del trabajo de borky (#1332, #1333)**: el agente lee las reservas DHCP de `/etc/config/dhcp` y los clientes con fixed-address ganan su nombre end-to-end; los host records de mDNS completan la mitad discovery de #338; y el matching de fabricantes se afina (OUIs de videovigilancia a `camara`, purificadores y humidificadores Xiaomi por nombre, tokens cortos con matching whole-word: "gree" ya no traga "greenwave" ni "wiz" casa WIZnet). Agente embebido 3.0.15.

### Fixed

- **Bucle de topología de flota de la 2.40.0 (#1279, #1342)**: la identidad sintetizada desde las descripciones de puerto locales de los switches Omada casaba routers de flota por nombre y LLDP-first fijaba padres falsos: unidades conectadas en bucle y gateway sin hijos. Esa identidad ahora solo etiqueta; cualquier ciclo residual degrada a la evidencia device/FDB, y las labels de los enlaces semánticos se colocan en el punto medio del enlace (antes se amontonaban en la esquina superior izquierda).
- **El ciclo de vida del cliente ya no pierde datos (#1315, #1343)**: una MAC nunca se trata como nombre (tampoco la de una MAC enlazada: el merge promovía la MAC de la alias al canónico, y las filas contaminadas de `device_seen` se curan al leer, sin migración de datos), y el último tipo inferido sobrevive a la expiración del lease en dispositivos Auto (los overrides manuales siguen mandando, y los fantasmas conservan su icono).
- **El rail del tablet tiene botón (#1318, #1344)**: el pie del rail (breakpoint md) estrena el toggle expandir/plegar y el estado colapsado funciona desde md, así que el rail en vertical retrato se comporta como el del portátil. La barra móvil no cambia.
- **Botón Editar del detalle arriba (#1341, #1346)**: en escritorio ancla arriba a la derecha del panel, alineado con la primera fila de detalle (MAC / concesión / primera vez vista); en móvil sigue en su fila al pie.

## [2.40.0] - 2026-10-08

### Added

- **La topología obedece a lo que los equipos se anuncian por cable (#1279, #1324)**: LLDP manda sobre la inferencia FDB al decidir dónde cuelga cada unidad de la flota, con regla de puerto raíz (el vecino que vive en el puerto donde la unidad aprende la MAC bridge del gateway). Los switches TP-Link Omada, que publican una tabla LLDP remota capada, aportan ahora la identidad del vecino desde su tabla de puertos local (las descripciones que el admin les puso). Los switches de la flota estrenan etiqueta en el mapa: se calculaba y no se pintaba.
- **Tus etiquetas manuales mueven routers, APs y switches de verdad (#1321, #1326)**: un etiquetado cuya MAC es la bridge de una unidad de flota fija su uplink por encima de toda inferencia (manual > LLDP > device > FDB > gateway), en los tres formatos de destino: MAC del padre, id de router o `router:puerto` (este último fija también la boca). Los enlaces de uplink llevan la velocidad real negociada (EthPort del padre) y el mapa y la tabla muestran "padre · puerto" en vez de un genérico "1G".
- **Iconos dedicados para cámaras CCTV, aspiradores y videoporteros (#1327, #1328, #1329, #1330)**: las cámaras pintan el glifo CCTV (y su regla va antes que la de TV: "cctv-salon" ya no cae en TV), los robots aspiradores salen del cubo IoT genérico con tipo propio (`aspirador`), y los timbres con cámara tienen el suyo (`videoportero`) en vez de mezclarse con las cámaras. Los tres glifos también son seleccionables en el picker manual de iconos al editar un cliente, y el botón Editar del detalle flotan 20 px separado de la esquina del panel.

## [2.39.1] - 2026-10-07

### Added

- **Campaña: vamos a por las 100 estrellas**: el banner de anuncios estrena botón prominente (debajo del texto, fondo acento, fuente mayor) y barra de progreso de campaña (85/100 al publicar). El aviso pide una estrella en GitHub y difundir en comunidades (r/selfhosted, r/foss, r/openwrt, foros de OpenWrt, XDA Developers). Si lo descartaste antes, vuelve a aparecer con el nuevo enfoque.

## [2.39.0] - 2026-10-07

### Added

- **Re-emitir connection strings a la flota (#1294)**: tras activar HTTPS o cambiar su puerto/CA, un botón en Ajustes > HTTPS reescribe `/etc/netpulse-agent.env` (URL del server, CA raíz, pin SPKI) en todos los agentes nativos alcanzables por SSH y los reinicia, rotando sus tokens de forma atómica. El despliegue de HTTPS pasa a ser: activar → confirmar → re-emitir.
- **Barra de navegación móvil deslizable (#1312/#1314)**: todas las secciones visibles en una fila horizontal que auto-centra la activa; la hoja "Más" desaparece.

### Fixed

- **"Canales actuales" decía sin datos con el gateway (#1308)**: el survey excluía al gateway por una guarda heredada de la antigua pestaña de itinerancia; desde que la lente vive en Canales es un AP más y su agente aporta survey como los demás.
- **MACs de radios de la flota en Clientes (#1307)**: el purge de #1290 no cubría los BSSID por radio; ahora se purgan del registro y se filtran de las listas finales (una fuente viva los re-emitía cada ciclo).
- **Detalle de cliente reorganizado (#1305)**: las MACs enlazadas quedan bajo la MAC canónica, el hostname debajo, y First/Last Seen juntos verticalmente.
- **Redes detectadas (#1304)**: SSID como primera columna, desempate por señal descendente en los ordenados por SSID/canal y filtro persistente de señal mínima (≥ -70/-80/-90 dBm).
- **Overscroll del menú en tablets (#1302)**: el scroll táctil sobre el sidebar ya no salta al contenido principal.
- **HTTPS en puertos ≤ 1024 sin root (#1306/#1311)**: la unidad systemd distribuida concede `CAP_NET_BIND_SERVICE` al servicio.
- **Filtro de señal de Clientes mostraba la clave i18n cruda**: las claves vivían mal ubicadas bajo `devices.detail`.

## [2.38.0] - 2026-10-07

### Added

- **La lente "Canales actuales" sigue al selector superior (#1300)**: su título y selector internos desaparecen; la banda se elige desde la barra de arriba (2.4/5 GHz) y el survey la sigue.
- **Tabla de clientes (#1300, #1298)**: ordenar por banda o SSID desempata por señal descendente (los vecinos fuertes agrupados arriba), nuevo filtro de señal mínima (≥ -70/-80/-90 dBm) para ocultar el ruido de vecinos débiles, y las MACs enlazadas (#1151) son buscables y visibles en el detalle del cliente.

### Fixed

- **Restaurada la banda sticky (#1300)**: el merge de #1286 solo llevó la mitad de i18n del cambio - la banda volvía a saltar al cambiar de unidad.
- **CI (#1271)**: el snapshot de main se compila en cada push (sin filtro de paths): el updater rolling ya no aplica snapshots viejos en pushes solo-Go.

## [2.37.0] - 2026-10-07

### Added

- **Sello de build con versión** (#1275): el menú muestra `versión · build <hash>`, con badges de navegación en Flota (agentes pendientes de actualizar + unidades con problema) y Clientes (conectados sin identificar), y el sidebar hace scroll en pantallas cortas (portrait).
- **Banda sticky y lentes con nombre (#1283, parcial)**: la banda elegida se mantiene al cambiar de unidad, y el selector dice "Análisis / Canales actuales" en vez del críptico "24 h / Ahora".
- **Latencia WAN real en OpenWrt (#1287, agente 3.0.14)**: el parser del ping solo entendía el formato GNU de 4 números; busybox imprime 3 - en OpenWrt la latencia era siempre "—".

### Fixed

- **SNMP: puertos 2.5 GE mostrados como "2 Gbps" (#1284)**: la división entera truncaba el decimal.
- **Selector de Canales sin unidades sin WiFi (#1285)**: los switches OpenWrt cable-only se ofrecían como fuente de análisis.
- **HTTPS: el puerto pedido se aplica antes del enable (#1288)**: activar HTTPS con puerto nuevo intentaba siempre el bind en :443 y fallaba en no-root.
- **Clientes: los borrados se quedan borrados (#1290/#1292)**: el borrado escribe una lápida que filtra el registro Y la lista final (una estación stale del AP re-emitía la MAC en cada ciclo); las MACs base y bridge de la flota se purgan del registro; las IPs no-parseables se descartan.
- **Borrar router limpia el stub (#1291)**: revoca el token del agente, olvida el registro y purga su estado y MAC aprendida. Re-añadir el router exige re-emparejar el agente.

## [2.36.0] - 2026-10-06

### Added

- **La lente "Ahora" funciona en flotas solo-agente (#1270, agente 3.0.13)**: el survey de ocupación iba por SSH y las unidades sin SSH (solo agente) no lo ejecutaban jamás - la lente nacía vacía. Ahora el propio agente ejecuta `iw dev <iface> survey dump` en su sondeo completo (throttle de 5 minutos, forzado por el botón Actualizar) y empuja el texto crudo; el servidor lo cachea 15 minutos y la lente lo fusiona reutilizando el parser existente. Las unidades con SSH siguen igual.

## [2.35.0] - 2026-10-06

### Added

- **Análisis de canales rehecho (#1214)**: espectro estilo LuCI con techo plano y falda curvada, eje dBm adaptativo con rejillas reales (múltiplos de 10 dentro del rango de la vista), colores estables por SSID para todas las redes (propias incluidas), sombreado de la red bajo el cursor con hit-test que respeta campanas anidadas, etiquetas en el pico y en la banda del suelo para todas, franja de ocupación con solapamiento real de anchos y tonos relativos a la vista, y orden persistente de columnas en Redes detectadas (#1267).
- **Botón "Escanear ahora" (#1227) y fallback de 30 días (#1243)**: pensado para flotas con `NETPULSE_SCAN_INTERVAL=0`; si la ventana de 24 h está vacía se usan los últimos scans conocidos y se indica la fecha.
- **Sugerencias de canal conservadoras (#1225)**: solo se propone cambiar con ganancia clara (margen ≥30 %, con excepción DFS); en caso contrario, "mantén tu canal".
- **Lente "Ahora" en Canales (#1229)**: el survey en vivo se pliega dentro de Canales y desaparece de Itinerancia.
- **Sello de build en el menú lateral (#1250)**: el hash del commit en ejecución, para diagnosticar cachés y service workers de un vistazo.
- **SNMP (#1266)**: nombre completo del dispositivo y temperatura de chasis en MikroTik SwOS.
- **Telemetría de radio (#1213/#1216, agente 3.0.11)**: ruido y BSSID por radio en el detalle de unidad.
- **Diálogo de actualización centrado en las novedades (#1223)**.

### Fixed

- **El service worker servía el app shell viejo indefinidamente (#1249)**: las navegaciones van red-primero (precache solo como fallback offline); un reload normal basta para actualizar.
- **El espectro dibujaba todas las redes pegadas al techo (#1251)**: el clamp del pico usaba `Math.max` en vez de `Math.min`; con un entorno a -85..-97 todo se aplastaba arriba y solo sobrevivía una etiqueta.
- **Franja de ocupación (#1255/#1265)**: la potencia se reparte por los slots que cubre el ancho de cada red (antes solo el canal sintonizado) y la escala es relativa a la vista; una banda sin vecinas se pinta en verde calmado con su nota.
- **Clientes (#1210/#1212)**: export CSV, borrado solo-offline con confirmación y chip OFFLINE; los BSSID de la propia flota dejan de aparecer como clientes. Reportado por @crowedavid.
- **Latencia WAN honesta (#1211)**: objetivo configurable en el reinstalador (`NETPULSE_WAN_TARGET`/`GW_TARGET`) y "—" cuando no hay dato. Reportado por @crowedavid.
- **Updater y supervisor**: normalización del SHA corto antes de comparar (falso `updateAvailable` en rolling, #1261); guard del agente embebido contra versiones inyectadas (#1262); el supervisor no rearma SSH de slugs ausentes de la tabla (#1260).
- **HTTPS (#1226)**: una instalación anterior a #978 conserva el puerto donde se configuró.
- Varios: survey de Roaming solo con APs y título "Canales actuales" (#1217), fallo de copia de tokens visible (#1220), dependencias Go al día (`gonzalop/mq` con el fix de backoff, #1235).

## [2.34.0] - 2026-10-05

### Added

- **Flujos guiados de integraciones en la Ayuda (#1184)**: MQTT y Home Assistant, ntfy, Telegram y el servidor MCP se explican ahora con un recorrido paso a paso dentro de la app, en castellano y en inglés (#1196, #1198).

### Fixed

- **La tarjeta "Actualizar NetPulse" era inutilizable en pantallas cortas (#1197)**: el diálogo apilaba changelog, requisitos, aviso de tiempo sin servicio y botones de acción en una altura fija sin scroll; ahora se ajusta al viewport en todos los tamaños y el cuerpo es el contenedor de scroll (#1199).
- **Nombres de interfaz en OpenWrt (#1200)**: los netdev 25.12+ del BPI-R4 (sfp-lan, sfp-wan) se mostraban como "sfp-LAN " y "SFP -wan", y la boca "lan" a secas del UniFi 6 Lite dejaba el panel de puertos vacío (0 de 0); un etiquetado único conserva el formato clásico (LAN 1, WAN, ETH 0, SFP 0) y muestra el nombre real del resto (agente 3.0.10) (#1201). Reportado por @pl-komuch, con capturas que dejaron el diagnóstico trivia.

## [2.33.0] - 2026-10-04

### Added

- **Retención indefinida de clientes (#1145)**: los equipos descubiertos ya no desaparecen de la lista al caducar su lease o limpiarse la tabla ARP; permanecen como offline con su último nombre, IP y última vez vistos. Reportado por @crowedavid (#1172).
- **Un cliente, varias MAC (#1151)**: los dispositivos que usan una MAC distinta por red (un reloj, un portátil) se enlazan en una sola fila. Reportado por @crowedavid (#1174).
- **Borrar cliente**: nueva acción en la hoja de edición, con confirmación; un cliente borrado solo reaparece si se le vuelve a ver en la red.
- **Pausa de unidades de flota (#1085)**: pausa una unidad sin borrarla: deja de sondearse, no alerta y se distingue con su insignia.
- **Topología y rack**: los uplinks salen del FDB del switch gestionado (adiós a la estrella plana y a los cables inventados); nueva **designación de unidad central** para el auto-cableado, que se sincroniza solo al cambiar el cableado físico; los montajes muestran los nombres reales de la flota y los equipos no identificados ya no se ofrecen como candidatos. Diseñado con la comunidad en las discussions #1108 y #1109.
- **Latencia real (#1148)**: la tarjeta de latencia del gateway muestra la serie de 24 h medida (antes: un 0 ms falso con gráfica de demo). Reportado por @crowedavid.
- **Documentación (#1152)**: landing y READMEs al día (análisis de canales, MCP, rack).

### Fixed

- **MQTT (#1153, #1158, #1162)**: el publisher usa gonzalop/mq v0.9.11 (adiós a la tormenta de reconexiones que congelaba Home Assistant durante horas), espera el apagado del publisher viejo al reconfigurar en caliente y protege su estado interno con mutex.
- **Puertos y LLDP (#1149, #1150)**: los tooltips de los puertos ya no recortan IP/MAC/detalle y muestran la información del vecino LLDP.
- **Canales (#1147, parcial)**: el desplegable solo ofrece APs (quedan el scan ad hoc y las sugerencias conservadoras).
- **Firmware upgrades (#1146)**: fuera de Labs, con su toggle propio de visibilidad.
- **Seguridad y cumplimiento (#1167 a #1173)**: THIRD_PARTY.md con las licencias de dependencias incluido en los archivos de release, bump de golang.org/x/crypto (2 CVEs SSH) y otras dependencias, fixes de carreras en el sondeo RTL y en los tests.

Gracias a @crowedavid: la retención de clientes, el enlazado de MACs, el LLDP y la latencia de esta release empezaron con sus reportes (los squash de #1172 y #1174 salieron sin el crédito del commit; queda registrado aquí).

## [2.32.0] - 2026-10-03

### Added

- **Servidor MCP integrado (labs)**: servidor MCP de solo lectura en `/mcp`: estado de flota, dispositivos, alertas y topología consultables por un asistente IA por HTTP con token de API. Solo en Labs, apagado por defecto, con rate-limit y auditoría.
- **Topología LLDP-MIB en switches SNMP**: los switches gestionados por SNMP ya usan LLDP-MIB para el descubrimiento de topología: enlaces reales en hardware que nunca expuso un bridge OpenWrt. Esta funcionalidad existe gracias a @crowedavid: literalmente, sin él y su hardware esto no habría sido posible.
- **Rack canvas (vista previa experimental, labs)**: una vista física del mueble de 19" con routers, switches y servidores, y detección del cableado desde el FDB (uplinks entre routers incluidos). Vista previa muy temprana: desactivada por defecto (Ajustes → Labs), aún en pleno desarrollo.
- **Actualizaciones de firmware (#1121)**: lista solo dispositivos con OpenWrt vanilla, con nota explicativa, y sale de labs.

### Fixed

- Alertas: la opción "solo no leídas" ahora persiste (#1122) y se olvida la marca de leída al resolverse una alerta (#1133).
- Speedtest: botón adhoc y detección de estado "testing" restaurados (#1132).
- Roaming: el filtro de cliente de los eventos coincide con la vista de detalle y los filtros son multiselección (#1139).
- Interfaz: los marcadores AdGuard y AP ya no se muestran donde no aplican (#1141).
- SNMP: las interfaces virtuales se agrupan en vez de ocultarse (#1142, cierra #1125) y se ignoran ifAlias de solo espacios (#1077).
- Resumen: first/last seen aplicado al snapshot SSE de dispositivos (#1111).
- Diálogo de actualización con tamaño y fondo de estilo Pulse (#1116).

## [2.31.1] - 2026-10-03

### Fixed

- **Alertas que reaparecen leídas tras un reinicio (#1094)**: una alerta ya leída en una sesión anterior (p. ej. "Agent outdated") se mostraba leída al re-emitirse justo tras arrancar el server; ahora un episodio nuevo tras reinicio vuelve a no-leída (los refreshes de un episodio en curso, como port flapping, conservan su estado).
- **"First seen"/"Last seen" siempre con guion (#1095)**: la marca de visto solo se escribía desde el resumen; la lista de dispositivos que consume la UI ahora también la persiste (write-through).
- **Eventos de roaming desordenados dentro del mismo segundo (#1097)**: los logs de OpenWrt no llevan millis; el desempate ahora usa el orden de inserción (id), que reproduce el orden del log. Nuevos filtros por cliente y por AP en la vista de eventos.
- **Tarjeta "Edit client" (#1096)**: Guardar/Cancelar junto a los campos que editan (nombre, tipo, icono) y título renombrado de "dispositivo" a "cliente".
- **Tooltips en los botones web/SSH de la unidad (#1098)**: muestran la URL y el comando exactos antes de pulsar.
- **Agente 3.0.8**: una unidad sin clientes asociados en ese momento descartaba toda su sección wireless (radios, scans, BSSIDs propios); radios o BSSIDs propios ya bastan para reportarla.

## [2.31.0] - 2026-10-03

### Added

- **Análisis de canales: de labs a primera clase (#1070, #1076, #1079, #1080, #1082, #1084)** - la página "Canales" es ahora un analizador de espectro WiFi completo y de solo lectura (nunca escribe en los routers): cascada por radio con campanas sobre un eje de frecuencia real, zonas DFS sombreadas con leyenda, franja continua de ocupación, tira de puntuación de TODOS los canales (13 en 2.4 GHz, todos los bloques a su ancho en 5 GHz, DFS etiquetados) agrupada por congestión, tabla ordenable con aislamiento cruzado en el gráfico y selector de flota sin unidades sin WiFi. Sin insignia de labs ni toggle.
- **Motor de congestión inteligente (#1080, #1082)**: las redes propias nunca congestian un canal (detección por prefijo MAC, transitividad de SSID, datos dawn/usteer y los nuevos BSSIDs propios del agente); las vecinas se ponderan en dominio de potencia (un AP a -50 dBm pesa ~3000x uno a -85); el veredicto de congestión del canal actual es absoluto (umbrales sobre el score), no relativo al resto de la banda. Solo sugiere: recomienda canal y estima la reducción de ruido; aplicarlo sigue en manos del usuario.
- **Agente 3.0.7 (#1087)**: reporta sus propios BSSIDs (`iw dev`, cubre MACs aleatorizadas y guests fuera de dawn/usteer) y lee el ancho de canal anunciado (HT/VHT operation) de cada vecina, persistido en `wifi_scans.width_mhz`; el espectro dibuja cada red a su ancho real en vez de los 20 MHz estimados.

### Fixed

- La notificación push de "Agent outdated" llevaba la hora estática 16:00:00 (epoch en la zona del servidor) al dispararse tras un reinicio: la rama de inserción de `EmitOrUpdate` notificaba sin el default de timestamp (#1074).
- El análisis de canales mostraba "este equipo no reporta radios WiFi" cuando el payload del agente estaba momentáneamente fuera de la ventana de frescura; ahora cae al último payload conocido para esa vista de solo lectura (#1080).
- La tarjeta de resumen proponía un bloque DFS como "mejor canal" al empatar a 100 en la normalización; ahora promociona siempre el canal que recomienda el motor (#1082).
- El título del documento ("Tu red, de un vistazo") era español fijo en index.html; ahora sigue el idioma de la interfaz.

### Community

- Abiertas las GitHub Discussions del proyecto: sugerencias, preguntas y votos de ideas en https://github.com/gnacho/netpulse/discussions

## [2.30.0] - 2026-10-02

### Added

- **Soporte RouterOS (MikroTik) de primera clase (#969, gracias @samex)**: nuevo tipo de router en la flota, sondeado desde el servidor por la API REST nativa de RouterOS 7+ (vitals reales: CPU/RAM/uptime, métricas WAN, comprobación de actualizaciones), con cliente del API binario (8728) escrito a mano para instalaciones con `www` cerrado: cero dependencias nuevas, login moderno y solo lectura. Contraseña solo en el servidor (`json:"-"`), TLS autofirmado opt-in, y agente `routeros-pusher` opcional.
- **M-Lab NDT como proveedor de speedtest por defecto (#1037, idea de @crowedavid)**: red de medición neutra y sin ánimo de lucro, con política de datos abierta: mejor privacidad que Ookla o Cloudflare. Las instalaciones con proveedor guardado lo conservan. Nuevo modo de planificación "auto" que ejecuta el test a la hora de menos tráfico según el histórico propio de la red (#1066).
- **Anclaje de uplinks de flota por evidencia FDB (#1047, #1051, #1060)**: cada unidad cuelga de su padre real (el switch donde su MAC bridge se aprendió, con etiqueta de puerto); si el puerto tiene un círculo de switch (inferido o gestionado), el uplink sale del círculo: gateway → (switch) → AP. Ya no depende de que las unidades aparezcan como devices.
- **Equipo aguas arriba del gateway bajo el nodo Internet (#1042)**: cuando la IP de un cliente coincide con la puerta de enlace WAN (módem/ONT del ISP), se dibuja colgando de la nube, junto a la línea WAN, en vez de como cliente LAN.
- **Granularidad horaria y diaria en Informes (#1032, #1033)**: el selector ofrece Horario (buckets por hora) y Diario; el endpoint conserva semanal/mensual para API/CSV.
- **Retención del registro de alertas y "Vaciar registro" (#1034)**: "Marcar todo como leído" ya no borra del log (solo del read-set); vaciar es una acción aparte, con confirmación, y `alerts.retentionDays` (default 30, poda horaria y de arranque sin reinicio).

### Fixed

- El feed de roaming mostraba solo Disconnect en APs con wpad-mbedtls (OpenWrt 25.12.x), que no emite AP-STA-* (#1038).
- Pantalla en blanco al cambiar el rango de Informes (#1029).
- La tarjeta de edición de flota guardaba y cerraba al elegir el tipo; ahora hay etiquetas visibles, firmware target solo para OpenWrt/GL.iNet y sondeo SNMP disponible en el alta (#1026).
- La tabla de enlaces siempre nombraba al gateway como padre de los uplinks aunque el mapa los dibujara desde un círculo de switch (#1063).
- Literales en español filtrándose a UIs en inglés en las tarjetas de puertos; los pares inferidos llevan icono de red (#1039, #1040).
- El matching LLDP exigía igualdad exacta de nombre: "sw1" (chasis) no casaba con "sw1.lan" (flota) y el uplink caía al gateway (#1041).
- La integración Proxmox duplicaba un switch inferido entre el switch gestionado y los hosts; el inventario PVE (ground truth) lo absorbe (#1053).
- La segunda instancia Proxmox con id vacío o duplicado pisaba la primera en silencio; el diálogo lo rechaza (#1057).
- Previsualizaciones al pasar el cursor mientras se edita el layout de topología (#1045), tooltips que saltaban solos al abrir diálogos y marco de foco en la (x) (#1064, #1068), anillo de foco también al hover (#1069), y los diálogos de config cierran al guardar (#1065).
- El historial de tráfico de un router desbordaba la tarjeta con muchos puertos: selector en desplegable con filtro All/Active/Inactive (#1035).

### Changed

- Las alertas se componen en inglés nativo y se traducen al idioma del cliente (#1014); las notas de release se muestran en el idioma del cliente (#1011).
- Terminología consolidada: flota/unidad y clientes (#1025, #1027), botón "Detectar" de Proxmox recuperado (#967).
- Actualización completa de dependencias (#1020 tramos 1 y 2, #1022, #1028).

Gracias a @crowedavid por los reportes que formaron la mayor parte de esta release, a @samex por la integración RouterOS, y a @gnulan, @borky y todos los que reportan y discuten ideas.

## [2.28.43] - 2026-10-01

### Added

- **Hub de Servicios e Integraciones en Ajustes (#964, #968, #977, #996)**: AdGuard, WireGuard y OpenVPN como servicios de red y MQTT y Proxmox como integraciones, todos con toggles de activación en el servidor (efecto inmediato, sin reinicio) e icono de configuración que abre diálogos grandes. ntfy y Telegram viven en Notificaciones. Detección de AdGuard (sondea gateway y flota, #964) y descubrimiento de Proxmox en la subred en dos fases (TCP masivo y confirmación TLS en serie, porque pveproxy limita las conexiones simultáneas por IP, #967).
- **Puerto HTTPS configurable (#978)**: se cambia en caliente sin reiniciar, con rollback si el bind falla; por defecto 443 (`NETPULSE_TLS_PORT` sigue teniendo prioridad).
- **Proveedor del test de velocidad configurable (#976, #1001)**: Ookla (por defecto), Cloudflare, LibreSpeed o un endpoint personalizado con su propia URL; las opciones del test periódico se editan en su diálogo (#997).
- **Clientes: filtros de flota y conexión como desplegables multi-selección (#970, #989)** con el mismo estilo que el filtro de tipo, selector de columnas visibles de la tabla (#958, la de nombre siempre visible y el espacio liberado se reparte a partes iguales) y banda 6 GHz solo cuando la red la tiene (#991).
- **Selector de idioma de las notificaciones y consolidación de canales (#977, #998)**: push integrado en la tarjeta de notificaciones visuales y bloqueado sin contexto seguro (HTTPS), con el motivo visible al pasar por encima del check.

### Changed

- **Resumen rediseñado (#965, #979, #982, #983, #992)**: hero compacto a dos mitades (saludo con latencia y clientes / anillo de salud, todo centrado), tarjeta de alertas al lado con acciones solo icono y estado vacío amable, tráfico WAN a todo lo ancho con la gráfica del histórico de velocidad medida y la línea del último test (% del plan, bajada/subida, ping, antigüedad, servidor) sin botón de ejecutar, "Tu flota" como título de la sección de routers y AdGuard antes que WireGuard.
- **Informes reescritos para entenderse (#973, #993)**: cabecera que explica qué se mide y en qué ventana, tiempo sin datos en horas y minutos, tres tarjetas resumen y barra segmentada estilo Uptime Kuma con tooltip de fecha y hora. Los routers sin cobertura suficiente muestran «sin datos suficientes» en vez de cifras inventadas.
- **Dieta de textos en Ajustes (#1002, #995, #1000, #999)**: los discursos largos (modos de AdGuard, creación del token de Proxmox, canales urgentes, topic de ntfy...) pasan a tooltips de información o a la página de Ayuda; la tarjeta HTTPS queda en toggle + puerto; dispositivos de confianza y tokens Bearer quedan en añadir + listado; tokens de API movidos a Administración; historial de actualizaciones movido a Acerca de, bajo Sistema. Sin párrafos en la UI.
- **Navegación y tema (#974, #980, #981)**: Ajustes sobre Ayuda, toggle claro/oscuro en la cabecera junto a refrescar (y funcionando de verdad: la paleta inline ganaba a la clase CSS), indicador «En vivo» al pie del menú junto al de plegar, y diálogo de actualización rediseñado estilo Pulse (tarjeta de versión, prerrequisitos, aviso ámbar, progreso con pasos).
- **Detalle de cliente aligerado (#985, #984)**: sin tráfico por cliente ni datos de presencia, botón de editar a la derecha y grid de datos sin párrafos; eliminado el texto largo de NetGrip/agente nativo.
- **Topología (#986, #990)**: colores de banda wifi claramente diferenciados (2.4 naranja, 5 cian, 6 fucsia) y botón de etiquetas junto al de etiquetar dispositivos.
- **Labs en rojo (#975)**: el check de Labs y sus servicios (orquestación, canales, actualizaciones) se acentúan en rojo porque escriben en los routers; nuevo toggle maestro «Limitar historial» (activado por defecto) con diálogo de retención de presencia e intervalo de itinerancia.

### Fixed

- **«Marcar todo como leído» no limpiaba las alertas (#971)**: nuevo endpoint `POST /api/alerts/clear` que vacía el feed de verdad y sobrevive a recargas. La alerta de caída de agente es ahora volátil por router (no se acumula en el log y desaparece al recuperar) y MarkRead ya no reactiva alertas visibles como no leídas (#966).
- **Disponibilidad de Informes inventada (#987)**: la fórmula asumía sondeo de 5 s y marcaba como «caído» el tiempo entre muestras (hasta 17 días fantasma en routers online). Se calcula ahora con la cobertura real de buckets de 5 minutos y el día en curso se mide con los datos crudos.
- **El toggle de tema no cambiaba nada (#980)**: el arranque aplicaba la paleta como variables CSS inline que ganaban a la clase del tema.
- **Los desplegables de filtros de Clientes no abrían (#1006)**: el trigger personalizado no reenviaba el ref a Radix.
- **Routers renombrados aparecían como `router-xx` (#988)**: Orchestration e Informes muestran el nombre dado por el usuario con el slug entre paréntesis cuando difieren (reporte de gnulan).
- **El fondo se desplazaba al abrir diálogos**: se reserva la canal del scrollbar (`scrollbar-gutter: stable`) para que el ancho no cambie.
- **Diálogos con fondo blanco en tema oscuro y datos por defecto al abrir**: el DialogContent usaba una clase stock ajena a los tokens del tema, y el diálogo de AdGuard mostraba el formulario vacío mientras cargaba la config real.
- **Umbral de señal débil duplicado (#1003)**: el chip y el filtro de Clientes usaban -70 dBm fijos; ahora siguen el ajuste global (reporte de crowedavid).

### Notes

- Sin cambios en el agente (sigue en la 3.0.5).

## [2.28.42] - 2026-10-01

### Fixed

- **El botón de actualizar quedaba bloqueado en instalaciones sin clone git (#955)**: la comprobación «working tree limpio» se ejecutaba en cualquier instalación en modo rolling (detectado por la presencia de `deploy/update.sh`) aunque el directorio no fuera un clone git; fallaba con «no se pudo leer el estado de git» y el botón de aplicar quedaba bloqueado para siempre, pese a que `update.sh` sí soporta ese layout. La comprobación se omite cuando no hay `.git`, igual que en el layout estable.
- **El chequeo de conectividad agotaba la cuota anónima de la API de GitHub (#956)**: el sondeo llamaba a `api.github.com` en cada cómputo (caché de solo 30 s); con la interfaz de actualización abierta podía superar las 60 peticiones/hora del acceso anónimo y la aplicación de la actualización fallaba después con el error de límite de peticiones. El sondeo usa ahora la web pública de GitHub, que prueba la conectividad igual y no consume cuota de API.
- **Tarjeta «Protegidos por AdGuard» en rojo al 100 % (#959)**: la barra aplicaba los umbrales de las métricas de carga (rojo por encima del 90 %) a una métrica de cobertura, donde el 100 % es el mejor caso. Rediseño: con cobertura total muestra un escudo verde grande con el porcentaje; con cobertura parcial muestra el contador de protegidos y la tarjeta es clicable, filtrando la tabla para ver solo los clientes sin proteger.
- **Clientes SNMP duplicados por las mayúsculas de la MAC (#960)**: el parser FDB de SNMP emitía las MACs en minúsculas mientras el resto de fuentes (sondeo del agente, wireless, DHCP, atributos) usan mayúsculas, así que el mismo dispositivo aparecía dos veces en la lista de clientes; también se rompía la exclusión de la MAC del puente en el uplink. El parser emite ahora la forma canónica en mayúsculas.

### Notes

- Sin cambios en el agente (sigue en la 3.0.5).

## [2.28.41] - 2026-09-30

### Added

- **Serie WAN / VLANs / alertas del fork borky (#946)**: soporte multi-WAN, política de uplink en el agente, alerta cuando cambia la conexión de salida a internet, el detalle del router muestra sus conexiones, VLANs leídas del router y panel de bocas enlazado por el puerto real. Atribuido a borky.
- **Salud del sondeo SNMP por dispositivo (#930)**: contadores de aciertos/fallos por router SNMP, ping ICMP de respaldo sin privilegios, alerta `snmp-failing` tras 3 fallos seguidos solo si el host responde a ping (pista de community/puerto mal configurados), alerta de recuperación y contadores visibles en el detalle del router y en la tarjeta de puertos.
- **Last seen en clientes (#954)**: nueva tabla `device_seen` que registra la primera y la última vez que el server vio online a cada MAC (todas las fuentes, no solo wireless). El detalle del dispositivo muestra ambas y la tabla de clientes gana columnas ordenables en pantallas xl+. El server manda epochs y la app formatea el relativo con el locale activo.

### Fixed

- **Switches SNMP sin clientes pese a tener el FDB poblado (#928)**: dos causas encadenadas, confirmadas con el snmpwalk del reporter. (1) El fallback a la tabla Q-BRIDGE solo se probaba cuando el walk dot1d devolvía cero PDUs crudos; si devolvía datos no utilizables, nunca se intentaba (#948). (2) Los TP-Link Omada (SG3428X-M2, SG3210X-M2) indexan la tabla dot1d por `<vlan>.<mac>` (7 octetos) en vez de la MAC desnuda que manda RFC 1493, y el parser exigía exactamente 6: descartaba todas las entradas (#950). La línea de log del FDB muestra además los PDUs crudos de cada walk para acortar diagnósticos futuros.
- **"First seen" nunca se poblaba fuera del demo (#954)**: el campo existía en el contrato pero ninguna fuente live lo rellenaba; ahora sale de `device_seen`.
- **Slugs autogenerados invisibles en la UI (#951)**: los slugs (router-lan, gateway...) se generan en el alta y salían en logs sin aparecer en la web. Las líneas de log del poller SNMP y de "router inalcanzable" usan ahora el nombre del dispositivo (con el slug entre paréntesis) y la tarjeta de información del detalle muestra la fila ID.

### Notes

- Agente 3.0.5: la serie WAN/VLANs toca el agente (política de uplink); el resto de cambios son de servidor y web.
- El selector de columnas visibles de la tabla de clientes (tercera sugerencia de #954) queda como follow-up en #958.
- Gracias a crowedavid por el reporte detallado de #928, las pruebas con sus TP-Link Omada y las sugerencias de #954, y a borky por la serie WAN/VLANs.

## [2.28.40] - 2026-09-30

### Added

- **HTTPS con autoridad certificadora privada (#937)**: opt-in, con los defaults intactos. Servidor HTTPS con certificado renovable desde Ajustes, CA privada, prueba de clave del servidor al emparejar el agente (pinning de CA, varias claves), cookies separadas HTTP/HTTPS, HSTS solo en respuestas seguras, timeout de escritura SSE y descargas a través del service worker. Adaptado del fork comunitario borky (17 commits, atribuidos).
- **Filtro All / Online / Offline en Clients, persistente (#923)**: el interruptor "solo online" se convierte en selector de tres estados, guardado junto al resto de preferencias de la página.
- **Panel en inglés por defecto (#938)**: el idioma por defecto para navegadores nuevos pasa a ser el inglés; el selector sigue igual. Adaptado del fork borky.
- **A qué AP o switch cuelga cada cliente (#938)**: visible en la lista de dispositivos.
- **Serie Proxmox del fork borky (#936)**: test de conexión que dice qué ve el token, CTs nombrados con su nombre real, host encontrado por la dirección que el cluster conoce, distinción VM/contenedor (badge "VM" en el mapa), re-clasificación al recibir nombre.
- **Serie routers/topología/dispositivos del fork borky (#945)**: vecinos ARP no confirmados por el kernel, re-atribución de clientes al borrar un router, conteo de clientes igual que el overview, cada enlace nombra la caja de la que sale y con velocidades medidas, alerta de dispositivo desconocido que dice dónde está y permite identificarlo, emparejamiento de agentes por más que su slug, bocas fantasma DSA eliminadas, uplink marcado en la boca real.

### Fixed

- **La pill "Reconnecting" parpadeaba con TLS (#925)**: ahora solo aparece tras 5 s de caída sostenida del SSE; las reconexiones transitorias se resuelven sin llamar la atención.
- **Fila de puertos fuera de pantalla en switches grandes (#929)**: el chasis hace wrap cuando hay más de 16 bocas.
- **Clientes FDB/LLDP no aparecían según la boca (#928, #943)**: el emparejamiento se hacía por id de boca en vez de por interfaz; cualquier boca cuyo id no era su interfaz (WAN "wan" sobre "eth1", PPPoE sobre "lan1") quedaba vacía aunque el vecino estuviera aprendido. Fix del fork borky, atribuido.
- **SNMP FDB sin diagnóstico (#928)**: el walk del FDB reporta ahora su fuente (dot1d/dot1q), devuelve error real si ambos fallan y el journal registra el conteo de entradas cuando cambia.
- **"Dejar anónimo" decía "Dispositivo identificado" (#938)**: el toast refleja ahora la elección real.
- **Clave "Find this device" propia (#938)**: el texto correcto gana sobre "View device".

### Notes

- Agente 3.0.4: la serie de emparejamiento FDB/LLDP y slugs toca el agente; sin cambios funcionales para routers sin esos casos.
- Adaptado de los forks comunitarios con atribución: borky (Proxmox, UI/i18n, HTTPS/CA, routers/topología), más invitaciones abiertas a contribuciones (UniFi #944, RouterOS #939).

Crédito: la serie completa de este release procede del fork de borky (borky-git <borky-git@protonmail.com>): Proxmox (#940), UI/i18n (#941), HTTPS/CA (#942), FDB/LLDP por interfaz (#943), routers/topología/dispositivos (#945) y WAN/VLANs (#946). Los merges #940-#944 y #946 llevan trailer Co-authored-by; el #945 lo omitió por error - el crédito se reconoce aquí nominalmente.

## [2.28.39] - 2026-09-30

### Fixed

- **No se podía seleccionar °F en Ajustes (#898)**: la unidad se guardaba en localStorage con comillas y la lectura nunca coincidía. Ahora persiste y se aceptan los valores antiguos.
- **Notación decimal europea en los totales WAN (#899)**: las tarjetas "TOTAL 24H" y "TOTAL TODAY" formateaban server-side con coma fija. Ahora el servidor manda bytes crudos y el cliente formatea con el locale activo, igual que las tasas.
- **La leyenda de la matriz de señal no coincidía con los umbrales reales (#905)**: reescrita sin operadores sobre valores negativos ("-65 dBm o mejor", etc.), exacta respecto al código.
- **El filtro DAWN en la tabla de eventos con redes usteer (#909)**: la opción DAWN solo aparece cuando la red tiene routers con DAWN.
- **Los eventos de conexión no aparecían en la tabla (#908)**: el parser de logread no aceptaba el formato más común de hostapd ("wlan0: AP-STA-CONNECTED <mac>", con la iface una sola vez). Ahora cubre todas las variantes observadas, con sufijos de motivo incluidos.
- **Los pushes llevaban una hora estática (16:00:00) (#914)**: el notifier recibía el evento con timestamp 0 (epoch en la zona del usuario). Emit/EmitNoDedup ahora rellenan Ts antes de notificar, con test de regresión.
- **La alerta "Agente desactualizado" se repetía cada 30 s (#910)**: se reenviaba con cada push del agente y refrescaba su timestamp. Ahora solo se reemite cuando la versión observada o la de referencia cambian, como la alerta de caída.
- **La contraseña inicial del instalador tenía caracteres ambiguos (#895)**: el alfabeto base64 incluía 0/O y 1/l/I, indistinguibles en muchas fuentes de terminal. Ahora se genera sin ellos (~94 bits de entropía mantenidos).

### Added

- **Umbral "Weak signal" server-wide (#904)**: el ajuste de Ajustes ahora vive en el servidor (kv, default -70 dBm) y alimenta la alerta de señal débil, igual para todos los clientes. Antes solo pintaba un caption local.
- **El filtro "Solo señal débil" de la matriz usa ese umbral (#906)** y el rótulo muestra el valor efectivo ("peor que X dBm"), evitando la ambigüedad del "<" sobre valores negativos.
- **Intervalo de ingesta de eventos de roaming configurable (#907)**: nuevo ajuste (Ajustes > Datos y umbrales) con la cadencia del collector de logread (default 60 s), aplicado sin reiniciar. La cabecera de la tabla de eventos muestra los valores reales configurados (retención e intervalo) en vez de texto fijo.
- **Toggle "Solo no leídas" en la tarjeta de Alertas del Overview (#916)**: mantiene la vista limpia en operación normal; la preferencia persiste en el navegador.

## [2.28.38] - 2026-09-29

### Fixed

- **"Marcar todo como leído" no persistía (#891)**: un snapshot tomado antes de que la petición llegara al servidor podía devolver las alertas a no leído hasta el siguiente ciclo. Ahora el estado leído se re-aplica al confirmarse la operación, y los eventos de alerta por SSE se deduplican por ID (ya no duplican filas ni inflan el contador).
- **Los pushes salían siempre en español (#888)**: las alertas se componen en español y la web las traduce por usuario, pero ntfy, Telegram y webhook publicaban el texto en crudo. Ahora se traducen en el servidor al publicar, con los mismos catálogos de la app.
- **Banner de "agente caído" demasiado drástico tras un reinicio (#887)**: justo después de reiniciar el servidor todos los agentes tardan unos segundos en volver a empujar, y cada tarjeta mostraba "Agent down - reinstálalo". Durante los primeros 90 s tras el arranque se muestra un aviso neutro de espera; el banner drástico se reserva para fallos persistentes.
- **El parser del env del agente no recortaba comentarios en línea (#883)**: `NETPULSE_SCAN_INTERVAL=0     # nota` tomaba el valor literal y caía en el default de 30 m en vez de desactivar el sondeo. Agente 3.0.3.
- **La actualización fallaba en instalaciones sin clone git (#897)**: en el layout estable (install.sh / CT) el árbol de fuentes no tiene `.git` y la actualización moría en el paso de fetch. Ahora se resuelve el SHA de main vía `git ls-remote` y el flujo continúa.

### Added

- **Idioma por defecto del servidor para las notificaciones (#889)**: nuevo ajuste server-wide `alerts.lang` (Ajustes > Notificaciones, por defecto inglés) que define en qué idioma se envían los avisos de ntfy, Telegram y webhook, independientemente del idioma de cada cliente.
- **Visibilidad de la recuperación de agentes (#890)**: todo el proceso de recuperación automática (expiración del TTL, reinicio por SSH, espera de push, rotación de token, escalado a reinstalación y cooldowns) queda registrado en el log con prefijo `supervisor:` / `rearmer:`, y la estrategia completa (cadena de escalado, timeouts y anti-martilleo) está documentada en `docs/AGENTE-OPENWRT.md`.

### Docs

- **Gráfica de historial de estrellas en el README (#881, #882)**.

## [2.28.37] - 2026-09-27

### Fixed

- **El reinstall del agente pisaba tu configuración (#851)**: el botón "reinstall" de la consola y la rotación de token reescribían `/etc/netpulse-agent.env` desde cero y perdían ajustos añadidos a mano (como `NETPULSE_SCAN_INTERVAL=0`). Ahora conservan cualquier opción que no gestionan, y el env generado documenta las disponibles como valores por defecto comentados.
- **Watchdog cron retirado de la instalación (#851)**: un reinicio a ciegas cada 2 min no arregla un agente en bucle de crash, solo ensucia el log; la detección efectiva es la del servidor (dead man's switch + alertas). El respawn de procd sigue cubriendo crashes puntuales y el init restaura el binario tras un sysupgrade. Al actualizar se limpia la entrada de cron y el fichero del watchdog de versiones anteriores.
- **Entrada de cron del watchdog huérfana tras sysupgrade (#879)**: `/etc` sobrevive al sysupgrade pero el binario no, y cron logueaba un comando inexistente cada 2 minutos. El init del agente auto-repara la entrada al arrancar si el watchdog ya no existe.
- **Las acciones de las alertas no existían en táctil (#862)**: dependían del hover; en móvil y tablet ahora se muestran siempre, con su etiqueta y en su propia línea para no aplastar el título.
- **El CI inyectaba el tag del agente como versión del servidor (#869)**: los builds de desarrollo reportaban `agent/vX.Y.Z` como versión; ahora solo se consideran tags de release.

### Added

- **Toggle "Sondeo por consola" por switch (#863)**: la consola web del firmware RTLPlayground admite una sola sesión y cada sondeo expulsaba a quien estuviera dentro. Ahora se puede desactivar por switch (Ajustes > Routers); con el beacon v1.3+ los datos de firmware, uptime y MAC siguen llegando por UDP.
- **Verbosidad por canal de notificación (#874)**: cada canal (ntfy, y la misma palanca para Telegram, webhook y Web Push) decide si recibe solo alertas urgentes (por defecto, sin cambios) o todo lo que pasa el filtro del feed. La tarjeta de ntfy tiene el interruptor.
- **Canales de notificación documentados (#871)**: las tarjetas de ntfy y Telegram y el README explican que los canales solo llevan alertas urgentes, separado del nivel del feed.

## [2.28.36] - 2026-09-26

### Fixed

- **Reinstalar agente desde la consola contra un servidor HTTPS (#851)**: el script de reinstall (manual y el auto-reinstall del supervisor) generaba el `/etc/netpulse-agent.env` sin `NETPULSE_SERVER_FP`, así que el agente seguía cayendo en el bucle fatal de pinning aunque el servidor usara TLS válido. El servidor deriva ahora el pin SPKI por sí mismo (handshake TLS contra su propia URL pública, con caché) y el env generado lo lleva; la rotación de token en caliente también lo conserva en lugar de perderlo.
- **Acciones de alertas más visibles (#862)**: las acciones por fila del feed crecen (icono mayor y área de clic más generosa) y muestran su etiqueta de texto al pasar el cursor; el resumen de Inicio reduce cada alerta al título con las mismas acciones, y "Actualizar agente" navega a la sección de agentes de la flota.
- **El icono personalizado de un cliente no se veía en la tabla de Clientes (#864)**: la tabla de clientes conectados usaba el tipo deducido e ignoraba `iconOverride`; ahora usa el mismo criterio que el resto del panel.

### Added

- **Firmware, uptime y MAC por beacon (#865)**: el datagrama de estado del firmware RTLPlayground lleva ahora versión de firmware, uptime y MAC de la CPU, y NetPulse los ingiere como fuente principal para el switch (con fallback a la consola), de modo que el panel los muestra aunque el sondeo por consola esté deshabilitado.

## [2.28.35] - 2026-09-25

### Fixed

- **Routers solo-agente que flapeaban offline con cada roam (#852)**: un push de evento inalámbrico (roam de un cliente, payload sin sección system) sobrescribía el estado del agente en el servidor y rompía el emparejamiento por hostname/MAC hasta el próximo push completo; en routers sin slug exacto cada poll caía en la ventana y marcaba "sin cliente". El registry conserva ahora la última identidad conocida del agente (también persistida y restaurada).
- **La caída del agente no notificaba en routers solo-agente (#850)**: el poll sigue sirviendo el último payload cacheado, así que la tarjeta nunca marcaba offline y el aviso del Dead Man's Switch era system/no urgente: jamás pasaba los filtros de notificación "solo urgentes del topic router". Ahora emite como category router + urgent + critical (con SSH disponible sigue siendo el aviso system no urgente de siempre).
- **Instalación de agente contra un servidor HTTPS (#851)**: el agente fallaba en bucle exigiendo `NETPULSE_SERVER_FP` y el one-liner de la UI no lo incluía. `install-agent.sh` deriva el fingerprint SPKI del propio certificado cuando no se pasa `--server-fp`, el one-liner lo incluye si el servidor lo conoce, y el error del agente imprime el comando openssl exacto.
- **Velocidades de puerto truncadas y conduits DSA visibles (#847)**: los enlaces de 2500 Mbps se mostraban como "2 Gbps" (entero truncado) y el puerto CPU interno del switch (conduit DSA, marcado por `/sys/class/net/<i>/dsa`) aparecía como boca falsa con velocidades sin sentido ("150 Mbps" en un BPI-R4). Gbps con decimales ("2.5 Gbps") y los conduits se excluyen del panel y del fallback de WAN. Requiere agente actualizado en los routers (el probe corre en el router).
- **La velocidad WAN contratada no se veía en la topología (#849)**: el plan del enlace WAN salía "—" en live aunque estuviera configurado en Ajustes; ahora se deriva del par contratado ("Fibra 1000/1000 Mbps") sin pisar un plan ya presente.
- **El icono personalizado de un cliente no llegaba a la topología (#845)**: el chip del mapa usaba solo el tipo deducido e ignoraba `iconOverride`; ahora usa el mismo helper que las filas de Clientes.
- **Una alerta offline por caída (#846)**: mientras una caída está abierta, el flapping ya no re-emite la alerta crítica ni re-notifica; la recuperación debe mantenerse 3 sondeos seguidos y al estabilizarse la alerta desaparece del feed en lugar de quedar leída, y sobrevive a reinicios del servidor.
- **Emparejamiento de agentes en la tabla de flota (#848)**: las filas emparejaban solo por slug y perdían agentes cuyo slug no coincide con el id del router; ahora también por routerId.
- **Traducciones de la landing ar/hi/zh/ja (#841)**: repaso nativo de las cadenas traducidas en bloque; "topology" ya no es topografía en árabe, "health" ya no es salud humana en hindi, puntuación CJK normalizada en chino, y restaurado el inciso "(o la tarjeta MQTT en Ajustes)" que el inglés ganó después.

### Added

- **Rutas prerenderizadas por idioma en la web (#842)**: la landing genera una ruta estática por idioma (`/de/`, `/ja/features/`, `/ar/home-assistant/`, 10 idiomas x 3 páginas) con `lang`, canonical, hreflang y `og:locale` correctos, indexable de verdad para los crawlers. `/` sigue siendo el shell en español con el selector JS; `/es/` canonicaliza a `/`. El sitemap lista las 30 URLs.
- **Contador de instancias documentado (#822)**: el README describe el ping diario anónimo (id aleatorio, versión, OS/arquitectura; nada más) y cómo desactivarlo (`NETPULSE_TELEMETRY=0`).

## [2.28.34] - 2026-09-24

### Added

- **Ajustes de MQTT y propagación a NetGrip (#838)**: nueva tarjeta en Ajustes para configurar el publisher MQTT (activar, broker, puerto, credenciales, instancia e intervalo) sin tocar el entorno ni reiniciar: se guarda en la base de datos y se aplica en caliente. Incluye prueba de conexión contra el broker y **propagación a la flota**: con un clic envía esa configuración a cada router NetGrip (op `mqtt.configure` con rollback si el broker nuevo no responde), para tener toda la flota en Home Assistant sin configurar router a router.
- **NetPulse cede el paso a los routers que se exponen solos (#832)**: cuando un router lleva NetGrip con su MQTT activado (se expone a Home Assistant con sus propias entidades y comandos), el publisher de flota deja de publicar su dispositivo por router y publica la configuración de descubrimiento vacía para que Home Assistant la borre, en lugar de duplicarla. Los routers que no se exponen (sin NetGrip, o con el MQTT de NetGrip apagado) siguen publicando las seis entidades de siempre, así que la cobertura no depende de NetGrip. El dato lo informa el propio agente del router en su payload.
- **Acciones en las alertas (#833)**: cada fila del feed gana acciones con tooltip: "Identificar dispositivo" (dispositivo desconocido, va al flujo de identificación), "Actualizar agente" (agente desactualizado, va a orquestación) y "Descartar alerta" en todas. El descarte se persiste (`POST /api/alerts/dismiss`) y sobrevive a reinicios; la alerta de agente desactualizado se resuelve sola cuando el agente informa de una versión al día.
- **Tarjeta de NetGrip en Orquestación (#836)**: aviso al pie de la sección de que escribe en los routers y recomendación de NetGrip para OpenWrt (el rol de agente cuesta ~10 MB de disco y ~15 MB de RAM), con enlace a netgrip.cloudless.club.
- **Acerca de (#837)**: la entrada de Ko-fi se sustituye por "Danos una estrella en GitHub" y "Código fuente" por "Informar de un problema", que apunta a las incidencias de GitHub.

## [2.28.33] - 2026-09-23

### Added

- **Home Assistant por MQTT (#825)**: NetPulse puede publicar el estado de la flota en un broker MQTT y Home Assistant lo descubre solo (MQTT Discovery). Crea un dispositivo con la salud de la instalación (puntuación, clientes online y totales, routers y alertas sin leer), un dispositivo por router (estado, salud, CPU, memoria, temperatura y clientes) y publica un evento por cada alerta cuando se dispara. Es opcional y viene desactivado; se configura con las variables `NETPULSE_MQTT_*` (o las opciones UCI `mqtt_*` en modo on-box). Publica, no escucha: desde Home Assistant se lee la red. La conexión al broker no usa TLS, así que está pensada para un broker de tu red local. Con NetGrip activado en los routers, además se controlan desde Home Assistant el WiFi de invitados, banIP, IPv6, SQM y el reinicio. El detalle (topics, entidades y límites) está en el [manual](docs/manual.es.md#home-assistant-mqtt) y en la página [NetPulse y Home Assistant](https://netpulse.cloudless.club/home-assistant).

## [2.28.32] - 2026-09-22

### Fixed

- **La orientación de la PWA la gestiona el sistema operativo (#808)**: el manifest declaraba `orientation: "any"`, que en una PWA instalada anula el bloqueo de orientación del propio sistema y además permite el giro invertido (180°): la pantalla rotaba y "se daba la vuelta" aunque el auto-rotado estuviera bloqueado. Se elimina el campo, de modo que el sistema vuelve a decidir y el bloqueo de rotación se respeta. (Una PWA ya instalada puede necesitar reinstalarse para recoger el manifest nuevo.)
- **El updater deja de acumular snapshots de la base de datos (#809)**: cada actualización dejaba una copia completa de la BD en `server/data/.update-backup-*` sin límite alguno (18 copias / ~2,2 GB en dos semanas en una instancia viva). Ahora se conservan las tres más recientes y el resto se poda al terminar un update correcto; durante un rollback no se toca ninguna.
- **Índices duplicados en `port_series_raw` (#817)**: la tabla ya tenía su clave primaria `(router_id, port_id, ts)` y cargaba además dos índices idénticos a esa misma clave, creados por error en dos sitios distintos (~33 MB de más en una base de 266 MB). Se dejan de crear y una migración los elimina en las bases existentes.

### Changed

- **El rollup cubre toda la retención de muestras (#812)**: el rollup nocturno raw→5m usaba una ventana fija de 48 h, así que tras una caída de más de dos días las muestras entre 48 h y 7 días nunca se agregaban y se perdían al purgar el raw, dejando un hueco permanente en las series de 5 min y diarias. La ventana pasa a ser la retención del raw (7 días) en métricas, ancho de banda por cliente y series por puerto.
- **Backups automáticos comprimidos (#818)**: los backups diarios de la base de datos se guardan ahora comprimidos (`netpulse-<fecha>.db.gz`, aproximadamente 4× menos espacio) y la retención reconoce tanto el formato nuevo como los backups antiguos sin comprimir.

## [2.28.31] - 2026-09-22

### Fixed

- **AdGuard se puede desactivar de verdad desde Ajustes > Servicios (#813)**: desmarcar un servicio en "Servicios" solo ocultaba su tarjeta en el panel; el servidor seguía sondeando AdGuard y restando 5 puntos de salud con la etiqueta "AdGuard inactivo". Peor aún, la tarjeta de configuración de AdGuard estaba condicionada por ese mismo checkbox, así que al desmarcarlo desaparecía también la única acción para desactivarlo. Ahora el toggle de Servicios se persiste en el servidor (`GET/PUT /api/settings/services`) y, al desactivar AdGuard, el sondeo se detiene y no se aplica la penalización. La tarjeta de AdGuard gana además un botón **Desactivar** que borra su configuración (`DELETE /api/config/adguard`), la tarjeta del panel se oculta cuando no hay configuración y el texto de la sección aclara que los servicios marcados "se muestran y se monitorizan".

### Changed

- **El feed de anuncios se sirve desde `netpulse.cloudless.club` (#810)**: el aviso del panel deja de depender del propio binario y pasa a leer el feed publicado en el dominio del proyecto.

## [2.28.30] - 2026-09-20

### Added

- **El historial de alertas sobrevive a reinicios y actualizaciones (#798)**: el registro de alertas era solo memoria (tope 100, sin tabla), así que un self-update lo borraba por completo. Las alertas se guardan ahora en una tabla SQLite (esquema idempotente, poda a 500 filas) y se recargan al arrancar, reconstruyendo la ventana de deduplicación y el estado de leídas. El modo demo sigue siendo solo memoria, para no re-sementar el dataset sintético.
- **El nombre del dispositivo se puede aplicar como reserva DHCP (#800)**: renombrar un cliente solo cambiaba el nombre visible dentro de NetPulse, y el router seguía mostrando el hostname original (p. ej. en LuCI). La tarjeta de reserva DHCP del editor ofrece ahora "Aplicar nombre en el router": si la MAC ya tiene reserva se actualiza solo su hostname (la IP no se toca); si no, se crea la reserva con la IP actual. El hostname debe ser DNS válido (la acción se deshabilita con una pista si el nombre visible no lo es), los conflictos de IP con otras MAC se rechazan y, como toda escritura en el router, se muestra primero el plan de comandos y solo se ejecuta tras la confirmación explícita.
- **Nombre y tipo editables en la ficha del cliente (#797)**: el editor de dispositivos pasaba a solo dejar cambiar el icono. Ahora `device_overrides` guarda también nombre y tipo, con un campo de nombre y un selector de tipo (los 12 conocidos o de vuelta a Auto): el nombre propio manda sobre el alias DHCP y el tipo sobre el clasificador, y los tipos inválidos se rechazan. De paso se corrigen las búsquedas de overrides con MAC en mayúsculas (causa probable de los iconos que "desaparecían") y la imposibilidad de volver a Auto.
- **Orden estable y columna de tráfico en la lista de clientes (#799)**: el orden por defecto ya no "baila" entre refrescos (tráfico cuantizado en buckets de 0.1 Mbps con desempate por nombre), la lista de escritorio tiene columna de Tráfico ordenable y el móvil gana un selector de orden, así que ambas vistas muestran lo mismo.

### Fixed

- **El botón de comprobar actualizaciones hace un check real (#795)**: el botón de Ajustes solo leía el último estado cacheado (arranque o tick de 24 h), así que podía seguir mostrando un "latest" caducado. Ahora dispara primero el check real (`POST /api/update/check`) y solo recurre al estado cacheado como respaldo.
- **La alerta de auto-actualización respeta el idioma de la interfaz (#796)**: la descripción de la alerta interpolaba una frase en español fija del backend aunque la UI estuviera en inglés. El programador emite ahora códigos de resultado estables (applied / check-failed / cannot-apply / apply-busy, con versión y motivo) y los locales EN/ES resuelven una plantilla propia por resultado antes que la descripción genérica.

## [2.28.28] - 2026-09-19

### Fixed

- **El botón «Rearmar» ya no se ofrece en agentes externos (#792)**: la cabecera del detalle de un router mostraba el rearme para cualquier agente caído, incluidos los externos sin SSH (p. ej. un switch gestionado por beacon) y cualquier scraper no nativo: el backend ya los rechaza, pero el botón no debería aparecer. Ahora el componente lo oculta para `kind` externo en todos los sitios donde se use.

### Changed

- **Versionado del agente desacoplado del server (#790)**: hasta ahora cada release del server rebuildaba el agente con el número del tag, así que todos los agentes se marcaban como desactualizados en cada release aunque el código del agente no hubiera cambiado. El agente pasa a tener versión propia en `agent/VERSION` (arranca en 3.0.0, por encima de las versiones heredadas del tag, de modo que la flota existente se actualiza una vez a la nueva línea y desde entonces solo pide actualización cuando el agente cambia de verdad). El CI la inyecta igual en el binario del agente y en el servidor, y la release falla si `agent/` cambió desde el tag anterior sin bump de `agent/VERSION`. Nombres de los assets del agente sin cambios (siguen ligados al tag del release).

## [2.28.26] - 2026-09-19

### Added

- **Flujo completo de actualizaciones de firmware con owut/ASU (#761)**: la pantalla de actualizaciones se rediseña en torno al attended sysupgrade. Modelo y versión actuales pasan a solo lectura con lo detectado del board info; la versión objetivo es un desplegable con las versiones estables que ASU puede construir para el router (aviso inline en saltos de rama mayor); URL y checksum quedan como vía avanzada. owut se puede instalar desde la UI, "Comprobar" pasa a la fila de acciones junto a Guardar / Actualizar ahora / Programar, y Actualizar ahora lanza el upgrade desatendido (conserva los paquetes instalados) con confirmación clara: el estado sigue la secuencia construcción → descarga → reinicio, con vista de proceso (fase, barra de progreso y consola) y vista de éxito al terminar. Programación con recurrencia una vez / semanal (empezando en lunes) / mensual, idempotente (un router al día no hace nada) y con aviso del resultado por alerta (feed, push, webhook, Telegram). Los routers con firmware de fabricante (GL.iNet, detectado por sus repositorios) quedan fuera del flujo con un panel informativo: sus actualizaciones las gestiona el fabricante. Los paquetes del propio stack (netgrip, agente) sobreviven al flasheo: NetPulse asegura sus ficheros en /etc/sysupgrade.conf antes de actualizar, y los paquetes locales sin feed se detectan en el check y se ofrecen para excluir con sus nombres.
- **Notificaciones vía ntfy (#766)**: nuevo canal en la cadena de notificaciones (push + webhook + Telegram + ntfy), para ntfy.sh público o un servidor propio: basta un topic (funciona como contraseña, se recomienda largo y aleatorio) y opcionalmente un token de acceso para topics reservados. Publicación con título y prioridad, cola con reintentos y fail-silent, activable desde la UI sin reiniciar, y botón de prueba que publica de verdad y muestra el error si algo falla. El token nunca sale del servidor.
- **Proxmox VE multi-instancia (#764)**: la integración pasa de un único endpoint a una lista de instancias (clusters o nodos sueltos), cada una con su URL y token de solo lectura; la config anterior migra sola a una instancia "default". El inventario consulta todas las instancias y fusiona VMs/CTs y nodos (con claves por instancia, para que dos clusters con nodos homónimos no se pisen), la topología sella como siempre por MAC, y los nodos de hipervisor llevan su instancia para distinguirlos en la UI. Ajustes muestra la lista con añadir, editar y quitar; los secretos nunca salen del servidor.
- **Auto-actualización programada del servidor (#759)**: nueva programación en Ajustes → Administración con modo desactivado (por defecto) / diaria / semanal / mensual y hora. El disparo comprueba novedades y aplica solo el binario cuando el readiness lo permite (nunca en modo demo ni con el check fallido), con la verificación de salud y el rollback automático del helper root; el reloj deriva del último disparo persistido, así que reinicios y la propia actualización no re disparan la ventana. Cada intento (aplicada, sin novedades, comprobación fallida, no aplicable) queda en Ajustes y avisa por alerta.
- **Recarga del certificado TLS sin reiniciar (#769)**: el listener HTTPS con certificados propios (NETPULSE_TLS_CERT/KEY, p. ej. renovados por acme.sh/certbot) cargaba el par una sola vez al arrancar y la renovación solo se servía tras reiniciar el proceso. Ahora el servidor repuebla el par del disco cuando cambia (chequeo de mtime en cada handshake) y la renovación se sirve en el siguiente handshake sin reinicio. Si la renovación está a medio escribir, sigue sirviendo el último par válido y reintenta como mucho cada 30 s. El path on-box autofirmado no cambia: el agente fija el SPKI en el pairing.
- **Alta guiada de dispositivos desconocidos (#772)**: la alerta "dispositivo desconocido" ahora notifica de verdad por los canales configurados (push/ntfy/Telegram, con router, banda y señal) y enlaza a una tarjeta de alta en Clientes: se asigna un nombre (que además silencia futuros avisos para esa MAC), se elige un icono y se puede reservar la IP con el plan de comandos antes de ejecutar; o dejar el dispositivo explícitamente como anónimo, que silencia el aviso sin nombrarlo. Cuando hay clientes conectados sin identificar, la página de Clientes lo anuncia con un banner.
- **Timeline de presencia por cliente (#771)**: el detalle de cada cliente muestra las bandas de presencia de los últimos 7 días (una pista de 24 h por día, coloreada por AP) y el feed de eventos recientes, construidas a partir de los eventos de conexión/desconexión del sondeo y de los AP-STA-CONNECTED de hostapd: un salto a otro AP cierra el tramo y abre otro, así el roaming se ve como un cambio de color. La tarjeta "Roaming (24 h)" de Clientes rankea los equipos que más rebotan entre APs. La retención del historial es configurable (Ajustes → Datos, por defecto 30 días) con una poda horaria que acota ambas tablas de eventos, que crecían sin límite.
- **La vista de la topología recuerda el zoom entre sesiones (#777)**: el nivel de escala (y el desplazamiento) elegido en el modo edición o con los botones/rueda se guarda y se restaura al volver a abrir la topología; "Restablecer vista" vuelve a la vista inicial.
- **La lista de clientes recuerda la vista y el orden (#778)**: el modo lista/tarjetas y la columna y dirección de orden activos se guardan y se restauran al volver a abrir la sección; la búsqueda y los filtros siguen siendo de sesión.

### Fixed

- **Fugas del topic en el canal ntfy (#773)**: auditoría de seguridad del canal (petición para reutilizarlo en NetGrip): el topic ya no aparece en el log de arranque ni en los errores de red (enmascarado), los reintentos solo cubren errores transitorios (5xx/429/red; los 4xx no reintentan), el mensaje se trunca por límite de runa UTF-8 sin cortar caracteres, el botón de prueba exige el canal activado, la publicación en vuelo se cancela al cerrar y el cierre es idempotente.
- **El chip "Servicios" y el fabricante "Desconocido" se quedaban en español con la UI en inglés (#770)**: ambas cadenas venían del backend como etiquetas canónicas en español; ahora se traducen al idioma activo como el resto de etiquetas del health score. El chip además solapaba ligeramente la barra en anchos estrechos.
- **Interfaces AmneziaWG invisibles en el panel WireGuard (#776)**: la detección automática solo consultaba la herramienta estándar `wg`, que no ve las interfaces AmneziaWG (familia netlink propia, herramienta `awg`). Ahora el descubrimiento lista con ambas y el sondeo cae a `awg show` cuando `wg` no puede leer la interfaz; los routers WireGuard puros no se ven afectados (`awg` ausente = "sin interfaces AmneziaWG").
- **El uptime de la consola RTL fallaba con el nuevo formato de `time` (#785)**: firmwares RTLPlayground recientes (KP-9000 v0.1.0-ad9e2ee) responden `Tick counter: 0x…   Sec Counter: 0x…` en vez del contador hex único, y cada sondeo fallaba dejando firmware, uptime y MAC congelados en la UI tras el backoff. El parser acepta ambos formatos (el uptime es el Sec Counter).

## [2.28.24] - 2026-09-12

### Added

- **Avisos externos para todas las instancias**: el servidor consulta `announcements.json` del repositorio (raw de GitHub, refresco cada 6 h, fail-silent) y expone el aviso vigente en `/api/announcement`; la UI lo pinta con el mismo estilo que el aviso de actualización, con enlace opcional y descarte persistente por identificador. Primer aviso publicado: el programa de beta testers de NetGrip está abierto. Fuente configurable con `NETPULSE_ANNOUNCEMENTS_URL`.


### Added

- **Previsualización de los comandos antes de escribir en el router (#754)**: reservar una IP o bloquear un dispositivo ya no aplica directo. Al confirmar la acción, NetPulse pide primero el plan al servidor (`?dry_run=1`: construye los mismos comandos uci sin ejecutarlos) y lo muestra en la ficha del dispositivo -comandos que se ejecutarán y, plegables, los de rollback-, con el router identificado. Nada se aplica hasta pulsar "Ejecutar y aplicar"; desbloquear y eliminar reserva siguen siendo directos. Estilo LuCI "Unsaved Changes", pedido por la comunidad.


### Fixed

- **Fuera las afirmaciones de "solo lectura" aplicadas al producto entero (#751)**: ya no son ciertas (reservas DHCP, bloqueo de dispositivos, orquestación, actualizaciones de firmware escriben en los routers). README, web (metas, JSON-LD, hero, FAQ, tour de funciones, footer, 10 idiomas) y manuales pasan a decir la verdad con el matiz correcto: el sondeo es de solo lectura; lo que escribe es siempre explícito, lo lanza un admin y va con snapshot y rollback. La alerta "firmware disponible" también mentía ("NetPulse es de solo lectura: usa LuCI") y ahora señala a Actualizaciones de firmware.
- **Terminología de firmware unificada en inglés (#752)**: el menú lateral y el toggle de Laboratorio decían "Updates" mientras la página decía "Firmware upgrades"; todo el UI en inglés usa ahora "Firmware upgrades".

### Fixed

- **"Comprobar actualizaciones" ya no dice que estás en la última versión cuando no pudo comprobar (#743)**: si el fetch a GitHub fallaba (límite de la API anónima, red, timeout), el botón devolvía el estado del último check exitoso -posiblemente de hace 24 h- sin ninguna señal, y la UI lo pintaba como "estás en la última versión". El reportero lo clavó: una release publicada dos horas antes no aparecía. Ahora el estado lleva `checkFailed` con el motivo (límite de GitHub sin token, sin conexión) y la UI muestra "No se pudo comprobar ahora (motivo); inténtalo de nuevo en unos minutos" en lugar de un falso todo-ok.

### Fixed

- **El test de velocidad ya no mide basura cuando la URL del servidor apunta a la web de Ookla (#744)**: la tarjeta de ajustes traía `https://speedtest.net` como valor por defecto, placeholder y botón "Restaurar" (no es un servidor de pruebas, es la web), y cualquier guardado escribía esa URL en la config: el resultado era una bajada capada, una subida ~0 y un servidor sin nombre. Ahora el campo nace vacío (autoselección), el botón pasa a "Automático", el servidor rechaza la trampa con un mensaje claro, un saneado al arranque limpia la URL trampa de instalaciones existentes, y una medición con bajada o subida <= 0 se descarta con error en vez de ensuciar la serie.

### Added

- **El botón de test de velocidad vive en la tarjeta Tráfico WAN del Overview (#744)**: la franja de velocidad medida (último test, histórico de 7 días, % del plan y botón de ejecutar) pasa del detalle del gateway a la portada, donde ya vive el resto del tráfico.
- **Lista de últimos tests (#744)**: en la tarjeta del test, un desplegable "Ver últimos tests" con las últimas mediciones (3/5/10, configurable): cuándo, origen (auto/manual), bajada, subida, ping, jitter y servidor.
- **Programación con día y hora para el test (#744)**: además de cada N horas, se puede elegir semanal (día de la semana + hora) o mensual (día del mes + hora), con el vencimiento derivado del último resultado persistido (reinicios y actualizaciones no resetean el reloj). Las instalaciones con los antiguos "semanal/mensual" por horas (168/720) migran solas al selector nuevo.

### Fixed

- **Los respaldos automáticos ahora se ejecutan de verdad (#741)**: la configuración (activado, frecuencia, retención) existía y se mostraba en la UI, pero nada en el servidor la leía para disparar el respaldo; el único camino que copiaba la base de datos era el botón manual, así que un respaldo inicial y nada más era el comportamiento esperado del código. Ahora un bucle periódico (patrón del scheduler de speedtest) decide en cada pasada si toca, con el vencimiento derivado SIEMPRE del `last_run` persistido: los reinicios y el auto-updater no resetean el reloj. El run manual y el programado comparten el mismo código con exclusión mutua.

### Added

- **Hora fija para el respaldo diario (#741)**: campo opcional `Hora` (HH:MM, hora local) en la tarjeta de Respaldos; vacío mantiene el comportamiento "cada N horas" y con hora fija el respaldo dispara una vez al día a esa hora (ventana de mantenimiento). Validación `HH:MM` en el servidor.
- **Los routers con NetGrip se etiquetan como "NetGrip" en toda la flota (#746)**: el badge de agente mostraba el genérico "Agente" para todos, también para los que llevan el agente embebido de NetGrip. Ahora el badge (flota, tarjetas, tabla y detalle) muestra "NetGrip" con tooltip propio ("NetGrip v{versión} · agente embebido"); la tabla de agentes ya lo distinguía y el resto de la UI queda consistente.

## [2.28.22] - 2026-09-11

### Changed

- **La vista de tarjetas de dispositivos aprovecha mejor las pantallas grandes (#711)**: el grid se quedaba en 3 columnas y dejaba mucho espacio sin usar en monitores anchos (el reporte veía solo un par de tarjetas a 1920x990). Ahora añade 4 columnas a partir de `xl` y 5 a partir de `2xl`, con un gap algo menor, para mostrar más dispositivos por pantalla sin cambiar el diseño de la tarjeta.
- **El intervalo del sondeo SSH del servidor pasa a ser configurable y sube de 5 s a 30 s (#715)**: el poller sondeara los routers por SSH cada `NETPULSE_POLL_INTERVAL` segundos (entero > 0, 30 por defecto) en vez de cada 5 s fijos, que añadía una carga base visible en routers pequeños e inesperada para un monitor de solo lectura. El ajuste de UI "Intervalo de refresco" ya no aparenta controlar el sondeo del servidor: ahora gobierna de verdad la cadencia con la que la interfaz reconsulta los datos cuando pierde la conexión en tiempo real (3 s, 5 s, 10 s o pausado), y su etiqueta lo aclara.

### Added

- **Unidad de temperatura configurable (Celsius o Fahrenheit) (#717)**: las temperaturas se mostraban siempre en Celsius. Ahora Ajustes → "Datos y umbrales" permite elegir °C o °F, una preferencia de solo presentación que se aplica a tarjetas, tabla comparativa, detalle de router, gráfico de rendimiento, topología y temperatura SFP, así como a las descripciones de las alertas de temperatura en vivo (que ahora muestran el umbral efectivo del router). El servidor y el almacenamiento siguen en Celsius, y los umbrales por router se editan en Celsius con etiqueta explícita. Las notificaciones push y el feed de la demo conservan el Celsius.
- **El umbral de alerta por temperatura alta pasa a ser por router (#716)**: antes era un único valor fijo de 65 °C para todos, así que un router que corre más caliente obligaba a subir el umbral global y ocultaba problemas reales en los más frescos. Ahora cada router puede fijar el suyo (columna `temp_threshold` en `routers`, vacío = 65 °C por defecto); la alerta de temperatura y el estado "hot" del dashboard lo usan. En la UI se configura en Ajustes → Dispositivos, y se retira el slider global de "Datos y umbrales" que no gobernaba la alerta real.
- **El panel WireGuard y la topología ya ven los peers de todos los túneles, no solo `wg0` (#713)**: el servidor sondeaba una única interfaz (`WG_INTERFACE`, por defecto `wg0`), así que un gateway con varios túneles solo mostraba los peers de `wg0`. Ahora `WG_INTERFACE` admite `auto` (nuevo default) o vacío para descubrir y agregar los peers de todas las interfaces del router (`wg show interfaces`), y un valor explícito (una interfaz o una lista separada por comas) sigue actuando como filtro, conservando el comportamiento del caso de un solo túnel.
- **Detección y check de `owut` para upgrades de OpenWrt, Fase 1 (#695)**: el servidor puede detectar si un router tiene disponible `owut` (attended sysupgrade) y ejecutar `owut check` por SSH, exponiendo el resultado para revisión en la UI de Actualizaciones por router: si hay una actualización disponible y si la infraestructura ASU (sysupgrade.openwrt.org) puede construir la imagen. Es solo detección + check; `owut download`/`owut install` llegarán en una fase posterior con confirmación explícita. El flujo sysupgrade actual se mantiene intacto como fallback (owut requiere OpenWrt 24.10+; en 23.05 y anteriores no existe).
- **HTTPS nativo opcional para el servidor (#696)**: con `NETPULSE_TLS_ENABLED=1` el servidor escucha HTTPS en un puerto adicional (`NETPULSE_TLS_PORT`, por defecto 3443) **sin tocar el HTTP de `PORT`**, de modo que los agentes y el updater siguen hablando por HTTP y solo la UI/PWA pasa a usar HTTPS. Si configuras `NETPULSE_TLS_CERT` y `NETPULSE_TLS_KEY` se cargan esos certificados (HTTPS válido, necesario para instalar la PWA); si no, se genera un certificado autofirmado en `DATA_DIR` al arrancar para que HTTPS esté disponible sin configurar nada, asumiendo el aviso del navegador (un autofirmado no permite instalar la PWA). Sin ACME.
- **El override manual `attach` ya puede colgar un dispositivo de un router o de un puerto concreto (#690)**: el `parent` solo admitía la MAC de otro device, así que no había forma de anclar un equipo a un AP ni a una boca determinada cuando la inferencia no podía saberlo (NAT, VM sin OUI de hipervisor, cliente callado en un switch que reporta todas las MAC en una boca, recableados). Ahora `parent` acepta tres formas: la MAC de un device (como hasta ahora, backwards-compatible), el id de un router, o `routerId:puerto` para fijar la boca exacta. En la UI el input libre de MAC se sustituye por un selector (routers, sus puertos y dispositivos) que conserva la edición de los overrides existentes con `parent` = MAC.

### Fixed

- **Los mensajes de rearm y de rotación de token explican ya el motivo real en routers sin agente ni SSH (#718, #719)**: al rearmar, la UI colapsaba cualquier error en un "No se pudo rearmar" genérico; ahora distingue entre sin agente registrado, sin acceso SSH, cooldown, router desconocido, dispositivo no OpenWrt, NetGrip y fallo SSH, con mensajes específicos en el idioma del usuario. Y al regenerar el token de un router sin agente (o gestionado por NetGrip), el aviso ya no dice "reinstala el agente": el servidor indica por qué no se pudo aplicar en caliente y la UI aclara que el token queda guardado y se aplicará cuando el agente se instale o se recupere.
- **El sondeo de WireGuard ya no se cae entero si falla una interfaz o el listado (#714)**: con el sondeo multi-interfaz (#713) un solo `wg show <iface> dump` que salía con status 1 (interfaz caída o inaccesible) abortaba toda la agregación y dejaba el panel WireGuard en "inactivo" permanente, logueando "no disponible" en cada tick. Ahora el fallo de una interfaz se salta y se agregan los peers de las que responden; si `wg show interfaces` no está soportado (o falla), se cae al default histórico `wg0`; y si ninguna interfaz responde, el panel muestra el túnel inactivo sin loguear error en cada tick.
- **El feed de alertas ya no muestra español para los tipos que faltaban por migrar (#712)**: los emisores que seguían generando literales sin `type`/`vars` (recuperaciones de agente, router y puerto, acceso SSH perdido/recuperado, handshake de WireGuard, los eventos del beacon del switch, el diagnóstico SFP y el auto-rearme) llevan ahora su slug estable y sus variables, y el frontend traduce el título y la descripción en el idioma del usuario. Los literales se mantienen como respaldo y el dedup/silence (que usan el título) no cambian.
- **Los clientes cableados y callados de un AP puente ya no vuelven a colgarse del router principal (#694)**: la clasificación de los puertos de subida (uplink) se calculaba cada tick solo con las MACs de bridge presentes en ese sondeo, así que un cliente callado cuya brMac ya no estaba en el FDB del gateway acababa atribuido al principal por dos vías transitorias (el FDB del gateway y el fallback ARP, que gana por orden alfabético). Ahora el servidor recuerda los puertos que alguna vez aprendieron la MAC de bridge de otro router (la clasificación de uplink persiste entre ticks y sobrevive a sondeos fallidos), el gateway no pisa la memoria de boca de un satélite en un puerto de uplink, y la memoria de puerto se refresca mientras el dispositivo siga online por ARP/lease aunque no hable por FDB. Además, `GetBridgeFdb` devuelve `nil` ante un fallo de sonda para no sustituir la caché anti-parpadeo por un FDB vacío.
- **Las notificaciones push de alertas se traducen al idioma del dispositivo (#689)**: el payload viajaba con los literales en español, así que un usuario con la app en inglés recibía los avisos en español. Ahora el server añade el slug del tipo y sus variables (`type`/`vars`) y el service worker traduce con el catálogo de la app (`alerts.types.*` / `alerts.hints.*`) según el idioma del navegador, manteniendo los literales como fallback.
- **Los nombres de la topología ya no se montan sobre los iconos (#692)**: los labels de los APs se dibujaban a los lados y chocaban con el abanico de clientes cableados (que sale al oeste) y con los chips wifi; los de los peers WireGuard se montaban sobre su propio icono y el del peer vecino. Ahora ambos van centrados bajo el nodo: el modelo ya excluye el ángulo del label al repartir los chips wifi, así que ese sector queda libre por construcción.
- **El resumen de alertas de la Home ya no muestra "ahora mismo" para todo (#698)**: `AlertItem` (y el aviso de temperatura del detalle de router) pintaban el campo `time` legacy, que el backend rellena con "ahora mismo" fijo en las alertas en vivo; una alerta de ayer seguía diciendo "ahora mismo". Ahora usan `alertRelTime`, que calcula el relativo real desde `ts` y solo cae al string legacy si falta el timestamp.
- **El "Visto" de la flota de agentes ya no oscila (#691)**: el contador de "último push" solo se recalculaba en renders esporádicos (con la llegada de snapshots), así que se congelaba entre actualizaciones y saltaba hacia atrás con cada push del agente (oscilación tipo 39-44-18-23 s). Un único reloj compartido de 1 s alimenta ahora toda la tabla: la celda avanza segundo a segundo y solo cae cuando llega un push realmente nuevo.
- **El hostname de las reservas DHCP se valida y se escapa (#693)**: el `hostname` del endpoint `PUT /api/devices/{mac}/reservation` se interpolaba sin sanitizar en el comando `uci set` que corre por SSH como root en el router; una comilla simple rompía el quoting e inyectaba comandos arbitrarios. Ahora solo se aceptan hostnames DNS (letras, dígitos, guiones y puntos, hasta 253 caracteres; el resto recibe 400 `invalid_hostname`) y todos los valores interpolados en comandos uci -incluidos los rollbacks que re-leen config del router- viajan escapados. La UI manda el hostname solo cuando el nombre del dispositivo es un hostname DNS válido.

## [2.28.21] - 2026-09-10

### Fixed

- **`/api/health` cuenta ahora los SSE de los agentes (#681)**: `sseConnections` solo reflejaba las pestañas del navegador; los agentes conectan por su propio hub y quedaban invisibles (con toda la flota empujando, el health leía 0-1). Se añade `agentSseConnections` (el contador de UI conserva su significado).

## [2.28.20] - 2026-09-10

### Fixed

- **Los clientes callados de un AP puente ya no se cuelgan del router principal (#678)**: cuando un cliente cableado de un dumb AP deja de hablar, su entrada en el FDB del AP caduca y caía al fallback ARP, donde el gateway gana por orden alfabético. La memoria sticky de puerto ahora solo registra bocas locales (nunca el tránsito que el gateway ve por su uplink) y corrige también el router de un dispositivo ya online, sin fabricar presencia; la evidencia fresca de una boca local del gateway sigue mandando.
- **Las curvas de los túneles WireGuard siguen a los nodos (#677)**: las dos primeras curvas peer→Internet estaban fijadas para la posición canónica de Internet, así que al reordenar el mapa (modo edición o el reposicionamiento automático) dejaban de aterrizar en el nodo y cruzaban lo que hubiera cerca. Ahora la curva se calcula siempre con las posiciones reales del peer y de Internet.
- **El agente ya no se atasca con payloads viejos en el buffer (#680)**: tras un corte más largo que la ventana anti-replay, la cabeza de la cola no se podía entregar (401 `stale_payload`) y bloqueaba todo lo que venía detrás durante horas. El agente descarta los payloads caducados en el flush y se recupera en el primer ciclo con conectividad.

## [2.28.19] - 2026-09-10

### Added

- **Paquetes OpenWrt también para x86/64 (#672)**: el agente y el servidor on-router se publican ahora para x86/64 (`.ipk` 24.10 y `.apk` 25.12), y la arquitectura del `.ipk` se deriva del SDK en vez de estar fijada; instalar los paquetes en un OpenWrt x86_64 dejaba de fallar con "Unsupported architecture".

### Fixed

- **El traductor del navegador ya no destroza los hostnames (#666)**: la página declaraba siempre `lang="es"` aunque la UI estuviera en inglés, así que el navegador ofrecía traducirla y el traductor reescribía también los datos (p. ej. "crowed-pixeltab" → "crowded-pixeltab"). El documento declara ahora el idioma activo y los valores de red (hostnames, IPs) van marcados `translate="no"` para que queden intactos aunque la traducción esté activada.
- **Las alertas se muestran en el idioma del usuario (#671)**: los textos del feed (título, descripción y sugerencia) los generaba el servidor en español y un usuario con la app en inglés los veía mezclados. Los eventos llevan ahora el slug de su tipo y sus variables, y el frontend los traduce por clave en el idioma activo (con los literales del servidor como respaldo). Migrados los 13 tipos con slug: dispositivo desconocido, router offline, agente caído (y su variante SSH), agente desactualizado, firmware, Internet caído, velocidad WAN lenta, temperatura alta, señal débil, port flapping, ghost port y enlace degradado. Las notificaciones push de las alertas urgentes siguen en español por ahora (seguimiento aparte).

## [2.28.18] - 2026-09-10

### Added

- **La topología se puede editar para ajustar las distancias (#656)**: un botón **Editar** (solo administrador) entra en modo edición que permite arrastrar routers/APs, switches o bridges inferidos y dispositivos para acercar o alejar los satélites (lo que cuelga de un nodo lo acompaña). Al guardar, las posiciones se persisten en el navegador y el layout queda **congelado** (ya no se reordena al refrescar); los nodos nuevos se colocan con el auto-layout. Un botón **Restablecer** vuelve al layout automático por defecto.
- **Los hosts de Proxmox se muestran como nodos con sus CTs/VMs anidados (#561, #656)**: el sellado contra la API del cluster creaba los metadatos pero el mapa no anidaba los contenedores bajo su host. Ahora cada host PVE genera su nodo de hipervisor: los CTs se agrupan en grid bajo él con badge +N y enlaces host→CT, y el nodo se dibuja redondo (icono de servidor) con etiqueta "Proxmox · <nodo>"; al arrastrarlo, sus CTs lo acompañan. La tarjeta de un dispositivo gana además un botón discreto "Etiquetar" (admin) que abre el panel de overrides con la MAC precargada, y persiste ~1,2 s al viajar hacia ella para dar tiempo a pulsarlo.

### Fixed

- **Los hosts por cable de un punto de acceso puente (dumb AP) ya se atribuyen al AP, no al router principal (#656)**: cuando un nodo como un dumb AP (sin WAN, `br-lan` puentado a la LAN principal) tiene clientes conectados por cable a sus bocas, el router principal también los ve en su FDB porque comparten el mismo segmento L2. La reconciliación descartaba esas MACs del satélite y las colgaba del router principal. Ahora una MAC que el satélite aprende en una boca local que no es su uplink se atribuye a ese satélite (la boca física es la evidencia más específica); el uplink sigue excluido como tránsito y los routers con agente propio conservan su fuente específica. Además, el orden de los dispositivos es ahora determinista (por MAC), lo que evita que los iconos del mapa salten de posición al refrescar.
- **Los dispositivos callados ya no saltan del switch inferido al que están cableados (#656)**: las entradas del FDB caducan a los ~5 min sin tráfico, así que los equipos de AV (TV, receptor, shield…) perdían su evidencia de puerto entre refrescos y el mapa los re-anclaba al router principal hasta que volvían a hablar. El servidor recuerda ahora la última boca real donde se vio cada MAC (30 min de memoria, solo como respaldo del FDB actual) y conserva su atribución de puerto mientras el dispositivo siga conectado.
- **El tráfico del tooltip de un dispositivo en la topología ya no muestra todos los decimales (#656)**: se formatea con la misma convención que el resto de la app (1 decimal a partir de 1 Mbps, 2 por debajo). El toggle "Flujo" del header desaparece: la animación sigue el ajuste "Reducir animaciones" (y el reduce-motion del sistema).

## [2.28.17] - 2026-09-09

### Fixed

- **Un router OpenWrt ya no cae en falso "host key changed" al sondearlo (#651)**: el descubrimiento (openssh con `accept-new`) registraba en `known_hosts` solo la host key que negociaba (ed25519), pero el sondeo Go negocia otra (ecdsa/rsa) con el mismo servidor; un host con varias host keys daba un falso "ssh key changed" y exigía un re-onboard sin motivo. Ahora el descubrimiento pinea todas las host keys del router (ed25519, ecdsa y rsa), de forma que el sondeo siempre encuentra la suya sin debilitar la protección anti-MITM: si el router cambia todas sus claves (reflash), la detección de "host key changed" sigue intacta.

## [2.28.16] - 2026-09-09

### Added

- **Los peers WireGuard se etiquetan por su nombre configurado en OpenWrt (#663)**: en la topología, los peers WireGuard que no estaban ya mapeados a un dispositivo NetPulse se muestran ahora con el nombre legible de la descripción UCI del peer (prioridad: nombre del dispositivo NetPulse → descripción UCI → IP del túnel), en lugar de la IP cruda del túnel. El sondeo lee `wg show dump` y `uci show network` en una sola sesión SSH (con marcador de separación) y conserva el estado de un túnel caído.

### Fixed

- **Un router OpenWrt nativo ya no aparece como "Managed switch" en la tabla de dispositivos (#660)**: la columna Role distinguía solo gateway y "solo agente", y el resto caía en "Managed switch"; ahora se basa en el tipo del dispositivo y muestra "OpenWrt" para los routers nativos (agente SSH), dejando "Managed switch"/External para los sondeados por SNMP.
- **El switch sondeado por SNMP ya no pierde el historial de tráfico ni los dispositivos conectados (#661)**: el path SNMP calculaba los contadores de bytes y la tasa por puerto pero nunca los persistía, así que la "historia de tráfico" del switch quedaba vacía aunque el sondeo leyera los datos (vía `recordPortSamples`, la misma ruta que SSH/agente). Además, el FDB ya no descarta las MACs cuyo índice no resolvía a un puerto conocido (antes el switch mostraba 0 dispositivos pese a tener clientes) y se añade un fallback a la tabla Q-BRIDGE para los switches que solo la exponen. La tarjeta de la flota pinta ahora el tráfico agregado del switch en bps, y la gráfica de puertos de un switch SNMP usa bps (los beacons sin contadores de bytes siguen en fps).

## [2.28.15] - 2026-09-09

### Added

- **La gráfica de tráfico de los puertos muestra frames/s cuando el dispositivo no mide bytes (#641)**: los agentes beacon de switches RTLPlayground (KP-9000) solo reportan contadores acumulados de tramas, no bytes. El servidor deriva ahora frames/s de esos contadores en los tres niveles (raw, 5m, diario) y la tarjeta de Puertos del detalle los pinta como fps en lugar de bps para las fuentes sin contadores de bytes. Una gráfica de puerto de un switch gestionado deja de aparecer "sin datos" y muestra su tráfico real.
- **El detalle y la flota muestran el desglose real de clientes por banda (#645)**: cada tarjeta de router (y el detalle) indica sus clientes online por banda (2.4/5/6 GHz y cable) calculado en el servidor con la misma fuente que el total. Solo se pintan las bandas con clientes, así un switch sin radios wifi ya no muestra bandas a 0.
- **El servidor sondea la consola del switch RTLPlayground para firmware, uptime y MAC (#639)**: los agentes beacon de tipo RTLPlayground exponen ahora la versión de firmware real, el tiempo de actividad y la MAC del switch, leídos de su consola HTTP, y se muestran en la tarjeta del router.

### Fixed

- **El tráfico de los puertos de un switch beacon ya no se ensucia con ceros (#642)**: el push del agente intercalaba muestras a 0 con las buenas del beacon. Ahora las fuentes externas solo persisten sus contadores reales, así las series de los puertos quedan limpias.
- **El detalle de un switch gestionado ya no pinta sus puertos dos veces (#644)**: la tarjeta de chasis con LEDs de salud (front panel) duplicaba a la de Puertos Ethernet con las bocas RJ45. Se eliminó el front panel del detalle: la tarjeta de puertos ya muestra el estado, la salud y el historial por puerto.
- **La tarjeta de un switch sin throughput en bps ya no muestra la línea de tráfico 24h plana (#648)**: para fuentes que solo reportan tramas por puerto, el mini-gráfico de tráfico de la tarjeta se deriva ahora de los frames/s de sus puertos en lugar de la tabla de bps (que siempre estaba vacía para ellos).

## [2.28.14] - 2026-09-08

### Fixed

- **El plan de canales no contaba la propia malla como interferencia ni sugería un bloque que cruzara a DFS (#631)**: los BSSID de los APs de la propia red ya no se puntúan como vecinos (se excluyen por prefijo MAC de los routers monitorizados), y los canales candidatos se validan contra el ancho de la radio: a 40/80/160 MHz solo se ofrecen bloques que no entran en canales DFS (52-64, 100-144). Evita recomendar un canal que ya usan los satélites de tu malla o un bloque de 80 MHz que cruce a banda DFS.
- **El rearm ahora recupera un agente en 401 por token desincronizado (#630)**: si reiniciar el proceso no hace que el agente vuelva a empujar, NetPulse regenera el token y lo aplica en el propio router (reescribe el `.env` + reinicia) sin reinstalar. Además, la rotación de token en un reinstall es atómica: si el SSH falla, el servidor restaura el hash anterior, así el agente no se queda empujando un token que ya no se acepta (401 eterno).

## [2.28.13] - 2026-09-08

### Added

- **Botón de desinstalación del agente (#624)**: en routers con poco espacio libre (p. ej. UniFi 6 Lite) el `reinstall` no cabía; ahora hay una acción "Desinstalar" que retira el agente limpio (detiene/deshabilita el init, borra binario, `.env`, watchdog y cron).
- **Rotación del token del agente en caliente**: al regenerar el token de un dispositivo en Ajustes, NetPulse ahora lo aplica en el propio router por SSH (reescribe `/etc/netpulse-agent.env` y reinicia el servicio), así el dispositivo sigue reportando **sin reinstalar**. El one-liner de instalación solo se necesita cuando el router no es alcanzable por SSH.
- **Autodetección de la imagen de firmware (#629)**: en Actualizaciones, NetPulse resuelve la imagen del router a partir de su propio firmware (`board_name` + `target` + `version`) consultando el índice de descargas de OpenWrt y **prerrellena** la URL y el checksum, con un botón "Autodetectar imagen". Si no se puede resolver, se mantiene la entrada manual.

### Changed

- **Ajustes rediseñados a una columna (#627)**: la página de Ajustes pasa a una columna única con un índice fijo que te sigue al hacer scroll (scroll-spy); cada tarjeta (Apariencia, Datos y umbrales, Servicios, Red, Integraciones, Administración, Cuenta, Acerca de) ocupa el ancho completo y es más manejable. La tarjeta Apariencia muestra previews reales del tema (claro/oscuro/sistema) y la paleta en dos columnas; el test de velocidad WAN se ejecuta real desde el servidor y rellena descarga/subida en su sitio. Los toggles de Laboratorio se muestran individuales (Orquestación, Canales, Actualizaciones) al activar Labs.

### Fixed

- **Los botones de copiar mostraban la clave i18n cruda (#628)**: los botones de copiar token/huella de la tarjeta de adopción usaban `common.copy`, una clave inexistente, así que el tooltip mostraba literalmente `common.copy`. Añadida la clave `common.copy` ("Copiar"/"Copy").

## [2.28.12] - 2026-09-07

### Added

- **Puerto SSH configurable por router (#605)**: varios routers exponen su dropbear en un puerto distinto de 22. Ahora cada router admite un `ssh_port` (formulario de alta/edición en Ajustes) y todo el camino SSH del servidor (pool, sondeo, acciones, orquestación, rearm, instalación del agente y descubrimiento del gateway) usa `host:puerto`. Sin puerto configurado se sigue usando 22.
- **Matriz de itinerancia agrupada por dispositivo (#600)**: en WiFi Roaming → Matriz, las columnas se agrupan por punto de acceso (nombre) con una fila de cabecera que etiqueta cada banda (2.4G/5G), en lugar de una columna suelta por AP-banda.

### Changed

- **802.11r: nombres y exclusión (#601)**: el título de la sección pasa de "Por router" a "Por AP", la columna "Router" a "Dispositivo", y los equipos sin radios (p. ej. el gateway) ya no aparecen en el detalle por router. Además, al añadir un router por descubrimiento ya no se usa el modelo de hardware como nombre (se usa el hostname), así la UI muestra nombres de dispositivo en lugar de modelos en toda la app.
- **Análisis de canales: ancho del canal propio (#602)**: la fila de la red propia en la tabla muestra el ancho de canal (`· N MHz`) junto al número de canal, cruzando con el channel-plan del router.

### Fixed

- **La UI se quedaba en negro al conectarse un cliente WireGuard (#592)**: el servidor envía el tipo de peer como texto libre y usa `desconocido` cuando no hay tipo mapeado; la tarjeta de WireGuard de la Home construía el icono con `PEER_ICONS[peer.type]` sin fallback, así que un peer `desconocido` (o no mapeado) producía un icono `undefined` y React crasheaba ("Element type is invalid") en cuanto un cliente WireGuard se conectaba (o al abrir la UI desde él). Se añade `desconocido` a los mapas de iconos y un fallback.

## [2.28.11] - 2026-09-07

### Fixed

- **El agente degradaba el WiFi de los APs (#591)**: lanzaba un `iw dev scan` (scan activo que saca la radio del canal) en cada sondeo completo, es decir cada ~30-37 s por dispositivo (medido en la tabla de scans). En puntos de acceso eso provoca desconexiones de dispositivos IoT y pérdida de señal. Ahora el scan se ejecuta como mucho cada 10 minutos, tras el arranque, o de inmediato cuando el servidor pide un refresh por SSE. La versión de agente embebida sube a 2.26.12 para que la flota se actualice. Se corrige además un test flaky de orden de mapa en `TestParseUsteer` que rompía el CI.
- **El re-onboard SSH auto-aceptaba claves cambiadas (#603)**: ante una clave de host distinta en un host conocido, el pool renovaba `known_hosts` en silencio (accept-new con refresh), lo que anulaba la protección MITM. Ahora la conexión se rechaza y el router se marca como `unreachable/hostKeyChanged`; un admin debe confirmar el re-onboard explícitamente (nuevo endpoint `POST /api/routers/{id}/accept-host-key` y botón en el detalle del router), que borra la entrada y vuelve a hacer TOFU en el siguiente sondeo. El tipo de clave registrado es el que presente el dropbear del router (ssh-rsa en nuestra flota OpenWrt), no se fuerza RSA.

## [2.28.10] - 2026-09-07

### Fixed

- **El total de RAM del detalle de router siempre salía como 512 MB (#590)**: el caption "X MB usados de Y MB" se calculaba con el resolver de extras de demo (cuyo fallback para cualquier router desconocido es la entrada demo con 512 MB) aunque se estuviera en live. Ahora usa el `ramMb` real que devuelve el backend (`/api/routers/{id}`).

### Added

- **Panel de rendimiento con historia real en live**: el detalle de router ya mostraba las series reales (1h/24h/7d de cpu/ram/temp agregadas por el server) pero el front las ignoraba y pintaba la serie sintética de demo (siempre "picaba" a las 21:00 y partía del valor actual con ruido). Ahora, en live, las tres curvas usan la historia real por rango; la demo conserva su serie canónica. Sin historia todavía (router recién dado de alta) se muestra un punto con el valor actual sin romper el panel.

## [2.28.9] - 2026-09-06

### Changed

- **La tarjeta del gateway en "Dispositivos" se identifica por rol, no por id de demo (#597)**: antes detectaba el gateway con el id demo `flint2`, así que en modo live la tarjeta nunca recibía el tratamiento de router principal. Ahora usa `roleBadge Principal`, igual que el detalle del router, y el subtítulo muestra el `model` real del dispositivo (se elimina el literal "GL.iNet Flint 2 · GL-MT6000" tanto de la tarjeta como de la cabecera de detalle). Se elimina también la clave de traducción `msToGateway` (quedó sin uso tras quitar el footer en #593).

## [2.28.8] - 2026-09-06

### Fixed

- **Las tarjetas de "Dispositivos" marcaban a todos los routers como "Gateway principal" (#593)**: el footer de cada `FleetCard` pintaba la etiqueta del gateway siempre que la latencia al gateway no estuviera disponible, y en modo live esos extras nunca llegan (solo la demo los rellena), así que la etiqueta salía en todas las tarjetas, incluidos APs y switches. Ahora la indicación es una **pill verde "Puerta de enlace"** junto al nombre, visible solo en la tarjeta del router con `roleBadge Principal` (el gateway real), y se elimina la fila del footer con el texto y el enlace "Ver detalle" (toda la tarjeta ya es clicable).

### Changed

- **Copy en español sin anglicismos**: las cadenas visibles pasan de "gateway" a "puerta de enlace" (pill de tarjeta, "Estado de la puerta de enlace", enlaces y latencia en el detalle de AP, captions de AdGuard/reserva/aviso, copy de Orchestration y tooltip vía Internet). El texto en inglés no cambia.

## [2.28.7] - 2026-09-06

### Fixed

- **Colisión de nombres de los `.apk` en la release (#573, fix #586)**: se construía el `.apk` con dos targets (`qualcommax/ipq807x` y `armsr/armv8`) que generaban el **mismo nombre de fichero** (sin el arch), así que en el upload (`--clobber`) solo sobrevivía uno. Ahora se publica un **único `.apk` `aarch64_generic`** (target `armsr/armv8`), instalable en aarch64 genérico y en cortex-a53; el `.ipk` cortex-a53 se mantiene para opkg. (Nota: fix al workflow de empaquetado OpenWrt, sin cambio de código runtime.)

## [2.28.6] - 2026-09-06

### Fixed

- **Los instaladores no parseaban el tag de la release correctamente (#564)**: `install.sh`, `install-agent.sh` y `install-collector.sh` resolvían `releases/latest` con un corte posicional (`cut -d'"' -f4`); cuando GitHub devuelve el JSON minificado en una línea, el campo 4 es la URL de la release, no el tag, y la descarga apuntaba a una URL inválida. Ahora extraen `tag_name` por nombre (`grep -oE`). El instalador además informa de su propia versión.
- **El servidor no encontraba el fichero de leases de dnsmasq en ubicaciones no estándar (#568)**: el fichero se leía siempre de `/tmp/dhcp.leases`; ahora se resuelve vía UCI (`dhcp.@dnsmasq[0].leasefile`) con fallback, y aplica al agente y al sondeo SSH.
- **El SSH al gateway fallaba por host-key (#567)**: el probe de discovery (ssh del sistema) y el pool (librería Go) negocian un algoritmo de host-key distinto y comparten `known_hosts`; ante una clave conocida pero distinta el pool rechazaba (protección MITM) y dropbear veía "Exit before auth". Ahora re-onboarda con aviso (accept-new con refresh), acorde al modelo de confianza de una LAN self-hosted.
- **Se mostraba un timezone hardcodeado y firmware "actualizado" en falso (#566)**: la tarjeta de información del router mostraba `Europe/Madrid` y una pill "actualizado" antes de tener datos reales. Ahora usa el timezone del router si existe (si no, `—`) y oculta la pill de firmware sin datos reales.

### Added

- **Apk genérico aarch64 (#573)**: se publica un `.apk` con arch `aarch64_generic` (target `armsr/armv8`) además del `aarch64_cortex-a53`, para routers aarch64 fuera de cortex-a53 (antes `apk add` fallaba con `uninstallable arch`).
- **Elección honesta agente nativo vs NetGrip (#570)**: la sección de agentes explica ambas opciones (descripción corta, puerto 8090 de NetGrip, recomendación) para routers OpenWrt sin agente. NetPulse no instala NetGrip: la elección se hace al alta.
- **Mensaje honesto de "sin tráfico por cliente" (#574)**: el detalle de dispositivo indica que los clientes por cable necesitan nlbwmon (los WiFi usan hostapd), y se documenta el caveat de RAM de nlbwmon.

### Other

- **#569**: rearmado de un agente NetGrip stale reiniciando el servicio netgrip (PR de la otra sesión, mergeada).

## [2.28.5] - 2026-09-06

### Fixed

- **El "copy command" para instalar un agente no era ejecutable (#571)**: la app generaba el one-liner con opciones separadas por espacio (`--binary /tmp/netpulse-agent ...`), pero el instalador solo aceptaba `--opt=value`, así que abortaba en la primera opción con `opción desconocida: --binary` y nunca llegaba al paso SSH. El instalador ahora acepta tanto `--opt value` como `--opt=value`.
- **El instalador no usaba la llave SSH del servidor (#572)**: `install-agent.sh` hacía `ssh root@IP` sin identidad explícita; si el router solo autoriza la llave que genera NetPulse (la que muestra Ajustes), el SSH fallaba aunque `ssh -i <llave> root@IP` funcionara. Ahora se acepta `--ssh-key <ruta>`, se reenvía con `-i` a todos los `ssh`/`scp`, y el copy-command la incluye automáticamente.

## [2.28.4] - 2026-09-05

### Added

- **Identificación de hosts Proxmox y sus contenedores vía la API del cluster (#561)**: el detalle de Dispositivos y la topología ahora sellan correctamente los hosts de Proxmox VE como **hipervisor** y sus CTs/VMs como **contenedores** colgados de su host, con nombres e IPs reales. La heurística de red (FDB/OUI) no podía deducir la relación contenedor→host cuando un puerto del router mezcla dispositivos o los CTs usan MACs no estándar; la relación vive en el cluster. La integración es de **solo lectura** (token API con privilegios de auditoría, `PVEAuditor`) y se configura en Ajustes > Proxmox VE (URL del cluster + token). Nota: en PVE 9.x los privilegios de un token no se editan desde la UI; se asignan por CLI (`pvesh set /access/acl -path / -roles PVEAuditor -tokens "usuario@realm!token"`).

### Changed

- **CI: Node 24 (Active LTS Krypton) y `.nvmrc`/`engines` fijados (#542, #560)**: los workflows usan Node 24 y el repo declara la versión para reproducibilidad.

## [2.28.3] - 2026-09-05

### Added

- **Tráfico por cliente en vivo (#551)**: el detalle de un dispositivo ahora muestra su tráfico real (actual, total y gráfico por rangos 24 h / 7 d / 30 d) cuando la fuente del router lo reporta. Por router la fuente preferente es **nlbwmon** (cubre cableados y todo lo que enruta); si no está disponible se usan los **contadores por estación de `ubus hostapd get_clients`** (`bytes.rx/tx`, clientes wifi asociados a ese AP), que el agente ya reporta. La store de ancho de banda por cliente (creada en el #337/#357) queda cableada de extremo a extremo: ingesta por deltas con rollups que calculan tasas reales (antes dejaban los bps a 0), API `GET /api/devices/{mac}/traffic` y tasa actual por cliente en el overview. Nota: los clientes cableados del gateway no tendrán tráfico hasta que su pusher (NetGrip) emita la sección `clientBw`; en un router con agente NetPulse y nlbwmon instalado queda cubierto todo.

### Changed

- **Análisis de canales rediseñado al estilo LuCI (#542, #545, #557)**: una gráfica por banda (2.4 GHz y 5 GHz) para que el hueco de frecuencia y el solape de etiquetas de canal desaparezcan; eje X con slots de canal uniformes por banda; el selector de router muestra todos los disponibles (primero los que escanean) y avisa cuando uno no reporta escaneos (NetGrip); se ignora el ruido por debajo de -90 dBm. Consolidado aquí al revisar el histórico entre v2.28.2 y main.

## [2.28.2] - 2026-09-05

### Added

- **Análisis de canales: eje X con todos los canales de la banda y red propia visible (#542, #554)**: la gráfica muestra cada canal de la banda activa (2.4 GHz: 1-13; 5 GHz: UNII-1..4) aunque esté vacío, como el análisis de LuCI; la red gestionada se dibuja como una montaña violeta en su canal en uso a -25 dBm (no aparece en los escaneos externos); y se muestra una sola banda a la vez (selector 2.4 GHz / 5 GHz, sin "Todos").

### Fixed

- **La reserva DHCP se escribe en el router que sirve el lease, no siempre en el gateway (#537)**: las acciones de reserva (GET/PUT/DELETE /api/devices/{mac}/reservation) apuntaban siempre al gateway global. En una LAN separada cuyo DHCP lo concede otro router (p. ej. un AP/lab con su propio dnsmasq, como rt-lab en 192.168.2.x) la reserva acababa en el gateway equivocado. Ahora el servidor resuelve el router que reportó el lease de esa MAC (el dnsmasq que se la concedió) y escribe allí; si no hay lease conocido cae al gateway, como antes. El bloqueo de dispositivo ya apuntaba al router de atache.

## [2.28.1] - 2026-09-05

### Fixed

- **El sondeo SSH ya no satura APs de bajas prestaciones (#550)**: el servidor, cuando sondea un router por SSH (sin agente), seguía usando el par de comandos previo al #373: clientes por `iwinfo assoclist` y resumen de radios por `iwinfo` en cada tick de 5 s. En un AP de un solo núcleo (p. ej. Archer A7 v5) eso disparaba la carga. Ahora el sondeo SSH replica el fix que el agente tiene desde #373: clientes vía `ubus hostapd get_clients` (autoritativo incluso con un AP vacío, sin caer a iwinfo), iwinfo solo en una pasada combinada como fallback, y el resumen de radios cacheado 5 minutos en vez de refrescarse en cada poll.

## [2.28.0] - 2026-09-05

> **Nota de versionado**: las releases 2.26.13 y 2.26.14 no llegaron a
> publicarse como releases de GitHub (un symlink `app/node_modules` commiteado
> por error rompía goreleaser con "dirty state"). Su código está en main y se
> consolida aquí, en la **v2.28.0**.

### Added

- **Upgrades de firmware programados y desatendidos (#494)**: además de lanzar un upgrade al momento, ahora se puede programar para una hora concreta (p. ej. de madrugada). El router muestra "Programada para <hora>" con opción de cancelar; el servidor la dispara solo cuando toca, reutilizando exactamente el mismo flujo validado del manual (validación de imagen ASU, backup pre-upgrade y flash, todo en el agente). El flujo manual no cambia.
- **Descubrimiento de dispositivos cableados por tabla ARP (#507)**: los hosts con IP estática (sin lease DHCP) que no se ven por WiFi ni por FDB ahora aparecen como dispositivos cableados mientras el router los tiene en su tabla ARP (el agente ya la recogía; antes solo servía para rellenar la IP de dispositivos conocidos). Solo IPv4 por ahora; aparecen mientras están activos y desaparecen al envejecer la entrada (sin persistencia, lista sin huérfanos).
- **Manual de usuario por área y menú (#418)**: `docs/manual.es.md` y `docs/manual.en.md`, una sección por pantalla de la app con qué muestra, qué datos necesita, cómo leerla, las decisiones de diseño relevantes y procedimientos paso a paso, enlazados desde el README.

### Fixed

- **El apagado se colgaba hasta TimeoutStopSec cuando un sondeo SNMP/SSH lento bloqueaba el tick del poller (#481)**: `Stop()` esperaba indefinidamente al tick en curso. Ahora espera como mucho 15 s (loggea si se rinde) y el proceso continúa el cierre.
- **Acciones de dispositivo (reserva IP + bloqueo) endurecidas (#439)**: resolución del router objetivo fiable (basada en configuración), las reservas detectan conflictos de IP (409) y son idempotentes, el bloqueo usa una regla de firewall con nombre determinista y las escrituras son transaccionales con rollback si el reinicio del servicio falla. Validado en producción y documentado en el manual.
- **Release pipeline**: se elimina el symlink `app/node_modules` del repositorio (rompía goreleaser en cada tag) y se ignora explícitamente.

## [2.26.14] - 2026-09-04

### Fixed

- **Acciones de dispositivo (reserva IP + bloqueo) endurecidas y con tests (#439)**: la funcionalidad (reservar IP estática en el DHCP del gateway y bloquear/desbloquear el acceso de un dispositivo por MAC desde su ficha de edición) se ha endurecido: la resolución del router objetivo es ahora fiable (basada en la configuración, no en heurísticas); las reservas detectan y rechazan conflictos de IP (409) y son idempotentes; el bloqueo usa una regla de firewall con nombre determinista; y todas las escrituras son transaccionales con `uci commit` como límite atómico y rollback si el reinicio del servicio (dnsmasq/firewall) falla - nunca se deja una configuración a medias. 23 tests nuevos con SSH simulado.

## [2.26.13] - 2026-09-04

### Added

- **Upgrades de firmware programados y desatendidos (#494)**: además de lanzar un upgrade al momento, ahora se puede programar para una hora concreta (p. ej. de madrugada). El router muestra "Programada para <hora>" con opción de cancelar; el servidor la dispara solo cuando toca, reutilizando exactamente el mismo flujo validado del manual (validación de imagen ASU, backup pre-upgrade y flash, todo en el agente). El flujo manual no cambia.
- **Descubrimiento de dispositivos cableados por tabla ARP (#507)**: los hosts con IP estática (sin lease DHCP) que no se ven por WiFi ni por FDB ahora aparecen como dispositivos cableados mientras el router los tiene en su tabla ARP (el agente ya la recogía; antes solo servía para rellenar la IP de dispositivos conocidos). Solo IPv4 por ahora; aparecen mientras están activos y desaparecen al envejecer la entrada (decisión: sin persistencia, lista sin huérfanos).

### Fixed

- **El apagado se colgaba hasta TimeoutStopSec cuando un sondeo SNMP/SSH lento bloqueaba el tick del poller (#481)**: `Stop()` esperaba indefinidamente al tick en curso. Ahora espera como mucho 15 s (loggea si se rinde) y el proceso continúa el cierre; el tick ya termina solo por los timeouts del cliente SNMP.

## [2.26.12] - 2026-09-04

### Fixed

- **El plan de canales mostraba un score absurdo (9223372036854775807) o nada (#518)**: cuando el canal actual del router era DFS (52/100/112/116...), no estaba en la lista de canales candidatos (solo no-DFS) y el score del canal actual quedaba sin calcular, pintando el valor máximo de un entero de 64 bits. Ahora el score del canal actual se calcula siempre (es informativo), aunque el canal no sea recomendable. Además, el mensaje de "sin escaneos" explica ahora que los routers con NetGrip no escanean vecinos y orienta a seleccionar un router con el agente NetPulse.
- **El aviso de un intento de actualización de firmware fallido quedaba para siempre y no se podía cerrar (#519)**: un fallo antiguo (p. ej. "agent not connected" de un incidente pasado) seguía mostrándose aunque el router ya estuviera sano y en la versión objetivo. Nuevo botón "Descartar aviso" en la tarjeta (endpoint `DELETE /api/firmware-upgrades/{routerId}/failure`, que solo borra intentos terminados; un upgrade en curso nunca se toca). De paso, se arregló un fallo latente por el que los upgrades en curso no aparecían en la lista (el escaneo de columnas NULL fallaba en silencio).

## [2.26.11] - 2026-09-04

### Added

- **Test de velocidad WAN periódico (#511)**: medición real de bajada, subida, latencia y jitter (pérdida de paquetes donde el servidor la aporta) contra speedtest.net desde el host del servidor, con programación configurable (6/12/24 h o ejecución manual), historial en SQLite con retención anual, porcentaje frente al plan contratado (#151), gráfica de los últimos 7 días y botón "Ejecutar test" con progreso en vivo en la tarjeta WAN. Alerta con silencio hasta recuperación cuando la bajada medida queda por debajo de un porcentaje configurable del plan. Configuración en Ajustes, Datos y umbrales.

### Fixed

- **Falso "la actualización falló" en cada actualización con reinicio (#512)**: `update.sh` escribe el marcador de éxito con el SHA completo (40 caracteres, `git rev-parse HEAD`) mientras el comprobador lo comparaba literalmente con el objetivo corto (7 caracteres), así que el reinicio esperado del script (systemd mata su cgroup al aplicar) se registraba siempre como `update_exit_-1` aunque el binario nuevo arrancara bien. La comparación pasa a ser por prefijo y el marcador se trata como la verdad del terreno: si el swap se hizo y pidió reinicio, es éxito; si main avanzó entre la comprobación y la aplicación, se rectifican el historial y el marcador de confirmación post-arranque al SHA realmente instalado.
- **El diálogo de actualización explica los errores en lenguaje humano (#512)**: códigos como `update_exit_-1` se traducen a un texto claro (castellano e inglés); el código técnico queda como detalle de depuración.
- **El porcentaje de RAM del router sobreestimaba el consumo (#513)**: se calculaba con `(total - MemAvailable) / total` y `MemAvailable` es pesimista en sistemas de ficheros ubifs/overlay (cuenta poca caché como reclamable a corto plazo), de modo que un punto de acceso descargado podía marcar en torno al 80%. El agente nativo lee ahora `/proc/meminfo` para enviar la caché de ficheros, y el servidor usa la fórmula clásica que no la cuenta como consumida (paridad con LuCI/htop). El ajuste llega a los routers al actualizar el agente de la flota.

## [2.26.10] - 2026-09-04

### Fixed

- **Descubrimiento de clientes cableados tras puertos con nombres no estándar (#506)**: el agente filtraba las MACs aprendidas en el FDB del bridge con una lista cerrada de nombres de puerto (`lan1`, `wan`, `eth0`...), pensada para excluir los puertos wireless; cualquier puerto físico fuera de esa lista se descartaba en silencio. En el Banana Pi BPI-R4 las jaulas SFP se llaman `sfp-lan`/`sfp-wan` (naming de OpenWrt 25.12+), así que los dispositivos cableados tras el SFP-LAN (p. ej. detrás de un switch no gestionado, con IP estática y sin lease DHCP) jamás aparecían como clientes. El filtro pasa a ser una lista de exclusión: vale cualquier puerto miembro del bridge salvo wireless (`phy*-ap*`, `wlan*`), interfaces virtuales (bridges, túneles, veth, wg, ppp...) y subinterfaces VLAN.
- **La vía `bridge fdb show` filtraba mal las entradas locales (#506)**: cuando el router no tiene `brctl`, el fallback dejaba pasar las entradas locales del bridge (su propia MAC registrada en cada puerto, flag `permanent`); el servidor interpretaba esa MAC propia como un uplink y descartaba TODOS los clientes cableados de ese puerto. Ahora se excluyen las entradas `permanent`, en paridad con la vía brctl.
- **AGENT_VERSION alineada con la release (2.26.10)**: los agentes embebidos en el servidor reportaban 0.2.0, menor que los agentes de la flota instalados desde tarball (2.26.x), por lo que nunca se ofrecía su actualización; a partir de aquí el agente embebido ofrece update a toda la flota anterior.

## [2.26.9] - 2026-09-03

### Fixed

- **La sección de ayuda ocupa el mismo ancho y tamaño que el resto de la app (#503)**: se limitaba a sí misma a 768px y usaba letra pequeña (13px) en pasos, intros y pies; ahora sigue el contenedor estándar (1160px a 1440px de viewport, igual que Inicio) y el cuerpo sube al text-sm de la aplicación.

## [2.26.8] - 2026-09-03

### Added

- **Aplicar el canal recomendado desde el plan de canales (#500)**: el agente reporta la sección UCI de cada radio (radio0/radio1) y la página del plan deja de ser informativa: botón de aplicar por radio con confirmación (canal actual a objetivo y aviso del reinicio de red), progreso y resultado en vivo, y vuelta al canal anterior con un clic en la misma sesión. Los planes viajan por el motor existente (diff explícito: uci_set + commit + reinicio de red), con delegación al executor de NetGrip o SSE al agente. Traducción completa ES/EN de la página (cabecera "Señal", badge de puerta de enlace) y puntuación actual/mejor por radio como contexto.

### Fixed

- **POST /api/plans con diff explícito respondía 201 sin body**: el plan releído de BD llevaba un desired vacío (json.RawMessage("")) cuyo marshal falla y el error se silenciaba; los clientes JSON recibían EOF. El desired vacío se queda nil y writeJSON loguea los errores de codificación.
- **El reporte del apply moría al reiniciar la red del propio router**: aplicar ops como "service network restart" cortaba el enlace del agente justo cuando tocaba reportar el resultado y el plan quedaba "applying" eterno; ahora el agente reintenta el apply-result con backoff durante varios minutos.

## [2.26.7] - 2026-09-03

### Added

- **Sección de ayuda dentro de la app (#484)**: nueva página de guía rápida con recorridos guiados para los cinco flujos que un admin necesita el primer día: primer arranque y contraseña, alta de un router, instalación del agente (el botón de un clic primero y el one-liner con token de pairing como alternativa manual), lectura del plan de canales y upgrade de firmware. Los pasos citan las etiquetas reales de la UI renderizadas como chips y escritas en los mismos ficheros de i18n que la interfaz, de modo que la ayuda deriva junto con ella; sin capturas bitmap, que envejecen mal. Paridad completa ES/EN, ítem de navegación y entrada en la paleta de comandos.

### Fixed

- **CSP permite estilos inline para Radix y framer-motion (#485)**: cada apertura de un diálogo (paleta de comandos incluida) logueaba una violación de Content Security Policy y las transiciones de entrada/salida no se ejecutaban. Radix (posicionado) y framer-motion (transform/opacity) escriben atributos style con valores dinámicos imposibles de hashear, así que `style-src` gana `'unsafe-inline'`; `script-src` sigue estricto (`'self'`) y la app no renderiza HTML controlado por el usuario.

## [2.26.6] - 2026-09-03

### Changed

- **Página de actualizaciones de firmware más segura (#477, con #494 aplazado)**: la lista solo incluye routers OpenWrt/GL.iNet con agente (los switches gestionados y los dispositivos solo-beacon desaparecen de la página), el formulario se prefiere con el modelo y target detectados por el propio agente y arrancar un upgrade exige confirmar el objetivo (versión actual a objetivo, URL de la imagen, verificación sha256 y aviso de reinicio). Los errores de upgrade antiguos de la tarjeta llevan marca de tiempo relativa para que un fallo viejo no se lea como agente caído. Las actualizaciones programadas quedan como seguimiento (#494).

## [2.26.5] - 2026-09-03

### Added

- **Vecinos LLDP en el payload del agente (#489)**: el agente sondea `lldpcli` en su ciclo completo e incluye los vecinos (puerto, chasis, IP de gestión, capacidades, puerto remoto) en el push. Hasta ahora la recolección LLDP solo existía en la vía SSH del server, muerta para routers sondeados por agente (el camino recomendado de instalación), de modo que la topología nunca promovía switches gestionados ni identificaba vecinos en esas flotas. El contrato es explícito: `available:false` cuando lldpd no está instalado (alimenta el hint de la UI), vecinos ausentes si la sonda falla esa ronda (anti-parpadeo como las vitales) y lista vacía honesta cuando no hay vecinos. El parser de `lldpcli` pasa a vivir en `agent/probe` compartido por ambas vías. Nota de red: un switch conforme 802.1D filtra el multicast LLDP, así que los vecinos solo aparecen entre equipos directamente cableados o a través de switches no gestionados.

## [2.26.4] - 2026-09-03

### Added

- **Agente para dispositivos MIPS (#488)**: `netpulse-agent` se compila ahora para `mipsle` (little-endian: MT7621 y el resto de ramips) y `mips` (big-endian: ath79 y demás targets BE), ambos soft-float porque estos SoC no llevan FPU. Llega a los tres caminos: tarballs de release, binarios embebidos en el server (el botón Instalar agente y el reintegro POST-flash sirven el binario correcto) y el instalador de una línea. Como `uname -m` devuelve "mips" para ambos endianness, la detección lee el byte EI_DATA del ELF del sistema (truco busybox-safe sin depender de `od -t`). Los paquetes .apk/.ipk del agente siguen siendo aarch64-only de momento; el one-liner y el tarball cubren MIPS.

## [2.26.3] - 2026-09-03

### Added

- **Changelog humano en el asistente de actualización (#490)**: cuando hay una actualización disponible, el updater consulta el compare de GitHub entre tu versión y la última, y el asistente muestra la lista de commits que entran (sha corto + asunto, lo más reciente primero), cuántos cambios son y un enlace a la comparación completa. Funciona en ambos modos (rolling por SHA, estable por tag), cachea el resultado por par de versiones para no repetir la consulta en cada chequeo de 24 h y degrada sin romper nada si el compare falla: vuelve al cuerpo del commit o a las notas del release, como antes. Las notas de release autogeneradas con un único commit dejan de ser lo único que se ve al actualizar.

## [2.26.2] - 2026-09-03

### Added

- **Instalación del agente en un clic desde la tabla de agentes (#483)**: todo router OpenWrt tiene ahora fila en la página Routers aunque aún no tenga agente, con botón **Instalar agente** que lo registra (crea su token al vuelo) y lo despliega por SSH (binario, config, servicio y watchdog), igual que ya hacía Reinstalar. El listado de agentes expone el hostname del board para no duplicar filas en routers legacy cuyo id de overview difiere del de tabla. El README deja de señalar el menú "Ajustes → Agentes" que no existía.
- **Self-update estable del updater (#482)** y escalado del supervisor: un rearme que no recupera el agente termina en reinstalación completa (#476).

### Fixed

- **Plan de canales WiFi de punta a punta (#475)**: cuatro defectos apilados. El server no cableaba el store (la ruta nunca se registraba: `not_found` y scans descartados); el parser del agente leía `freq: 5260.0` como entero y tiraba todos los BSS; cada push reinsertaba los mismos vecinos y el score desbordaba (recomendaciones con MaxInt64) hasta que la lectura deduplica por BSSID; y la página mandaba el id del overview (`flint2`) mientras los datos viven bajo el slug (`gateway`). Además, `wifi_scans` lleva purga (48 h) y la UI trata `radios/scans` nulos sin romperse.
- **Updater: el kill por reinicio diferido cuenta como éxito (#474)** y el asset `go-latest` se construye en cada commit de main, cerrando el falso "update_exit_-1".
- **Auditación de Dependabot**: las 4 alertas high eran `fast-uri`; cerradas con su bump (#460).

## [2.26.1] - 2026-09-03

### Fixed

- **Cambio de la propia contraseña (#465)**: el formulario de Ajustes llamaba a `PUT /api/auth/password`, un endpoint que no existía en el servidor, así que el cambio nunca funcionaba. Ahora está implementado: verifica la contraseña actual, aplica la política 10..128, invalida el resto de sesiones del usuario y conserva la sesión que pide el cambio. El formulario alinea el mínimo a 10 y lo indica.
- **Botones de copiar sobre HTTP sin HTTPS (#466)**: `navigator.clipboard` no existe en orígenes no seguros (NetPulse se suele servir por `http://<ip>:3000`), así que copiar la clave SSH no hacía nada y el error se tragaba. Helper compartido con fallback a textarea + `execCommand('copy')` para todos los botones de copia, con aviso visible si ambas vías fallan.
- **El desinstalador dejaba el grupo `netpulse` (#467)**: la reinstalación moría con `useradd: group netpulse exists`. Los instaladores reutilizan el grupo si ya existe (`-g`) y los desinstaladores lo borran (`groupdel`), en el server y el collector.
- **El .apk de luci-app-netpulse era un ipk renombrado (#468)**: apk-tools v3 en 24.12+/25.x lo rechazaba con "v2 package format error". El SDK 25.12 genera ahora un paquete v3 firmado real (mismo patrón source-less que el agente); verificado en un router 25.12.5. El asset pasa a llamarse `luci-app-netpulse-<versión>-r1.apk` y el README refleja el patrón nuevo.
- **Las releases desde v2.25.0 no publicaban ningún asset (#469)**: `release.yml` corría los tests Go antes de compilar los binarios de agente embebidos y moría antes de goreleaser (el mismo desorden que #458 arregló en go.yml), así que no había tarballs ni paquetes y los instaladores fallaban. Además, el job package-server de `openwrt-package.yml` leía el tag de un contexto vacío. Con este tag vuelven los tarballs, checksums y paquetes OpenWrt.

## [2.26.0] - 2026-09-02

### Added

- **Apply seguro de configuración con rollback y ownership UCI (#451)**: el orquestador aplica cambios UCI marcando propiedad por integración; si el health check post-apply falla, revierte automáticamente a la configuración previa.
- **Planificación de canales WiFi (#452)**: nuevo panel de channel planning con escaneos pasivos de vecinos (agente) y recomendaciones de canal por radio; endpoints de channel plan e inventario de radios.
- **Actualización de firmware de routers OpenWrt (#453)**: el servidor define un target de firmware por router (URL + SHA256) y envía el comando al agente vía SSE; el agente descarga y verifica la imagen, hace backup de la config con `sysupgrade -b`, flashea y reporta el resultado tras el reinicio mediante un fichero pendiente. UI con progreso y resultado. Validado E2E en un router real (imagen oficial ASU).

### Fixed

- **Flujo del upgrade de firmware (#453)**: el comando SSE viaja como objeto JSON (antes base64 y el agente no podía parsearlo); `finished_at` nullable en el store; inyección del reloj en `NewLive` (panic en `pollRouter`); los endpoints `firmware-progress` y `firmware-result` aceptan Bearer del agente.
- **Watchdog del agente reiniciaba cada 2 min**: `pgrep -x` de BusyBox compara la línea de comando completa y nunca matcheaba `/usr/sbin/netpulse-agent`; sustituido por `pidof`.
- **CI go-server roto desde v2.25.0 (#458)**: los binarios de agente se construyen ahora antes de los tests (`TestOpenArmVariants` los abre) y el binario arm se llama `netpulse-agent-arm`, el nombre que resuelve `normalizeArch` (antes `armv7` era imposible de servir vía `/api/agents/{slug}/binary`).

## [2.25.0] - 2026-09-02

### Added

- **Acciones de router en la tabla y ocultar vitales inexistentes (#445)**: la tabla de routers añade acciones para abrir la web UI genérica y NetGrip; los routers sin métricas de sistema (SNMP/switches/beacon) ya no muestran CPU/RAM/temperatura en 0; las vitales anteriores se reciclan entre pushes parciales del agente.
- **Timeline compacta de actualización de agentes (#446)**: el panel de agentes muestra el progreso del upgrade en una sola línea por agente, con desaparición rápida tras completarse (10 s) o fallar (60 s), evitando que rompa la tabla.

### Fixed

- **Botón "Actualizar agente" persistente tras upgrade (#447)**: `vercmp` ahora compara también el build del sufijo `-N` (`CmpBuild`), de modo que el frontend y el ciclo de upgrade usan el mismo criterio. Un agente con build más reciente ya no se considera desactualizado.
- **Upgrade de agentes OpenWrt fallaba con 404 (#449)**: `agentbin.Open` normaliza `armv7`/`armv7l`/`armhf` a `arm`, `aarch64` a `arm64` y `x86_64` a `amd64`, coincidiendo con los nombres de los binarios embebidos.

## [2.24.0] - 2026-09-01

### Added

- **Asesor de re-anclaje WiFi (#403)**: nuevo panel "Reanclar" en `/roaming` que lista clientes conectados a un AP subóptimo y sugiere un AP mejor según el hearing map. Soporta usteer (preferido) y DAWN como fallback. Incluye endpoints `/api/wifi-reanchor/recommendations` y `/api/wifi-reanchor/{mac}/move`, y ejecuta `del_client` con `ban_time` al aprobar el movimiento.

## [2.23.6] - 2026-09-01

### Added

- **Intervalo de polling SNMP configurable por switch (#414)**: los routers con SNMP activado ahora usan un `snmp_poll_interval` configurable (10-3600 s, default 60) en lugar de sondear en cada tick de 5 s. Se expone en el formulario de edicion del router (Ajustes > Routers) y en `PUT /api/config/routers/:id`.

### Fixed

- **Falsos positivos ghost-port en switches SNMP (#414)**: el `PortMonitor` aplica una histeresis temporal de 5 minutos de silencio real antes de declarar ghost-port en puertos procedentes de SNMP. Ademas, cuando un router SNMP se cachea entre polls, no se re-observa el mismo snapshot, evitando que el contador de polls sin trafico crezca artificialmente.
- **Métricas duplicadas para routers SNMP (#414)**: el poller ya no inserta filas repetidas en `metrics` cuando reutiliza el snapshot cacheado de un switch SNMP.

## [2.23.5] - 2026-09-01

### Fixed

- **El updater ahora protege claves SSH, known_hosts y base de datos durante las actualizaciones (#425)**: `deploy/update.sh` hace copia de seguridad de `data/.ssh/` y de la BD antes de `git reset --hard`; restaura `.ssh/` si git lo elimino; conserva el binario anterior como `.prev` hasta pasar un healthcheck post-reinicio; si el servidor no ve routers/agentes, aplica rollback al binario, claves y BD anteriores y reinicia. Ademas, `sshkey.EnsureKeypair` restaura el ultimo backup disponible si el par de claves desaparece, evitando regeneraciones accidentales.
- **Falso positivo de ghost port tras reinicio del servidor (#405, #406)**: `PortMonitor` inicializa el estado de un puerto desconocido con el trafico observado en la primera muestra, por lo que un contador constante > 0 tras un reinicio ya no se interpreta como "se callo".

## [2.23.4] - 2026-09-01

### Added

- **Aviso cuando aun se usa DAWN para roaming (#426, #427)**: la vista `/roaming` muestra una advertencia si algun router sigue reportando DAWN como daemon de roaming activo, ayudando a completar la migracion a usteer.
- **Deteccion del daemon de roaming activo y anomalias de configuracion (#428, #429)**: el backend detecta si cada router usa `none`, `dawn`, `usteer` o ambos, y senala inconsistencias en la configuracion 802.11r (sin mobility domain, sin R0/R1 key, SSID sin roaming, o mobility domain distinta por SSID). La UI presenta estas anomalias como tarjetas de aviso en `/roaming`.

## [2.23.3] - 2026-09-01

### Changed

- **Migracion del daemon de roaming de DAWN a usteer (#410)**: el backend, agente y frontend ahora usan usteer, el daemon oficial de OpenWrt para client steering. Reemplaza las sondas DAWN por `local_info`, `remote_info` y `connected_clients` de usteer; actualiza las vistas `/roaming` y `/orchestration` y los textos i18n ES/EN; renombra `DawnPanel` a `UsteerPanel` y elimina helpers y tests de DAWN obsoletos.

## [2.23.1] - 2026-09-01

### Fixed

- **Regresion: modo glinet de AdGuard rechazaba host vacio (#423)**: tras el fix de #421, `PUT /api/config/adguard` exigia un host no vacio tambien en modo `glinet`, lo que impedia guardar la configuracion por defecto (router gestionado por SSH sin host remoto). Ahora `glinet` acepta host vacio y devuelve `port: 0`.

## [2.23.0] - 2026-08-31

### Changed

- **Migracion del daemon de roaming de DAWN a usteer (#410)**: el backend, agente y frontend ahora usan usteer, el daemon oficial de OpenWrt para client steering. Reemplaza las sondas DAWN por `local_info`, `remote_info` y `connected_clients` de usteer; actualiza las vistas `/roaming` y `/orchestration` y los textos i18n ES/EN; renombra `DawnPanel` a `UsteerPanel` y elimina helpers y tests de DAWN obsoletos.

### Fixed

- **Puerto de AdGuard Home remoto vuelve a 3000 tras guardar (#420)**: `PUT /api/config/adguard` ignoraba el campo `port` del JSON y solo extraía puerto de la cadena `host`. Como el modo standard envía host y puerto por separado, cualquier guardado terminaba usando 3000. Ahora el puerto explícito tiene prioridad y se persiste correctamente.
- **Clientes sin dirección IP en el panel (#421)**: cuando un dispositivo no aparecía en las leases DHCP del router sondeado (porque el dnsmasq vive en otro equipo), la IP quedaba vacía. El agente ahora incluye la tabla ARP (`/proc/net/arp`) y `buildDevices` la usa como último fallback tras leases y `gl-clients`.
- **Mensajes confusos al expulsar cliente en roaming (#411)**: `KickUsteerClient` ahora recorre todos los routers y continua si un `del_client` falla, en lugar de devolver el error crudo de SSH en el primer intento. Tambien corrige la comparacion de MAC, ya que usteer devuelve las MAC en minusculas en `connected_clients`. El mensaje de error ahora es `could not disconnect from <router>` en vez de `Process exited with status 4`.

### Added

- **Interruptor para desactivar alertas de ghost port (#419)**: nueva variable de entorno `GHOST_PORT_ENABLED` (default `0`). Cuando esta desactivada, el `PortMonitor` no genera alertas de puerto fantasma ni de recuperacion, eliminando los falsos positivos actuales mientras se afinan los agentes.

## [2.22.2] - 2026-08-31

### Fixed

- **Agente no repita contadores de /proc/net/dev congelados (#408)**: cuando `CmdNetDev` falla o tarda en un ciclo, el prober enviaba la muestra anterior como `NetIf`, con un timestamp nuevo. El servidor calculaba deltas de 0 bps y disparaba alertas Ghost port en el único puerto activo. Ahora `NetIf` solo se incluye en el payload cuando el ciclo actual refresca los contadores.

## [2.22.1] - 2026-08-31

### Added

- **Alerta de agente desactualizado (#400)**: nueva alerta consolidada `alert-agent-outdated-<routerID>` cuando un agente (native o netgrip) está por debajo de la última versión disponible. Se recupera automáticamente cuando el agente se actualiza.

### Fixed

- **Cierre del ciclo de upgrade (#401)**: el tracker de upgrades ahora cierra el paso `done` cuando el agente pushea la versión objetivo (antes quedaba en `restarting` hasta el TTL de 3 minutos). La UI refleja el estado `done` inmediatamente.

## [2.22.0] - 2026-08-30

### Added

- **Módulo de orquestación DAWN (#402)**: nueva tarjeta "DAWN" en `/orchestration` para desplegar y alinear la configuración de roaming (802.11k/v/r, mobility domain, shared key, broadcast IP, random_bssid=0) en los APs. El backend probea el estado actual vía SSH, genera un plan declarativo con las ops necesarias, y verifica la malla DAWN tras el apply (`ubus call dawn get_network`). Incluye rollback y i18n ES/EN.

## [2.21.0] - 2026-08-30

### Added

- **Rollback de planes delegado a NetGrip (#397)**: `POST /api/plans/{id}/rollback` ahora delega las ops inversas al executor de NetGrip cuando el router tiene executor token (mismo criterio que el apply), asentando el plan como `rolled_back` vía la máquina de estados existente. El fallback al agente embebido por SSE se mantiene.

## [2.20.0] - 2026-08-30

### Added

- **Delegación de planes a NetGrip (#339)**: si un router tiene un executor token de NetGrip (enviado con el snapshot en #340), `POST /api/plans/{id}/apply` delega la ejecución de las ops a NetGrip vía `POST /api/executor/apply`. Si NetGrip no responde, se mantiene el fallback al agente embebido por SSE.
- **Backups centralizados de snapshots UCI (#340)**: el endpoint `POST /api/config-backup` ahora recibe snapshots gzip desde NetGrip autenticados con el token de agente. Los endpoints de lectura/borrado (`GET /api/config-backup`, `GET /api/config-backup/{id}`, `DELETE /api/config-backup/{id}`) requieren rol admin.

### Fixed

- **Texto seleccionable en el feed de alertas (#393)**: las filas del feed de `/alerts` renderizaban todo su contenido dentro de un `<button>`, y los navegadores desactivan la selección de texto dentro de los botones. La fila pasa a ser un `div role="button"` (Enter/Espacio siguen funcionando) con un guard por movimiento de puntero: arrastrar para seleccionar no despliega la alerta, un click normal sí. Corrige además el anidado inválido de botones (silenciar dentro de la fila).
- **Banner de actualización sincronizado con el check manual (#392)**: el ribbon de nueva versión y la comprobación de Ajustes comparten el mismo estado; ya no divergen tras un check manual.

## [2.19.2] - 2026-08-30

### Security

- El servidor rechaza al arrancar valores placeholder en `AUTH_PASS` y `SESSION_SECRET` (#391).

## [2.19.1] - 2026-08-29

### Fixed

- Añade el tracker de Umami a la landing para registrar visitas (#384).

## [2.19.0] - 2026-08-29

### Added

- **AdGuard Home remoto (#379)**: el ajuste de AdGuard ahora permite elegir entre el modo GL.iNet (en el router) y el modo estándar (instancia remota). En modo estándar se configura FQDN/IP + puerto, y NetPulse se conecta directamente por HTTP a la API /control.
- NetGrip embedded agents are told apart (kind netgrip) in the agents view:
  Estado (active/inactive/not installed) and a new Agente column (NetPulse/
  NetGrip/Externo). NetPulse can update them centrally via the SSE upgrade
  event (NetGrip runs its own self-updater); rearm/reinstall are refused.
- install-agent.sh and the agent apk hand off to NetGrip when detected
  instead of installing the standalone binary; --update-netgrip deploys the
  latest NetGrip release with a downgrade guard.
- Public `agent/runtime` package so the agent can run embedded (used by
  NetGrip).
- Releases now attach the on-box server package (netpulse .apk/.ipk).

### Fixed

- **Caché de DNS con TTL (#376)**: el agente cachea las resoluciones respetando el TTL real, reduciendo latencia y consultas repetidas.
- **UI en inglés sin cadenas españolas (#378)**: el feed de alertas demo ahora es bilingüe y no muestra textos en español cuando la interfaz está en inglés.
- **Documentación del descubrimiento (#375)**: el README explica qué fuentes usa NetPulse para descubrir dispositivos (ARP, DHCP leases, WiFi, LLDP, DNS, OUI).
- Agent no longer burns CPU on iwinfo shell-outs (reported 25% on MT7621):
  clients come from ubus hostapd get_clients, single-pass iwinfo fallback,
  radios cached out of the event path.
- Pre-existing frontend build errors on main (unused vars/imports,
  possibly-undefined palettes) that broke the dist CI job.

## [2.18.0] - 2026-08-28

### Added

- **Alertas inteligentes de puerto (#303)**: `PortMonitor` rastrea transiciones de estado y detecta flapping (>5 transiciones en 10 min). Integrado en las rutas de agente, SSH y SNMP.
- **Alerta puerto fantasma (#307)**: alerta cuando un puerto con trafico estable se queda sin trafico durante 12+ muestras consecutivas. Requiere historico previo para evitar falsos positivos.
- **Alerta enlace degradado (#308)**: alerta cuando la velocidad negociada baja por debajo de la mitad del historico dominante durante 3+ polls consecutivos.
- **Health score por puerto (#299)**: puntuacion 0-100 por puerto basada en estado de enlace (30%), utilizacion (25%), errores (25%) y flapping (20%). Expuesto en la API de detalle del router.
- **Widget panel frontal del switch (#306)**: LEDs por puerto (verde/ambar/rojo/gris) con etiquetas de velocidad e indicadores PoE. Tooltips al pasar el raton. Activo para switches con 8+ puertos. Colapso responsive en movil.

## [2.17.0] - 2026-08-28

### Added

- **Poller SNMP para switches gestionados (#309)**: nuevo paquete `server-go/internal/snmp/` con gosnmp. Sondeo de ifTable/ifXTable (estado, velocidad, contadores, errores), dot1dTpFdbTable (tabla MAC-puerto), sysUpTime/sysDescr. Config SNMP por router (toggle + community + puerto). Integrado en el ciclo de polling junto a SSH/agente.
- **Series temporales por puerto (#302)**: paquete `server-go/internal/portseries/`. Tres tablas SQLite: raw (7d), buckets 5min (1 año), diario (indefinido). Job nocturno de rollup + purga. API `GET /api/routers/:id/ports/:portId/series`. Sparkline SVG en el panel de puerto con selector 24h/7d/30d.

## [2.16.0] - 2026-08-28

### Added

- **Base OUI embebida (#314)**: 39769 prefijos MAC para resolver fabricante de dispositivos en vivo. `Device.Manufacturer` ahora se rellena desde el prefijo OUI en lugar de "Desconocido".
- **Sugerencias accionables en alertas (#310)**: campo `hint` opcional con sugerencia estática por tipo de alerta (agente caído, temperatura alta, WAN caído, etc.). Visible en el feed, push notifications y service worker.
- **Topología LLDP como ground truth (#300)**: los enlaces de infraestructura (router-switch, switch-switch en cadena) usan LLDP como fuente primaria. FDB queda como fallback cuando lldpd no está instalado.
- **Vista VLAN de solo lectura (#315)**: panel colapsable en el detalle del router con tabla de VLANs (ID, puertos, tagged/untagged, PVID) parseada de `bridge vlan show`.
- **Monitorización SFP/DDM (#313)**: sonda `ethtool -m` en el agente + parsing de campos SFP del beacon. Temperatura, voltaje y potencia óptica TX/RX en el detalle de puerto. Alertas por RX < -14 dBm y temperatura > 70 °C.
- **Clasificación por huella DHCP/LLDP (#301)**: el clasificador de dispositivos amplía las reglas de hostname con DHCP vendor class, client-id y capacidades LLDP.
- **Descubrimiento de tipo de dispositivo (#304)**: filtros por tipo y badges en el inventario de dispositivos. La API devuelve `typeCounts` agrupado.

## [2.15.0] - 2026-08-28

### Added

- **Switches gestionados como agentes beacon UDP (#291, #292, #294)**: los switches RTL8372/8373 con firmware RTLPlayground (p. ej. el KP-9000) se integran por un canal UDP propio: beacon de estado cada 30 s (velocidad de enlace y contadores de tramas por boca), datagrama FDB cada 5 min (~600 B, MACs normalizadas al formato canónico) y eventos inmediatos (loop, port up/down, disabled/recovered) que alimentan las alertas. El token del agente se valida igual que el ingest HTTP (kv sha256), con rate limit por IP y estampado de hora en el servidor (el emisor no tiene RTC).
- **Descubrimiento y pareado de switches (#291)**: un switch sin parear anuncia su identidad (modelo + versión de firmware) por broadcast; NetPulse lo lista como candidato y el admin lo configura con un slug y el comando `beacon <ip> <slug> <token>`.
- **Detección de reinicio del switch (#291)**: el contador seq del beacon vuelve a 1 tras un boot; el servidor lo detecta y publica una alerta informativa "Switch reiniciado".
- **Atribución de bocas consciente de la infraestructura (#291)**: los clientes WiFi atribuyen la boca a su AP; los prefijos OUI de virtualización marcan hipervisores con su VM/CT detrás; las etiquetas curadas nombran dispositivos o infraestructura; los satélites ya no adoptan dispositivos aprendidos por su uplink (el switch deja de atribuirse toda la red vista por lan1).
- **Documentación de onboarding (#292/#293)**: `docs/AGENTE-RTL-SWITCH.md` con el procedimiento completo para incorporar switches embebidos.

### Fixed

- **Test beacon con race en CI lenta (#295)**: la consulta a la kv podía ganar al write del goroutine del listener; ahora se espera con deadline.
- **Ventana sin atribución tras reinicios**: el beacon persiste la última tabla MAC conocida, así el arranque restaura los nombres de bocas y clientes al instante.
- **Panel de detalle del AP**: la fila de backhaul/latencia ahora usa la IP real del gateway (192.168.1.1) en vez de un literal del canon demo (192.168.8.1) y ocupa una fila compacta a ancho completo.
- **Las bocas de un switch cableado ya no muestran secciones WiFi vacías** y se mantienen en una única fila horizontal con scroll si no caben.

## [2.14.0] - 2026-08-27

### Added

- **Asistente de actualización multi-paso (#280)**: aplicar una actualización ya no es un botón ciego. El asistente confirma con el changelog real (cuerpo del commit en rolling, notas del release en estable) y un aviso explícito de caída del servicio que hay que marcar; ejecuta con pasos visibles (obtener código, descargar binario, verificar integridad, instalar, reiniciar) alimentados por hitos `STEP:`/`PROGRESS:` del script de update, transmitidos por SSE (`GET /api/update/stream`, admin) con fallback a polling; y recarga la app solo cuando responde un proceso distinto (uptime baseline). La descarga del binario de CI se verifica contra el digest sha256 publicado antes del swap.
- **Sección de flota de agentes en Dispositivos (#284)**: la vista de agentes pasa a ser una sección al final de la página de dispositivos (la ruta `/agents` redirige), con rearmar, copiar comando, reinstalar y **actualizar agente** por fila.
- **Actualización de agentes con progreso en vivo (#284)**: el agente reporta pasos con timestamps (descargando con % cada 5%, comprobando integridad, instalando, reiniciando) que el servidor expone como historia (`upgrade.steps`) y la UI pinta como línea de tiempo; los runs rápidos se resumen ("Actualizado · N pasos · X s").
- **Cola de actualizaciones para agentes desconectados (#284)**: si un agente no tiene su stream SSE conectado, el comando de upgrade se encola y se envía en cuanto reconecta (flush on-connect del hub); la UI lo muestra como "esperando conexión" y lo sigue hasta que resuelve.
- **Verificación de integridad del binario de agente (#284)**: el servidor sirve el binario embebido con cabecera `X-Checksum-Sha256` y el agente comprueba el sha256 antes de hacer el swap (paso "comprobando integridad"); si no cuadra, aborta sin tocar el binario en marcha.
- **Menús renombrados (#284)**: "Routers" pasa a "Dispositivos" y "Dispositivos" a "Clientes" (más preciso: la página lista routers, switches y APs), alineando paleta de comandos, resumen y ajustes.

### Fixed

- **Backoff de reconexión del agente que nunca se reseteaba (#284)**: tras varios reinicios del servidor, los agentes acababan reintentando su stream de comandos cada 5 minutos para siempre, con lo que el servidor solo alcanzaba a los que habían reconectado por casualidad ("upgrade enviado a 1 de 5"). El backoff ahora se resetea tras una conexión establecida.
- **Sección "Novedades" vacía (#280)**: cuando el cuerpo del commit solo contiene trailers de git (Co-authored-by, etc.), la sección de novedades del asistente ya no se renderiza.
- **Upgrades de flota no muestreados (#284)**: al lanzar "Actualizar agentes" se dispara un refresco inmediato de agentes que engancha el sondeo rápido (2 s), en vez de esperar al ciclo de reposo de 30 s con el que un upgrade en LAN ocurría entero sin verse.

## [2.13.1] - 2026-08-25

### Fixed

- **Consolidación de alertas de auto-rearme (#271)**: el supervisor emitía una alerta "Auto-rearme sin recuperación" por cada reintento (cada 10 min), llenando el feed con decenas de copias del mismo incidente. Ahora la primera falla crea la alerta y los reintentos la actualizan (ts/descripción) en su sitio; al recuperarse el agente se cierra el incidente y el próximo fallo crea una alerta nueva.
- **Boca WAN con datos reales de conexión (#276)**: el detalle del gateway muestra en el tooltip de la boca WAN el protocolo (PPPoE), IP pública, puerta de enlace y servidores DNS, sondados en vivo vía `ubus call network.interface.wan status` (cache 60 s).
- **Botón atrás fijo en el detalle de router (#275)**: el botón "Atrás" vivía en la cabecera del detalle y se perdía al hacer scroll. Ahora es una flecha icon-only fija en el topbar (desktop) y en el header móvil, siempre visible en `/routers/:id`.
- **Tooltips de bocas LAN/WAN estilo tarjeta (#276)**: al pasar el cursor sobre una boca se muestra una tarjeta con el dispositivo conectado (nombre, velocidad, MAC e IP); las libres muestran "libre".
- **Topología sin hint engañoso (#276)**: eliminado el texto "clic para ver el dispositivo" de la tarjeta de dispositivo (muchos chips no se pueden clicar porque otros se interponen).
- **Reenvío DNS del módulo AdGuard al puerto correcto (#270)**: dnsmasq reenviaba a la UI HTTP (puerto 3000) en vez del puerto DNS real; ahora usa un puerto DNS dedicado (5353) fuera del 53 para no colisionar con dnsmasq.
- **Test de informe semanal independiente de la fecha (#273)**: los tests usaban semanas ISO fijas y rompían el CI al avanzar la semana actual; ahora calculan las fechas relativas a hoy.

## [2.13.0] - 2026-08-24

### Added

- **Resumen reorganizado (#265)**: tarjeta hero en una sola columna centrada: saludo con el estado debajo ("Tu red está perfecta" cuando todo va bien, o contador dinámico "N alertas importantes" cuando hay penalizaciones), donut de salud a 220 px centrado y fila de stats (latencia, dispositivos) debajo. El contador sale del breakdown existente del healthScore, sin cambios de backend.

## [2.12.0] - 2026-08-24

### Added

- **Módulo WireGuard de orquestación (Fase 10.3, #92)**: despliegue declarativo de peers WireGuard (interfaz wg0 + secciones wgpeer) vía plan/apply/state, healthcheck con `wg show`, rollback automático si el túnel no queda up y protección anti-lockout (nunca borra el peer del admin).
- **Recuperación de agentes caídos desde la app (#245)**: nueva vista de flota de agentes con estados fresh/stale/offline y last-seen, acción de reinstall vía SSH y comando one-liner como fallback.
- **Labels de puertos/VLAN de LuCI como fuente de nombres en topología (#258)**: el agente lee `port_labels`/`vlan_labels` de `/etc/config/luci` y la topología las usa como nombre preferente.
- **Demo**: tracker GoatCounter opcional (`VITE_GC_COUNT`) y nombre propio por defecto en inglés para primeros visitantes.

### Changed

- **CSP endurecida (#212)**: el script anti-black-screen y el splash se externalizan y se elimina `unsafe-inline` de `script-src`/`style-src`.
- **Landing**: animaciones de lightbox y botones (press feedback), reveals restringidos a cards/paneles.
- **Topología**: rings wifi más compactos y cable del host alejado de los APs.

### Fixed

- **SSE (#199, #200)**: limpieza de conexiones por identidad (no mata streams nuevos con el mismo slug) y broadcast no bloqueado por clientes lentos.
- **Backend auditoría (#202-#206, #209)**: race en notifier Close, reintentos de webhook con backoff, fugas/derribos en la pool SSH, poda de presencia sin límite y hash bcrypt dummy válido (sin oráculo de enumeración de usuarios).
- **Paginación (#201)**: `start` negativo ya no causa panic con queries enormes.
- **Reports (#207)**: UpPct semanal clampeado a 100 igual que availability.
- **LLDP (#208)**: `lldpDownUntil` protegido con mutex.
- **Frontend (#141, #172, #183, #187)**: snackbar de instalación PWA, layout mobile de topología, transición con slide entre vistas y rings de topología compactos.
- **i18n de demo (#237, #238)**: idioma forzable en build y nombres propios traducidos al idioma activo.
- **Test de availability**: clampeado el valor esperado para que no dependa de la hora del día.

## [2.11.2] - 2026-08-23

### Added

- **TLS híbrido post-quantum y auto-actualización de agentes** destacados en la landing (X25519MLKEM768, Go 1.24+; self-update por flota).
- **Detalle del router**: campo `lldpAvailable` para señalar cuándo falta `lldpd` en el dispositivo sondeado (requisito para detección de switches gestionados).
- **Empaquetado OpenWrt**: los releases ahora adjuntan `.ipk`/`.apk` del agente y `.ipk` de `luci-app-netpulse` (el workflow no se disparaba por el GITHUB_TOKEN).
- **Alertas de demo localizadas** al idioma activo (estático y modo demo).
- **Mensaje amistoso "solo con backend en vivo"** en Reports/Roaming cuando la demo estática sirve HTML para `/api/*`.

### Fixed

- **Seguridad**: `http.Server` con ReadTimeout/WriteTimeout (SSE exento); `login_attempts` se resetea al expirar el bloqueo; verificación de Origin en mutaciones (CSRF defensa en profundidad); el token de pairing ya no se loguea en claro; `413` real para bodies sobredimensionados; `AUTH_PASS` mínimo 10; el webhook se loguea solo por host; el backup descargable documenta que contiene credenciales.
- **Alerta de dispositivo desconocido**: ya no se re-dispara por cada reconexión (memoria por MAC) ni para dispositivos con hostname conocido.
- **Alertas offline** de dispositivos conocidos se limpian al recuperar la conexión (flapping IPv6).
- **Descubrimiento de links LLDP** por identidad de router (fallback mgmt-IP/nombre) cuando la chassis-MAC difiere de la del bridge.
- **Gateway sin SSH** ya no se muestra como "offline": se distingue de "sin acceso".
- **Topología**: el popup de detalle ya no desaparece antes de clicar.
- **WAN**: el jitter simulado solo actúa en modo demo (no corrompe el chart en vivo).
- **Frontend**: fetch races canceladas (Roaming/Reports), polling con cleanup (applyPlan, banner), NaN en AdGuard card, claves estables en Home, unread coherente, timers limpiados, 401 de `/api/dawn` redirige a login, `noUncheckedIndexedAccess` habilitado.
- **A11y**: tabs WAI-ARIA con navegación por teclado.

### Changed

- El release v2.11.1 ajustó `AGENT_VERSION` para que derive del tag y `httpapi.Version` sea inyectable; este release lo consolida.

## [2.11.0] - 2026-08-23

### Added

- **Firmware objetivo por router**: versión configurable en Ajustes; si el
  firmware instalado no la cumple, NetPulse emite una alerta no urgente, marca
  el router en la lista y penaliza ligeramente su salud. #241
- **Rotación de la clave SSH del servidor**: `POST /api/config/sshkey/rotate`
  (admin) con confirmación en la UI; respalda el par anterior y regenera uno
  nuevo. #242
- **Actualización del agente desde la app**: `updateAvailable` en la lista de
  agentes y botón "Actualizar agente" en el detalle del router; el agente
  descarga el binario nuevo del servidor, lo intercambia y se reinicia solo. #243
- **Reinstalación del agente desde la app**: botón junto a LuCI/SSH que
  repara un agente borrado (p. ej. por una actualización de firmware del
  router) vía SSH: descarga el binario, escribe la config y reactiva el
  servicio, rotando el token. #246
- **Estados de agente diferenciados**: "Agente caído" (registrado pero sin
  respuesta) frente a "Agente no instalado" (router agent-only sin agente),
  ambos en rojo; se expone `router.agentOnly` en el view-model.
- **Roadmap**: Fase 17.12 "Firmware update in-app (labs)".

### Fixed

- **Copiar comando SSH en LAN HTTP**: fallback a `execCommand` cuando la
  Clipboard API no está disponible (HTTP), y el toast solo confirma si la
  copia tuvo éxito.
- **`updateAvailable` coherente**: la versión del binario embebido ahora se
  inyecta por CI con el mismo valor que la versión del agente (antes una
  constante fija que nunca coincidía).

## [2.10.2] - 2026-08-21

### Added

- **Dispositivos de confianza**: nueva allowlist `known_macs` gestionable desde
  Ajustes ("Dispositivos de confianza"). Una MAC registrada nunca dispara la
  alerta "Dispositivo desconocido" y su nombre se usa como alias. Endpoints
  admin `GET/PUT/DELETE /api/settings/known-macs`. #196

### Fixed

- **Falsos positivos de "Dispositivo desconocido"**: la alerta se disparaba
  con los propios routers de la red y con dispositivos ya conocidos cuando el
  sondeo del gateway era lento (su bridgeMAC se colaba como cliente de un AP)
  o el lease DHCP no se resolvía en ese tick. Ahora la bridgeMAC de cada
  router se persiste en `routers.mac` y se excluye siempre, y la alerta de
  desconocido deja de ser urgente (warn informativo, categoría `clients`
  pasa a `all`). #196

## [2.10.1] - 2026-08-18

### Fixed

- **Aviso de actualización sin versión duplicada**: cuando GitHub publica una
  release cuyo nombre coincide con el tag (p. ej. `v2.10.0`), el banner ya no
  muestra "Nueva versión disponible: v2.10.0 — v2.10.0". Ahora solo aparece la
  versión una vez. #191

- **Hint visible en instalaciones estables**: en despliegues que usan
  `install.sh` (modo estable), el banner ahora muestra debajo del mensaje
  "Instalación estable: re-ejecuta install.sh para actualizar", haciendo
  explícito por qué no hay botón "Actualizar" y clarificando el enlace
  "Ver en GitHub" como siguiente paso. #191

## [2.10.0] - 2026-08-14

### Added

- **Eventos offline/online de dispositivos**: el poller registra las
  transiciones de presencia wireless (un dispositivo que deja de verse 3
  ticks seguidos = `offline`; al reaparecer = `online`) con timestamp, router
  y última señal. Nueva tabla `device_events` (retención 30 días) y endpoint
  `GET /api/device-events` con filtros `limit/since/router/mac/state`.
  Permite correlacionar incidentes (qué cayó, cuándo, cuánto tardó en volver).
  #184

## [2.9.6] - 2026-08-13

### Added

- **Historial de actualizaciones**: nueva tabla `update_history` y endpoint
  `GET /api/updates/history` (admin) con el registro de cada apply (cuándo,
  SHA desde/hacia, iniciador, duración, estado). Visible en Ajustes. #159

- **Velocidad WAN contratada**: campo en Ajustes para declarar el ancho de
  bajada/subida contratado (Mbps). Se persiste y el gráfico de tráfico WAN
  muestra una línea de referencia al nivel contratado y la utilización
  ("Pico hoy X % del contratado"). `GET/PUT /api/settings/wanspeed` (admin)
  y `wan.contractDownMbps/contractUpMbps` en el overview. #151

### Changed

- **Readiness checks antes de aplicar actualizaciones**: `GET /api/update/status`
  expone pre-flight checks (disco, git limpio, red a GitHub, sin update en
  curso); la UI bloquea el botón de aplicar si no están listos. #160

- **Confirmación post-update**: tras aplicar y reiniciar, si el commit cambió
  se muestra un aviso de una sola vez "Actualizado a <sha>". #161

### Fixed

- **Readiness git**: el check de working tree limpio ignoraba los ficheros
  untracked (`.env`, `data/`, binarios, backups), bloqueando el apply para
  siempre en un layout real. Ahora usa `--untracked-files=no` (un
  `git reset --hard` no toca untracked). #160

## [2.9.5] - 2026-08-13

### Fixed

- **Ingesta externa en modo demo**: los colectores/scrapers externos (p. ej.
  un scraper de switch vía timer) recibían `409 demo_read_only` al empujar
  datos en modo demo y reportaban fallos de un estado esperado. Ahora la
  ingesta se acepta como no-op benigno (`202` + `demo:true`) sin tocar la BD,
  manteniendo la validación de token y firma HMAC. #168

## [2.9.4] - 2026-08-13

### Fixed

- **Resumen en móvil**: las tarjetas de servicios forzaban columnas
  implícitas en la rejilla de 1 columna, dejando el saludo y el tráfico
  montados en la misma línea horizontal (el saludo colapsaba a ancho 0).
  Ahora usan clases de columna estáticas solo a partir de `lg`. #173

## [2.9.3] - 2026-08-12

### Fixed

- **Resumen WAN en modo live**: "Pico hoy", "Media" y "Total 24h" se
  calculaban solo en el modo demo; en live quedaban siempre a 0 / "—".
  Ahora se calculan desde las métricas almacenadas del gateway (pico del
  día con su hora, media de bajada 24h y volumen total 24h). #169

## [2.9.1] - 2026-08-11

### Added

- **Orquestación Fase 18 (17.2–17.4)**: módulos de WiFi invitado (SSID
  aislado con subred propia), DDNS (ddns-scripts vía UCI) y QoS/SQM
  (sqm-scripts con cake) con UI unificada en `/orchestration`. El motor
  gana los Kinds `uci_add`, `uci_set_named`, `uci_delete_section` y
  `tcp_check` (healthcheck de puerto con reintentos). #131 / #133 / #136

- **Topología portable**: refactor del layout (anillos densos, resolver de
  colisiones, círculo virtual) sin coordenadas hardcodeadas de una red
  concreta. #138 / #140

- **Ajustes → Acerca de**: los cuatro tiles enlazan ahora a su destino
  (GitHub, la web del proyecto, Ko-fi y el Club Cloudless). #162

### Fixed

- **AdGuard solo en el gateway**: el plan se rechaza (422) si el router
  destino no es el gateway, ya está el fork de fábrica o no hay RAM
  suficiente, salvo opt-in explícito. #120 / #130

- **Orquestación oculta por defecto**: el menú `/orchestration` solo se
  muestra si el admin lo activa en Ajustes. #121 / #129

## [2.9.0] - 2026-08-09

### Added

- **Fase 17.1 — Módulo AdGuard Home (despliegue completo)**: el motor de
  orquestación (Fase 10) pasa de configurar UCI a desplegar un servicio
  entero. Un probe SSH detecta el escenario del router (firmware GL.iNet
  con fork propio → abort; apk/opkg en feeds; binario ya presente; binario
  oficial de GitHub) y genera el plan correspondiente. Nuevos Kinds del
  executor: `apk_install`, `download` (allowlist URL), `write_file`,
  `extract_tarball`, `chmod`, `service start/stop`, `mv`. El endpoint
  `POST /api/plans` devuelve 422 `managed_by_firmware` para routers con
  AdGuard de fabricante. UI `/orchestration` muestra el método detectado.
  #116 / #122

### Fixed

- **Discover responde a la cancelación del cliente**: el scan de la LAN
  propagaba el `context.Context` de la request HTTP, así que cancelar la
  petición (cerrar la pestaña, corte de red) dejaba el barrido corriendo
  con el lock de caché tomado. Ahora `pool`, `tcpOpen`, `postUbus`,
  `getRoot` y `probeSsh` respetan `ctx` y el scan aborta en cuanto el
  cliente se desconecta. #107 / #123

- **Home: el tráfico WAN ya no aparece duplicado**: HeroStrip mostraba
  `↓ down / ↑ up` instantáneos junto a WanTraffic, que ya pinta el gráfico
  down/up y las métricas 24h. HeroStrip pasa a mostrar solo saludo +
  HealthRing + latencia (y nº de dispositivos en móvil). #108 / #124

## [2.8.0] - 2026-08-08

### Added

- **Fase 14.3 — Estado 802.11r en /roaming**: nueva pestaña que muestra por
  SSID y por router si Fast BSS Transition está activo, con mobility_domain,
  modo FT (over-the-air/over-the-DS), tipo de auth (PSK local vs RADIUS
  externo) y banderas 802.11k/v/w (PMF). Datos leídos por SSH de
  `uci show wireless`. Endpoint `GET /api/dot11r` (503 si ningún router lo
  soporta). #105 / #106

- **Fase 14.4 — Utilización por canal WiFi en /roaming**: nueva pestaña
  Survey con noise floor y % de ocupación por canal, leído de
  `iw dev wlanX survey dump`. Los canales congestionados son la causa más
  habitual de WiFi lento en casa. Endpoint `GET /api/survey`. #111 / #113

- **Fase 14.5 — Eventos de roaming con histórico en /roaming**: nueva
  pestaña Eventos con feed persistente de 30 días de conexiones,
  desconexiones y decisiones DAWN. Ingesta continua cada 60s vía SSH
  `logread | grep`, deduplicación por hash. Endpoint
  `GET /api/roam-events`. #114 / #115

- **Editar configuración de router**: nuevo endpoint
  `PUT /api/config/routers/{id}` que permite editar host, nombre, tipo,
  gateway y `agent_only` sin borrar y recrear (lo cual perdía el ID y el
  histórico de métricas). UI de edición inline en Ajustes. #109 / #110

### Fixed

- **GetDawn timeout en routers agent-only**: el handler intentaba SSH a
  switches sin SSH (switch16), perdiendo 4s por cada llamada. Ahora se
  saltan los routers `agent_only`.

- **Survey filtraba interfaces no-wlan**: el parser solo aceptaba
  `wlan0/wlan1`, descartando silenciosamente todos los radios de los
  Redmi AX6 (driver mt76, interfaces `phy0-ap0`/`phy1-ap0`). Acepta
  cualquier interfaz listada por `iw dev`.

### Changed

- **Routers agent-only (Phase 14.3 bundled)**: mergeada la rama limpia
  `fix/agent-only-switches` con `RouterConfig.AgentOnly`, `StalePayload`,
  rol Switch, gate en topología y migración de BD. Antes no estaba en
  main y bloqueaba la compilación de la Fase 14.3.

## [2.7.2] - 2026-08-07

### Fixed

- **Single-flight de GetOverview**: un panic en buildOverview congelaba el poller
  para siempre (sfInFlight sin reset, canal nunca cerrado); los seguidores 2..N
  recibían (nil, nil) del canal cerrado. Reescrito con estructura compartida
  sfCall, close(done) como pura señal para N seguidores, y recover del líder
  transformando panic en error.
- **Cliente SSE zombi bloqueaba el broadcast**: un peer desaparecido sin cerrar
  TCP llenaba el buffer del kernel y fmt.Fprint bloqueaba el Broadcast síncrono
  de todos los clientes (~15 min). Añadido write deadline 10s vía
  ResponseController en Hub y AgentHub. Añadido ReadHeaderTimeout: 10s al
  http.Server.
- **Carrera en SSHPool.dial**: dos dialers concurrentes al mismo host filtraban
  una conexión SSH. Añadido single-flight por host (canal dialing) y chequeo de
  p.closed en el mutex.
- **%v → %w en dos envolturas de error** (config.go y rearmer.go) que rompían
  errors.Is/As aguas arriba.

## [2.7.1] - 2026-08-07

### Fixed

- **Panic del poller por notifier nil-encapsulado**: un puntero `nil` empaquetado
  en la interfaz `alerts.Notifier` (webhook inactivo) no es `nil` para `if n != nil`,
  y `Notify` paniqueaba al emitir una alerta URGENTE de "dispositivo desconocido".
  Los notifiers se filtran ahora en su tipo concreto antes de empaquetar en la
  interfaz, con defensa adicional vía `reflect` en `notifierChain.Notify`.

## [2.7.0] - 2026-08-06

### Added

- Fase 12 en el ROADMAP: auditoría de seguridad y robustez (release bug-hunting).
- `TRUST_PROXY`: cuando el servidor va detrás de un proxy/reverse, la IP del
  cliente se toma de `X-Forwarded-For` y el tráfico HTTPS de
  `X-Forwarded-Proto`. Por defecto no se confía en esas cabeceras.
- Ventana de frescura del `ts` del agente en la ingesta (`AGENT_MAX_TS_DRIFT_S`,
  default 5 min): rechaza pushes con marca de tiempo fuera de rango.

### Fixed

- **Bypass de rate-limit por `X-Forwarded-For` falso**: sin `TRUST_PROXY`, la IP
  del cliente es la del socket; ya no se puede falsear para evadir el bloqueo
  de fuerza bruta del login ni el rate-limit de la ingesta.
- **Anti-replay en la ingesta de agentes**: un token robado ya no permite
  reinyectar payloads antiguos capturados.
- **Body sin límite en endpoints JSON** (login, usuarios, config, alertas,
  push): techo de 64 KB por petición.
- **Password mínima 10 caracteres** en alta y cambio de contraseña (antes 6).

## [2.6.0] - 2026-08-05

- Fase 7 (agente a fondo): iw events en tiempo real, SSE bidireccional
  (AgentHub + refresh), `.ipk` vía opkg en gateway, profiling, CI de
  empaquetado `.ipk`/`.apk`, landing web con posicionamiento OpenWrt nativo.
- Fase 8 (consolidación): métricas en `/api/health`, registry de agentes
  persistente, escalera de retención, recharts v3, webhook saliente con DLQ.
- Actualización de stack: TS 7, Tailwind 4, Vite 8, react-router 8, sqlite 1.56.
