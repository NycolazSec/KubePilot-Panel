# Changelog

All notable changes to KubePilot are documented in this file.
The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses
[Semantic Versioning](https://semver.org/).

## [Unreleased]

### Added

- **tcpcat AI page** (*Admin* → *tcpcat AI*): what each machine exposes to the Internet, with tcpcat's AI verdict on
  every open port (to fix, to review, as expected), why, and how to fix it. The check now runs **every day by
  itself**, and again soon after the firewall agents restart, since they keep their results in memory. It can be
  turned off on the page. When the AI finds a port to close that it hadn't reported yet, the administrators get an
  alert on Discord and by email (new event *Port to close*, on by default, also for panels whose alerts were set
  up before it existed). *Admin* → *Overview* shows the latest check in three numbers.

- **Deep analysis by tcpcat's AI** (*Admin* → *tcpcat AI* → *Deep analysis*, on by default): the AI takes its time
  (`tcpcat ai explain --deep`). It verifies each hypothesis with read-only follow-up probes (TLS, SSH, HTTP),
  describes each machine, lists what is done right and plans the fixes, most urgent first. Each port shows what the
  AI checked. A check then takes a few minutes instead of a few seconds; turned off, the quick analysis is back.

- **Firewall rules proposed by tcpcat's AI, applied in one click** (*Admin* → *tcpcat AI* → *Rules proposed by the
  AI*). After each check, the AI drafts the exposure policy of every machine (`tcpcat ai policy`). The panel lists
  two kinds of open port: those the policy doesn't allow, *to close*, and those it allows only for now, *to keep for
  your addresses* (SSH, an old panel's SFTP…). *Close* asks for confirmation, saying who will still get in. The
  panel's ports, game ports and the cluster's ports are never proposed, and are refused.
- **Ports closed to the Internet** (*Admin* → *Firewall*): close a TCP port on one machine, by hand or from a
  proposal. Only the machines of the cluster, the private networks and the global Allow rules reach it (over IPv6,
  only the machines). Packets are dropped before the service and counted (*Closed ports*). SSH can be closed only
  once a global Allow rule exists, so an administrator can't lock themselves out. Reopen in one click.

- **Move a server to another machine in one click** (*Admin* → *Servers* → ⇄, with several machines). The page
  lists the machines with their free memory and why one can't take the server. The server stops, and a new volume
  is created on the target machine. Its files are streamed there by the node agents, with owners, modes, times and
  links kept, then verified end to end: counts and a SHA-256 of every path and byte. Only then does the server
  switch to its new volume (and its standard ports, taken again there), and it starts again if it was running. The
  old volume is deleted last. Any failure before the switch leaves the server where it was, with its files
  untouched. The copy's speed is capped (10 MB/s by default, set in the dialog): some hosts' anti-DDoS cuts
  the link between two machines when one sends to the other at full speed. Progress is shown live and in the console. Volumes left by a transfer the panel's restart cut short
  are cleaned up at start.

- **Alerts on Discord and by email**: each server has an *Alerts* tab. Alerts go to a Discord channel through a
  webhook (set by whoever may change the server's settings), and by email to every user with access who turns
  emails on for themselves. Events: crash, with the probable cause, how to fix it and the log lines from the crash
  diagnosis; back online; disk past 90 % of its limit; an attack the anti-DDoS drops, and its end. Administrators
  get the same for every server, plus machines that go down and come back (*Admin* → *Settings* →
  *Administrators' alerts*). No noise: one alert per crash episode (crash loops included, at most every
  10 minutes), a `stop` typed in the console isn't a crash, and nothing is repeated when the panel restarts. Each
  person gets an alert once, in their language. Messages can't mention or link anything (`allowed_mentions` off,
  Markdown escaped). The webhook's token is never shown again, and messages only ever go to `discord.com`.

- **Crash diagnosis**: when a server crashes, the banner names the probable cause, and *Diagnose* (in the banner or
  the console) explains it — what happened, why, how to fix it, the log lines it rests on and a link to the tab where
  it gets fixed. The panel reads the last console lines, the previous container's too when Kubernetes restarted it,
  and how it last exited, and recognises about thirty known failures: out of memory (OOMKilled, Java heap), wrong Java
  version, port already in use, Minecraft EULA, plugins and mods missing a dependency or failing to load, watchdog,
  crash reports, damaged world, lag, full disk, permissions, missing jar, Python and Node.js modules, syntax errors,
  invalid Discord token or intents, wrong processor, unreachable private address, image errors. Computed offline by
  the panel: no AI service sees the logs. In English and French.

- **Statistics tab** on every server: CPU, memory, disk and (Minecraft) players over the last hour, 6 hours, 24 hours
  or 7 days, with averages, peaks and the share of time the server was online; hover or arrow keys for exact values,
  a table view, gaps when the server was off. One sample a minute while a server runs, kept 8 days in the panel's
  database (`server_stats`), deleted with the server. API: `GET /api/servers/{id}/stats?range=1h|6h|24h|7d`.
- **New interface**: a light theme (the default) next to the dark one, following the system unless you pick one
  (switch at the bottom of the sidebar and on the sign-in page, saved per browser); the console, the code editor and
  Minecraft MOTDs stay dark. Cleaner shell and components: sidebar with a search box, rounded cards with soft
  shadows, larger titles, icon stat tiles, sentence-case table headers, smoother dialogs and toasts, a new sign-in page.
- **Command palette** (`Ctrl+K` / `⌘K`, or the sidebar's search box): jump to any server (with its state and
  address) or page, switch the theme or sign out from the keyboard.
- **tcpcat's AI on the exposure check** (*Admin* → *Firewall* → *Exposure*): the agents now detect the service
  behind each open port (`-sV`), then [tcpcat](https://tcpcat.io)'s own AI, which runs offline inside the binary,
  judges each one, in every language of the interface: **to fix**, **to review** or **as expected**, with a
  severity, why it matters, how to fix it and the evidence it rests on (banner, protocol probe, known CVEs, or "port
  number only"), plus how the scan went for each machine. Ports the AI says to fix count as problems. Service
  detection looks known vulnerabilities up on OSV.dev (product and version only). tcpcat 1.7.0 → 1.11.0.
- **Cluster ports closed to the Internet** (*Admin* → *Firewall* → *Exposure*, off by default, with the firewall
  agents): Kubernetes listens on every address of every machine — the API (6443), the kubelet (10250), k3s' image
  mirror (5001), etcd (2379-2380) and kube-proxy's health checks — and only the machines of the cluster need them.
  With the option, each agent lets these ports answer only the machines' own addresses, the cluster's private
  networks, the machine itself and the global *Allow* rules, over IPv4 and IPv6. While an invitation to add a
  machine is open, 6443 stays open to everyone until the machine has joined. Game ports are never closed by it.
- **Exposure check** (same page): each machine checks the others from the outside with
  [tcpcat](https://tcpcat.io), now bundled in the image, on the ports they listen on plus the servers' and a few
  usual ones — a few dozen probes per machine, not a scan of the whole range. IPv4 probes leave from a source port
  the firewall treats like any Internet address, so what the check finds open is what the Internet finds open. Each
  open port is labelled (game server, panel, SFTP, SSH, cluster port that should be closed, unknown).

- **Several machines**: `install.sh add-node` on the main machine prints an invitation (valid 24 hours) and the
  command to run on a new machine, `install.sh join` installs k3s there and joins the cluster. New servers go to the
  machine with the most free memory among those that accept new servers, or to the one the admin picks; a server
  stays on its machine (node affinity), and its address is that machine's.
- *Admin* → *Machines*: each machine's state, CPU and memory, the servers and resources KubePilot placed there, its
  agent, a public address per machine, and whether automatic placement may use it.
- **Node agent** (`nodeAgent.enabled`, on by default): one small pod per node serves the files of the servers of
  its node to the panel (file manager, SFTP, backups, plugins, configuration files, disk usage). SFTP over SSH, with
  keys derived on both ends from a Secret the chart creates; a NetworkPolicy lets only the panel in; no Kubernetes
  credentials. On the panel's own node nothing changes: the volumes are still opened directly.
- Fresh k3s installs use WireGuard between machines (`--flannel-backend=wireguard-native`) when the kernel has it.
- **Standard game ports** (with the firewall agents): a pool of ports in *Admin* → *Settings* (`25565-25600,
  19132-19140, 27015-27030`…), and a *Standard ports* option per server. A server gets the game's usual port when
  it's free on its machine (else another one of the pool); a port number is unique per machine, not in the whole
  cluster. The firewall agent of the machine forwards the port to the server's pod (nftables DNAT, players'
  addresses kept, protected like the other game ports); game pods stay Pod Security `restricted`. Ports something
  already answers on are skipped. Switching a stopped server between NodePorts and standard ports gives it new ports.
- **Prometheus metrics** (`metrics.enabled`, on by default): `/metrics` on port 9090 of the panel's pod, with a
  Service of its own and never through the ingress — game servers (state, CPU and memory with their limits, disk,
  players of Minecraft servers, restarts, backups), machines (CPU, memory, servers, memory reserved, agents), ports
  (NodePorts and standard ones) and the firewall (packets dropped by reason, banned IPs, agents in sync). Optional
  bearer token (`metrics.token`), `ServiceMonitor` (`metrics.serviceMonitor.enabled`) and a **Grafana dashboard**
  (`dashboards/kubepilot.json`, or a ConfigMap for the Grafana sidecar with `metrics.grafanaDashboard.enabled`).

### Changed

- **Easier navigation**, same look. Inside a server, the sidebar lists the server's sections in four groups
  (*Manage*, *Files & data*, *Configuration*, *Access & history*) instead of fourteen tabs in a row. A card at the
  top shows the server's name and status, with a link back to all servers. On small screens the sidebar opens
  as a drawer, and the sections are also a strip under the server's name. A top bar shows where you are
  (*Servers › name › section*) and holds the account menu: account, theme, sign out, version. Admins can
  *Create a server* from the server list.
- The firewall agent (`shield.enabled`) also gets the `NET_RAW` capability (tcpcat's probes), a 32 MiB `/tmp` and a
  192 MiB memory limit (was 96 MiB).
- **Adding a machine takes one command**: *Admin* → *Machines* → *Add a machine* creates the k3s invitation in the
  panel (no need to log in to the main machine) and shows a single command for the new machine, which carries the
  main machine's k3s version; the panel then shows the machine joining and its agent starting. Needs the panel to
  create Secrets in `kube-system` (create only; `nodeInvites.enabled=false` to turn it off).
- Fresh installs with ufw also open 6443/tcp, 10250/tcp and 51820/udp, so the main machine is ready for more.

### Fixed

- **SFTP**: the SFTP server offers only modern algorithms. It no longer accepts SHA-1 key exchange
  (`diffie-hellman-group14-sha1`) or SHA-1 MACs (`hmac-sha1`, `hmac-sha1-96`), which the Go SSH library still offers by
  default and security audits flag. Every current SFTP client (OpenSSH, FileZilla, WinSCP) keeps working.

- **Exposure check over IPv6**: the cluster port guard trusts the machines' own IPv6 addresses, so a check over
  IPv6 reported the kubelet (10250) and some cluster ports open to the Internet when only the machines could reach
  them. IPv6 probes now leave from the check's reserved source port, which the guard treats like any Internet
  address, as IPv4 probes already did. Unknown ports that tcpcat's AI only says to review no longer count as ports
  to fix.

- `deploy.sh` sends the image it builds to the other nodes (`KUBEPILOT_EXTRA_NODES`, over SSH).
- `install.sh add-node`: WireGuard detected (no false "unencrypted" warning), ufw rules for the new machine's IP only;
  `join`: `--k3s-version` (a node newer than the server isn't supported), ufw rules for the main machine only.
- A new machine's addresses are blocked for game servers within a minute (the isolation policy follows the nodes).
- The firewall agent no longer shows a stale error after a short API outage.

### Upgrading

- The panel gets the right to list the pods of its own namespace (to find the node agents), and its pod mounts the
  agents' token. Single-node installs behave as before: servers aren't pinned to a node until there are several.
- The ports table of the database is rebuilt on the first start (every port kept), so that a standard port can
  be used once per machine.
- Upgrade with `helm upgrade … --reset-then-reuse-values` (the installer does): with `--reuse-values`, Helm doesn't
  apply the defaults of new options, so the node agents would stay off.

## [0.3.0] - 2026-11-21

**Easy to install, protected, and lighter on resources**: a one-command installer and a first start from the
browser, an optional firewall and anti-DDoS on the game ports, Minecraft servers that sleep when nobody plays, and
password reset by email.

### Upgrading from 0.2.0

- Nothing changes until you turn the new options on: `shield.enabled` (firewall and anti-DDoS, off by default: its
  agents need the host network and `NET_ADMIN`) and `email.smtp.*` (off without a host).
- With the Minecraft router, `minecraftRouter.autoSleep.enabled` is on: mc-router gets the right to change the
  replica count of game StatefulSets (`statefulsets/scale` only), so owners can turn auto-sleep on.
- The panel may now read and write ConfigMaps in the servers' namespace (the firewall configuration), and game
  servers may reach the cluster's own websites on the ingress controller's HTTP/HTTPS ports
  (`serversNamespace.ingressController`, Traefik by default).
- With Helm 4, an upgrade may stop on a conflict with fields last written by `kubectl` (for instance a Role edited
  by hand): run it again with `--force-conflicts`.
- Or simply run the installer again: on a server where KubePilot is installed, it updates it with the same settings.

### Added

- **One-command installer**: `curl -sfL https://raw.githubusercontent.com/NycolazSec/KubePilot-Panel/main/install.sh | sudo sh`.
  On a bare Linux server it installs k3s; with a cluster `kubectl` already reaches, it uses it. Then Helm (pinned
  version, checksum verified), cert-manager with a Let's Encrypt issuer, KubePilot, and the first administrator (its
  password goes through stdin and is shown once). It asks its questions first, in English or French, then works on
  its own; every answer is also an option (`--domain`, `--email`, `--yes`…). It checks the server (root, arch, RAM,
  ports 80/443, DNS pointing here), finds the local-path folder and the ingress class, opens the ports in ufw when
  it's active, and waits for the certificate. Run again, it updates KubePilot with the same settings.
- **First start from the browser**: a panel without any account prints a one-time setup token in its logs and asks
  for it at `/setup` to create the administrator — no `kubectl exec` needed after a Helm install, and nobody without
  access to the cluster can claim a fresh panel. The token lives in memory only and dies with the first account.
- CLI: `user:create` and `user:password` take `--password-stdin` (no password in a command line), new `user:list`.

- **Firewall and anti-DDoS** (optional, chart value `shield.enabled`). One agent per node (`kubepilot shield`, a
  DaemonSet with the host network and the `NET_ADMIN` capability only) filters the game ports with an nftables table
  of its own: the servers' ports and the Minecraft router, never SSH, the panel, the Kubernetes API or private
  networks. *Admin* → *Firewall*: limits per source IP (new TCP connections per second, simultaneous connections,
  UDP packets per second) with automatic bans, an "under attack" mode (limits three times tighter, bans six times
  longer), packets dropped by reason, banned IPs (unban, or ban by hand on every node), and rules for every server
  (block, or allow: never limited). *Server* → *Network* → *Firewall*: the server's own rules (`network`
  permission); one allow rule turns them into an allow list. The panel publishes the configuration in the ConfigMap
  `kubepilot-shield`, the agents report in `kubepilot-shield-status` (the only two objects they may touch). Bans
  survive an agent restart; the table is removed when the agent stops. Filtering happens on the node: an attack
  bigger than its link still has to be stopped upstream (the host's anti-DDoS, or a provider such as path.net).
  The image now includes `nft`.

- **Password reset by email** ("Forgot your password?" on the sign-in page) once an SMTP server is set in the chart
  (`email.smtp.*`, `email.from`; password in a Secret). The link carries a 256-bit token in its `#fragment` (never in
  server logs), stored hashed, valid once for one hour; a reset signs the account out everywhere and sends a
  confirmation email. Two-factor authentication still applies. Rate-limited per IP and per account, and the answer
  never tells whether an account exists. STARTTLS is mandatory in `starttls` mode and no password is ever sent over
  an unencrypted connection. *Admin* → *Settings* shows the email setup and sends a test email.
- `publicURL` (default `https://<ingress.host>`): the panel's address, for links in emails.

- **Auto-sleep** for Minecraft Java servers with a router address (*Settings* → *Auto-sleep*, or
  `PUT /servers/{id}/auto-sleep`): after 5 to 1440 minutes without players, the server stops by itself, and the next
  player who joins `<hostname>.<domain>` starts it again. The panel counts the players itself (Server List Ping, so
  players who joined through the IP and port count too), then writes the configuration files and pod spec before
  handing the server to mc-router — suspension, disk quota and the eggs' `config.files` still apply. In the server
  list, players see that the server is sleeping or starting; the first join attempt is answered with
  `minecraftRouter.autoSleep.wakeMessage`. New server status `sleeping`.
- mc-router may now change the replica count of the game StatefulSets (`statefulsets/scale` only — never a pod spec)
  when `minecraftRouter.autoSleep.enabled` (default `true`). It logs a warning that `patch` is forbidden, then uses
  the scale subresource.

### Fixed

- Game servers can reach the websites of their own cluster through their public address (a Discord bot whose music
  player fetches tracks from the bot's own dashboard, for instance). kube-proxy sends those connections straight to the
  ingress controller's pods, which the network isolation refused ("connection refused"). The isolation now opens
  only the controller's HTTP and HTTPS entry points — new chart value `serversNamespace.ingressController` (default:
  Traefik on k3s; `namespace: ""` keeps it closed). The node's own IPs and the rest of the cluster stay blocked.

## [0.2.0] - 2026-11-20

**Pterodactyl parity**: hundreds of games through Pterodactyl / Pelican eggs, a built-in SFTP server, MySQL databases
per server and backups on S3 — plus the Minecraft router, a plugin manager and an internal network between servers.

### Upgrading from 0.1.0

- `sftp.enabled` is on and opens **port 2022 on the panel's node** (`sftp.hostPort`). If Pterodactyl Wings runs on
  the same node, set `sftp.port` to another port (e.g. 2222).
- `databases.enabled` is on: the chart deploys a MariaDB (10 Gi volume) next to the game servers. Existing servers
  get a database limit of 0: raise it in *Admin* → *Servers*.
- `serversNamespace.rootInstall` is on: the servers' namespace is enforced at Pod Security `baseline` (games still
  run non-root; `restricted` stays audited). Set it to `false` to keep `restricted` if you don't use eggs.
- With Helm 4, the first upgrade of a namespace created by `kubectl` may need `--force-conflicts`.

### Added

- **Backups on S3-compatible storage** (`backups.s3.*`: AWS, Backblaze B2, OVH, Scaleway, Cloudflare R2, MinIO,
  SeaweedFS…): archives are streamed to a multipart upload (16 MiB parts, no temporary file, up to 160 GB), each part
  checked by the server (`Content-MD5`); downloads support range requests, restores stream from the bucket.
  Optional **encryption before upload** with an [age](https://age-encryption.org) key (`encryptionKey`): the provider
  only sees ciphertext, and `age -d -i key.txt` restores an archive without the panel. Each backup remembers where it
  is, so local backups made before keep working; an interrupted upload leaves nothing; a server's backups are deleted
  from the bucket with it. *Admin* → *Settings* shows the storage, its status and whether it's encrypted —
  credentials only live in a Kubernetes Secret.

- **MySQL / MariaDB databases per server** (*Databases* tab): one click creates a database and its own user
  (LuckPerms, CoreProtect, bots…), with the host, a JDBC URL and a `mysql://` URL to copy. The chart deploys a MariaDB
  next to the game servers (`databases.*`, Pod Security `restricted`, read-only root filesystem); only game servers and
  the panel can reach it, and it reaches nothing. Each user only has rights on its own database (no `GRANT`, no
  `FILE`, other databases not even listed), 30 connections at most. Passwords are shown once and never stored, and can
  be rotated. A server's databases are deleted with it. New per-server limit *Max. databases* (default 1 for new
  servers, 0 for existing ones) and sub-user permission *Databases*.

- **Egg configuration files** (`config.files`): before each start, the game's own files get the server's port, IP,
  name, password… from its variables, like Wings — the 6 parsers (`properties`, `ini`, `json`, `yaml`, `xml`,
  `file`), dot paths with `[0]` indexes and `*` wildcards, conditional replacements, all of Wings' placeholders
  (`{{server.build.default.port}}`, `{{server.build.env.X}}`, `{{env.X}}`, `{{server.environment.X}}`…). Better than
  Wings: comments and key order are kept (YAML, JSON), existing value types too, and a list is never invented.
  Flat files (`properties`, `ini`) are created if missing; the others are edited once the game wrote them. 171 of the
  172 catalog eggs that use it are converted (values pointing to Wings' Docker network are left out, with a warning).
  Shown and editable (JSON) in the template editor; the console says which files were updated.

- **Built-in SFTP server** (FileZilla, WinSCP, `sftp`): sign in as `<username>.<server id>` with the panel password or an
  SSH key added in *My account* (ed25519, ECDSA, security keys, RSA ≥ 3072 bits). Accounts with two-factor
  authentication must use a key: a password alone can't bypass 2FA. Same rules as the web file manager — `os.Root`
  (no escape, even through symlinks planted by a game), no symlink created, FIFOs refused, writes counted at once on a
  disk quota shared by parallel transfers (a new file cut by the quota is removed), files owned by the game's user.
  Only the `sftp` subsystem: no shell, command or port forwarding. Sign-in limits per IP and per account, 16
  connections per IP, idle sessions closed after 15 min, every sign-in and a summary of the changes in the activity
  log. New sub-user permission *SFTP access*; *Files* → **SFTP** shows the address, username and host key
  fingerprint. Chart: `sftp.enabled`, `sftp.port` (default 2022), `sftp.hostPort` (default `true`: the port is
  opened on the panel's node so the panel sees real client IPs — k3s ServiceLB masquerades them), or a Service
  (`sftp.service.*`) with `sftp.hostPort=false`.

- **Pterodactyl / Pelican eggs**: *Admin* → *Templates* → *Import an egg*, from the community catalog
  (~300 games and apps of github.com/pelican-eggs, searchable), a GitHub link or a `.json` file. PTDL_v1, PTDL_v2
  and PLCN_v3 are supported. The egg becomes a template draft to review: images (newest Java first), startup command
  handed to the image's own entrypoint like Wings does, variables with their validation rules (`in:`, `regex:`,
  numeric, boolean), stop command, Minecraft features detected. The install script runs as root — without
  privilege escalation, with seccomp and only the capabilities package managers need — and its files are handed back
  to the game's user; the game itself never runs as root. New chart value `serversNamespace.rootInstall` (default
  `true`: the namespace is enforced at Pod Security `baseline`, with `restricted` still audited and warned about).
- Stop command per template (`stop`, `shutdown`, `^C`…): typed in the console before any stop, restart or node
  drain, so the game saves cleanly.
- Minecraft servers that enable RCON in `server.properties` (eggs, other images) get the player actions too.

- "Internal only" servers (*Network* → *Reachable from the Internet* off): no public port at all, only the owner's
  other servers reach them — for a Lavalink, a database… Switching keeps the internal address and live connections.

- Internal network between the servers of one owner (a bot and its Lavalink, a game and its database…): each
  server shows its internal address in *Network*; other users' servers stay unreachable.

- Plugins & mods for Minecraft Java servers, from Modrinth: search filtered by the server's software (Paper, Purpur,
  Folia, Fabric, Quilt, Forge, NeoForge) and Minecraft version, one-click install with dependencies (declared on
  Modrinth **and** read from the plugin's own `plugin.yml` / `paper-plugin.yml`), installed jars recognized by their
  SHA-1 with updates, enable / disable, delete, missing dependencies flagged. Files only come from Modrinth's CDN,
  are checked against their SHA-512 and stay within the disk quota; icons are proxied (raster only).

- Minecraft router (`minecraftRouter.enabled`, itzg/mc-router): Java servers get `<hostname>.<domain>` on the standard
  port 25565 — no port to type for players. Hostname picked from the server name, editable in *Network*; domain in the
  admin settings (wildcard DNS record, DNS only). The NodePort address keeps working.

### Changed

- Templates imported from eggs get Wings' memory headroom above the server's memory (eggs size the JVM from it).

## [0.1.0] - 2026-11-20

First public version of KubePilot, the Kubernetes-native game server panel.

### Added

- Game servers run as Kubernetes StatefulSets with their own volume and NodePort service — no Wings, no Docker socket.
- Real-time console over WebSocket, power actions, crash detection (OOMKilled, exit codes, image errors).
- File manager with code editor, drag & drop upload, zip download, archive / extract.
- Backups with restore, download, lock and automatic rotation; cron schedules for commands, power actions and backups.
- Startup variables, image selection, extra ports, sub-users with fine-grained permissions, per-server activity log.
- Admin area: overview, servers, users, editable templates with JSON import/export, settings, global activity log.
- Built-in templates: Minecraft Java & Bedrock, Node.js, Python, custom Docker image.
- Security: Pod Security `restricted`, NetworkPolicy isolation, least-privilege RBAC, `os.Root` file access, CSRF
  protection, strict CSP, login rate limiting.
- Open-source license (AGPL-3.0), contribution guide, security policy and public roadmap.
- Helm chart published to `oci://ghcr.io/nycolazsec/charts/kubepilot`: one-command install on any Kubernetes cluster.
- Multi-arch image (`linux/amd64`, `linux/arm64`) `ghcr.io/nycolazsec/kubepilot-panel`, signed with cosign, with SBOM
  and build provenance.
- Configurable StorageClass for game volumes (`KUBEPILOT_STORAGE_CLASS`).
- Two-factor authentication (TOTP, works with any authenticator app) with 10 single-use recovery codes: enable it
  from *My account*; codes can't be replayed, sign-in tickets are bound to the IP and limited to 5 attempts. Admins can
  reset it for a user who lost their phone (also `kubepilot user:2fa-reset --username …`).
- Minecraft panel (*Players* tab of Minecraft servers): live status with the server icon and colored MOTD, online
  players with their skin heads (fetched and cached by the panel, no third-party requests from browsers), whitelist,
  operators and bans with heads, kick / ban / op / whitelist in one click through RCON (persistent connection, no
  console spam). Bedrock: status and allowlist. Templates get a "game panel" setting.
- REST API with personal API keys (*My account → API keys*): permissions per key, read-only mode, IP allow-list,
  expiry, 240 requests / minute, shown once and stored hashed, never able to manage the account; actions are logged
  with the key's name. New `GET /api/servers/{id}/console` endpoint and WebSocket console for scripts.
  Documentation in `docs/API.md`.
- English and French interface: the language follows the browser and can be changed from the account page or the
  sign-in page. Server errors and console messages are translated for each viewer. New installs get English templates.

### Security

- 2FA recovery codes are hashed with bcrypt (they're short enough to be brute-forced from a stolen database
  with a fast hash); codes created before keep working.
- CI: govulncheck, npm audit and CodeQL (security-extended) on every pull request; GitHub Actions pinned to commit SHAs,
  read-only workflow token by default.
- Disk quotas are enforced: uploads, the editor, compression and extraction stop at the server's disk limit, and a
  running server writing far beyond it (10 %, at least 256 MB) is stopped — one server can no longer fill the node.
- FIFOs and device files planted by a game server are refused instead of hanging panel requests.
- Archives are limited to 100,000 entries.
- Optional mandatory two-factor authentication, for administrators or for everyone (admin settings).
- Per-account sign-in limit against password spraying from many IPs (IPs the user already signed in from are exempt).
- `__Host-` session cookie over HTTPS; stricter headers (CSP `object-src 'none'`, `base-uri 'none'`, COOP, CORP,
  HSTS 2 years, `Cache-Control: no-store` on the API); HTTP idle timeout and header size limit.
- React Router 7 (fixes CVE-2025-68470 and a related advisory).
- Game volumes get their own folder through a dedicated `kubepilot-local` StorageClass and the panel only mounts that folder,
  never the volumes of the other applications of the cluster.
- Optional Cloudflare-only origin (`ingress.cloudflareOnly`, Traefik), seccomp `RuntimeDefault` on the panel pod.

### Fixed

- Long dialogs (new template, new server…) no longer get their top cut off on small screens: the dialog stays within
  the screen, its content scrolls and the title and buttons stay visible.

[Unreleased]: https://github.com/NycolazSec/KubePilot-Panel/compare/v0.3.0...HEAD
[0.3.0]: https://github.com/NycolazSec/KubePilot-Panel/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/NycolazSec/KubePilot-Panel/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/NycolazSec/KubePilot-Panel/releases/tag/v0.1.0
