package main

import (
	"context"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	corev1 "k8s.io/api/core/v1"
)

// Crash diagnosis: when a server crashes (or on request), the panel reads its last console lines — the previous
// container's too, when Kubernetes restarted it — and how it last exited, and matches them against known failures
// of game servers, Java, Python, Node.js and Discord bots. Offline and deterministic: no AI service, no network.
// Each finding says what happened, the likely cause, how to fix it, and the lines it rests on.

// msg marks an English message of the diagnosis rules (translated with tr when shown; checked by the i18n test).
func msg(s string) string { return s }

// diagRule: a known failure, recognised by a pattern in the logs.
type diagRule struct {
	id        string
	re        *regexp.Regexp
	severity  string // critical (it stops the server) or warning (it hurts it)
	title     string // may use the pattern's groups (%[1]s…) through args
	cause     string
	fix       string
	tab       string // where it gets fixed: a server tab (startup, files, plugins, network, backups), limits (admin) or discord (its portal)
	min       int    // matching lines needed (default 1)
	args      func(m []string) []any
	skip      func(m []string) bool // a match that doesn't count
	needsStop bool                  // only when the program stopped (crash, or exited with an error)
	generic   bool                  // only when nothing more precise matched
}

// clusterNets: the pods and services of k3s (its defaults). The servers' internal addresses live there, and the
// owner's servers may reach each other: a failure there isn't the isolation.
var clusterNets = []netip.Prefix{netip.MustParsePrefix("10.42.0.0/16"), netip.MustParsePrefix("10.43.0.0/16")}

func inCluster(m []string) bool {
	ip, err := netip.ParseAddr(m[1])
	return err == nil && slices.ContainsFunc(clusterNets, func(p netip.Prefix) bool { return p.Contains(ip) })
}

func group(i int) func(m []string) []any {
	return func(m []string) []any {
		if i < len(m) {
			return []any{strings.TrimSpace(m[i])}
		}
		return []any{""}
	}
}

var diagRules = []diagRule{
	{id: "java-heap", re: regexp.MustCompile(`java\.lang\.OutOfMemoryError`), severity: "critical", tab: "limits",
		title: msg("Java ran out of memory (OutOfMemoryError)"),
		cause: msg("The Java heap is full: the server needs more memory than it was given."),
		fix:   msg("Raise the server's memory limit (KubePilot gives Java the limit minus a safety margin). Fewer plugins or mods, or a smaller view-distance, also help.")},
	{id: "java-version", re: regexp.MustCompile(`(?:UnsupportedClassVersionError|more recent version of the Java Runtime).*?class file version (\d+)`), severity: "critical", tab: "startup",
		title: msg("Wrong Java version: Java %s or newer is needed"),
		cause: msg("A program was built for a newer Java than the one the server runs."),
		fix:   msg("Pick a newer Java image in the Startup tab, then start the server again."),
		args: func(m []string) []any {
			v, _ := strconv.Atoi(m[1])
			return []any{strconv.Itoa(v - 44)} // class file 65 = Java 21
		}},
	{id: "java-version", re: regexp.MustCompile(`(?i)requires (?:running the server with )?Java (\d+)`), severity: "critical", tab: "startup",
		title: msg("Wrong Java version: Java %s or newer is needed"),
		cause: msg("A program was built for a newer Java than the one the server runs."),
		fix:   msg("Pick a newer Java image in the Startup tab, then start the server again."), args: group(1)},
	{id: "port-in-use", re: regexp.MustCompile(`FAILED TO BIND TO PORT|Address already in use|\bEADDRINUSE\b`), severity: "critical", tab: "network",
		title: msg("The port is already in use"),
		cause: msg("The program tried to listen on a port something else already uses: often a second program of the same server, or a port set by hand in a configuration file."),
		fix:   msg("Check the port in the server's configuration (server-port in server.properties, the PORT variable of a bot…): it must be the one shown in the Network tab, and only one program may listen on it.")},
	{id: "eula", re: regexp.MustCompile(`(?i)agree to the EULA`), severity: "critical", tab: "startup",
		title: msg("The Minecraft EULA isn't accepted"),
		cause: msg("Minecraft refuses to start until its license (EULA) is accepted."),
		fix:   msg("Set the EULA variable to TRUE in the Startup tab (or eula=true in eula.txt), then start again.")},
	{id: "plugin-dependency", re: regexp.MustCompile(`Unknown/missing dependency plugins: \[([^\]]+)\]`), severity: "warning", tab: "plugins",
		title: msg("A plugin needs %s, which isn't installed"),
		cause: msg("A plugin depends on another one that isn't in the plugins folder, so it wasn't loaded."),
		fix:   msg("Install the missing plugin from the Plugins tab, or remove the plugin that needs it."), args: group(1)},
	{id: "plugin-load", re: regexp.MustCompile(`Could not load '(?:plugins/)?([^']+)'`), severity: "warning", tab: "plugins",
		title: msg("The plugin %s couldn't be loaded"),
		cause: msg("Usually a plugin made for another Minecraft or server version, a broken download, or a missing dependency."),
		fix:   msg("Update it to a version made for this Minecraft version (Plugins tab), or remove it from the plugins folder."), args: group(1)},
	{id: "plugin-enable", re: regexp.MustCompile(`Error occurred while enabling (\S+)`), severity: "warning", tab: "plugins",
		title: msg("The plugin %s crashed while starting"),
		cause: msg("The plugin loaded but failed when it started: often a wrong version, a broken configuration file, or a missing dependency."),
		fix:   msg("Update the plugin, check its configuration file (Files tab), or remove it; the lines after the error name the cause."), args: group(1)},
	{id: "mod-dependency", re: regexp.MustCompile(`Mod '([^']+)' \([^)]*\) \S+ requires (.+?)(?:, which is missing!?|!)?$`), severity: "critical", tab: "files",
		title: msg("The mod %s needs %s"),
		cause: msg("The mod loader stopped because a mod needs another mod, or another version, that isn't installed."),
		fix:   msg("Install the mod it needs in the right version (mods folder), or remove the mod."),
		args:  func(m []string) []any { return []any{m[1], m[2]} }},
	{id: "mods-incompatible", re: regexp.MustCompile(`(?i)Mod resolution failed|Incompatible mods? found|Missing or unsupported mandatory dependencies|Some mods are missing dependencies`), severity: "critical", tab: "files",
		title: msg("Mods are missing or incompatible"),
		cause: msg("The mod loader found a mod that needs another mod, or a version, that isn't there."),
		fix:   msg("The lines around this one name the mod and what it needs: install the dependency or the right version, or remove the mod.")},
	{id: "watchdog", re: regexp.MustCompile(`The server has stopped responding!|Server Watchdog`), severity: "critical", tab: "plugins",
		title: msg("The server froze (watchdog)"),
		cause: msg("The main thread stopped answering for too long: usually a plugin or mod stuck in a loop, or far too little CPU."),
		fix:   msg("The lines after the watchdog message show where it was stuck: update or remove that plugin or mod. spark (/spark profiler) helps find the culprit.")},
	{id: "crash-report", re: regexp.MustCompile(`(?:Crash report saved to:?|This crash report has been saved to:)\s*(?:#@!@# Game crashed! )?(\S+\.txt)`), severity: "critical", tab: "files",
		title: msg("Minecraft crashed and wrote a crash report"),
		cause: msg("The game hit an error it couldn't recover from."),
		fix:   msg("Open %s in the Files tab: its first lines name the cause, often a plugin or a mod."), args: group(1)},
	{id: "world-damaged", re: regexp.MustCompile(`(?i)Failed to load level|Exception reading .*region|Couldn't load chunk|corrupt(?:ed)? (?:chunk|level|region)`), severity: "critical", tab: "backups",
		title: msg("The world looks damaged"),
		cause: msg("Minecraft couldn't read part of the world: a crash while saving, a full disk, or files copied while the server ran."),
		fix:   msg("Restore a backup from the Backups tab. If only a few chunks are damaged, Paper often loads around them.")},
	{id: "lag", re: regexp.MustCompile(`Can't keep up! Is the server overloaded\?`), severity: "warning", tab: "limits", min: 3,
		title: msg("The server can't keep up (lag)"),
		cause: msg("Ticks take longer than they should: too little CPU, too many entities or loaded chunks, or a heavy plugin."),
		fix:   msg("Give the server more CPU, lower view-distance and simulation-distance, or find what is heavy with spark.")},
	{id: "disk-full", re: regexp.MustCompile(`No space left on device|Disk quota exceeded|\bENOSPC\b`), severity: "critical", tab: "files",
		title: msg("The disk is full"),
		cause: msg("The server's volume, or the machine's disk, has no room left: files can no longer be written."),
		fix:   msg("Delete what isn't needed in the Files tab (old logs, old worlds, archives), or raise the disk limit.")},
	{id: "permission", re: regexp.MustCompile(`\[Errno 13\] Permission denied|\bEACCES\b|AccessDeniedException|: Permission denied$`), severity: "critical", tab: "files",
		title: msg("Permission denied on a file"),
		cause: msg("The program can't read or write a file: files copied with the wrong owner, or a path outside the server's folder."),
		fix:   msg("Upload the file again through the panel or SFTP (they set the right owner), and keep paths inside the server's folder.")},
	{id: "jar-missing", re: regexp.MustCompile(`Unable to access jarfile (\S+)`), severity: "critical", tab: "startup",
		title: msg("The file %s doesn't exist"),
		cause: msg("Java was told to run a jar that isn't in the server's folder."),
		fix:   msg("Check the jar's name in the Startup tab and that the file is in the Files tab; reinstalling the server downloads it again."), args: group(1)},
	{id: "main-class", re: regexp.MustCompile(`Could not find or load main class|no main manifest attribute`), severity: "critical", tab: "startup",
		title: msg("Java couldn't start the program"),
		cause: msg("The jar isn't a runnable program, or the startup command points to the wrong file."),
		fix:   msg("Check the startup command and the jar in the Startup and Files tabs.")},
	{id: "python-module", re: regexp.MustCompile(`ModuleNotFoundError: No module named '([^']+)'`), severity: "critical", tab: "files",
		title: msg("Python module missing: %s"),
		cause: msg("The code imports a package that isn't installed."),
		fix:   msg("Add it to requirements.txt (installed at each start by the Python template), then restart."), args: group(1)},
	{id: "python-syntax", re: regexp.MustCompile(`\b(SyntaxError|IndentationError|TabError): (.+)`), severity: "critical", tab: "files",
		title: msg("Error in the Python code: %s"),
		cause: msg("Python can't read the code: %s."),
		fix:   msg("The lines above give the file and the line: fix the code, then restart."),
		args:  func(m []string) []any { return []any{m[1], m[2]} }},
	{id: "node-module", re: regexp.MustCompile(`Cannot find module '([^']+)'`), severity: "critical", tab: "files",
		title: msg("Node.js module missing: %s"),
		cause: msg("The code requires a package or a file that isn't there."),
		fix:   msg("Add the package to package.json (npm install runs at each start), or check the path of the main file."), args: group(1)},
	{id: "node-esm", re: regexp.MustCompile(`ERR_REQUIRE_ESM|Cannot use import statement outside a module`), severity: "critical", tab: "files",
		title: msg("ES modules and CommonJS are mixed"),
		cause: msg("The code uses import in a CommonJS project, or require() on an ES module."),
		fix:   msg("Add \"type\": \"module\" to package.json, or use require() instead of import (or the other way round).")},
	{id: "discord-token", re: regexp.MustCompile(`Improper token has been passed|\bTokenInvalid\b|An invalid token was provided`), severity: "critical", tab: "startup",
		title: msg("Discord refused the bot's token"),
		cause: msg("The token is wrong, was reset, or belongs to another application."),
		fix:   msg("Copy the token again from the Discord developer portal (Bot → Reset Token) into the server's variable or .env file, then restart.")},
	{id: "discord-intents", re: regexp.MustCompile(`\bPrivilegedIntentsRequired\b|Used disallowed intents`), severity: "critical", tab: "discord",
		title: msg("The bot's Discord intents aren't enabled"),
		cause: msg("The bot asks for privileged intents that its Discord application doesn't allow."),
		fix:   msg("Enable the intents it needs (Message Content, Server Members, Presence) in the Discord developer portal → Bot, then restart.")},
	{id: "exec-format", re: regexp.MustCompile(`exec format error`), severity: "critical", tab: "startup",
		title: msg("The image doesn't fit this machine's processor"),
		cause: msg("The program was built for another processor (amd64 or arm64)."),
		fix:   msg("Pick an image built for this machine in the Startup tab.")},
	{id: "private-network", re: regexp.MustCompile(`(?:(?i:connection refused|timed? ?out|unreachable)|\b(?:ETIMEDOUT|ECONNREFUSED|EHOSTUNREACH)\b)[^\n]*?\b(10\.\d+\.\d+\.\d+|172\.(?:1[6-9]|2\d|3[01])\.\d+\.\d+|192\.168\.\d+\.\d+)`), severity: "critical", tab: "network",
		title: msg("The private address %s can't be reached"),
		cause: msg("KubePilot isolates game servers: they reach the Internet, but not private networks."),
		fix:   msg("To reach another of your servers, use its internal address (Network tab of that server); for a database, the address of the Databases tab."), args: group(1), skip: inCluster},
	{id: "connection-refused", re: regexp.MustCompile(`(?i:Connection refused)|\bECONNREFUSED\b`), severity: "warning", tab: "network", generic: true,
		title: msg("A connection was refused"),
		cause: msg("The service the program connects to (database, Lavalink, an API…) isn't running, or listens on another address or port."),
		fix:   msg("Check the address and port in the configuration, and that the service is started.")},
	{id: "exception", needsStop: true, re: regexp.MustCompile(`^(?:\[[^\]]+\]:?\s*)*(?:Exception in thread "[^"]+" )?((?:[a-z]\w*\.)+[A-Z]\w*(?:Exception|Error)|[A-Z]\w*(?:Error|Exception)): ?(.*)$`), severity: "critical", tab: "", generic: true,
		title: msg("The program stopped on %s"),
		cause: msg("An error the program didn't handle: %s"),
		fix:   msg("The lines just above it show where it happened (file and line); fix that, or update the program or plugin it comes from."),
		args: func(m []string) []any {
			return []any{m[1], clipLine(m[2], 200)}
		}},
}

// diagFinding: one thing the diagnosis found, in the viewer's language.
type diagFinding struct {
	ID       string   `json:"id"`
	Severity string   `json:"severity"` // critical, warning
	Title    string   `json:"title"`
	Cause    string   `json:"cause"`
	Fix      string   `json:"fix"`
	Tab      string   `json:"tab,omitempty"`
	Evidence []string `json:"evidence,omitempty"`
}

// lastExit: how the server's container last stopped.
type lastExit struct {
	Reason string `json:"reason,omitempty"` // OOMKilled, Error, Completed…
	Code   int32  `json:"code"`
	At     int64  `json:"at,omitempty"`
}

var logEscRe = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07]*\x07`)

// cleanLog strips colours and a leading RFC 3339 timestamp from a console line.
func cleanLog(l string) string {
	l = logEscRe.ReplaceAllString(l, "")
	if len(l) > 30 && l[4] == '-' && l[10] == 'T' {
		if i := strings.IndexByte(l, ' '); i > 0 && i < 40 {
			l = l[i+1:]
		}
	}
	return strings.TrimRight(l, "\r\n ")
}

// diagnose matches the rules against the logs (oldest first) and the last exit. state carries the current status.
func diagnose(lang string, lines []string, st State, exit *lastExit) []diagFinding {
	out := []diagFinding{}
	seen := map[string]bool{}
	add := func(f diagFinding) {
		if !seen[f.ID+f.Title] {
			seen[f.ID+f.Title] = true
			out = append(out, f)
		}
	}
	// what Kubernetes says first: it is certain
	reason := st.Reason
	if exit != nil && exit.Reason == "OOMKilled" || strings.Contains(reason, "OOMKilled") {
		add(diagFinding{ID: "oom-killed", Severity: "critical", Tab: "limits",
			Title: tr(lang, "The server ran out of memory and was killed"),
			Cause: tr(lang, "It used more than its memory limit, so Kubernetes stopped it (OOMKilled)."),
			Fix:   tr(lang, "Raise the memory limit (administrators: Admin → Servers), or make the server use less: fewer plugins or mods, a smaller view-distance.")})
	}
	if strings.Contains(reason, "ImagePull") || strings.Contains(reason, "ErrImage") || strings.Contains(reason, "InvalidImageName") {
		add(diagFinding{ID: "image", Severity: "critical", Tab: "startup", Evidence: []string{clipLine(reason, 300)},
			Title: tr(lang, "The server's image can't be downloaded"),
			Cause: tr(lang, "The image name is wrong, the tag was removed, or the registry is private or unreachable."),
			Fix:   tr(lang, "Check the image in the Startup tab and pick one of the template's images.")})
	}
	if strings.Contains(reason, "CreateContainerConfigError") || strings.Contains(reason, "CreateContainerError") || strings.Contains(reason, "RunContainerError") {
		add(diagFinding{ID: "container-config", Severity: "critical", Tab: "startup", Evidence: []string{clipLine(reason, 300)},
			Title: tr(lang, "The container couldn't be created"),
			Cause: tr(lang, "Kubernetes refused the server's container: usually its startup command or image."),
			Fix:   tr(lang, "Check the startup command and the image in the Startup tab.")})
	}

	// the previous container's lines and the console's history overlap: each line counts once
	clean := make([]string, 0, len(lines))
	dup := map[string]bool{}
	for _, l := range lines {
		if l = cleanLog(l); l != "" && !dup[l] {
			dup[l] = true
			clean = append(clean, l)
		}
	}
	stopped := st.Status == "crashed" || exit != nil && exit.Code != 0 && exit.Code != 143
	precise := false
	for pass := 0; pass < 2; pass++ { // precise rules first, generic ones only if nothing precise matched
		for _, r := range diagRules {
			if r.generic != (pass == 1) || pass == 1 && (precise || len(out) > 0) || r.needsStop && !stopped {
				continue
			}
			var hits []string
			var last []string
			for _, l := range clean {
				if m := r.re.FindStringSubmatch(l); m != nil && (r.skip == nil || !r.skip(m)) {
					hits = append(hits, l)
					last = m
				}
			}
			if len(hits) < max(1, r.min) {
				continue
			}
			var args []any
			if r.args != nil {
				args = r.args(last)
			}
			// the title takes the first arguments; the cause, the ones after them; the fix, from the first
			nt := min(strings.Count(r.title, "%s"), len(args))
			f := diagFinding{ID: r.id, Severity: r.severity, Tab: r.tab, Title: tr(lang, r.title, args[:nt]...), Cause: tr(lang, r.cause), Fix: tr(lang, r.fix)}
			if n := strings.Count(r.cause, "%s"); n > 0 && len(args) >= nt+n {
				f.Cause = tr(lang, r.cause, args[nt:nt+n]...)
			}
			if n := strings.Count(r.fix, "%s"); n > 0 && len(args) >= n {
				f.Fix = tr(lang, r.fix, args[:n]...)
			}
			for i := max(0, len(hits)-3); i < len(hits); i++ {
				f.Evidence = append(f.Evidence, clipLine(hits[i], 300))
			}
			add(f)
			if !r.generic {
				precise = true
			}
		}
	}

	// it crashed and nothing is recognised: say how it exited, with its last lines
	if len(out) == 0 && stopped {
		code := int32(0)
		title := tr(lang, "The server crashed")
		if exit != nil {
			code = exit.Code
			title = tr(lang, "The program stopped with exit code %d", code)
		}
		f := diagFinding{ID: "exit", Severity: "critical", Title: title,
			Cause: tr(lang, "Nothing in its last lines matches a known problem."),
			Fix:   tr(lang, "Its last lines (below) usually say why; check the startup command and the files it needs.")}
		if code == 137 {
			f.Cause = tr(lang, "Code 137: it was killed, usually for using too much memory.")
		}
		for i := max(0, len(clean)-5); i < len(clean); i++ {
			f.Evidence = append(f.Evidence, clipLine(clean[i], 300))
		}
		add(f)
	}
	return out
}

// LastExit: how the main container of a server last terminated (nil if it never did).
func (k *Kube) LastExit(id string) *lastExit {
	pod, err := k.pods.Pods(k.ns).Get(podName(id))
	if err != nil {
		return nil
	}
	for _, cs := range pod.Status.ContainerStatuses {
		if cs.Name != mainCtr {
			continue
		}
		t := cs.State.Terminated
		if t == nil {
			t = cs.LastTerminationState.Terminated
		}
		if t != nil {
			return &lastExit{Reason: t.Reason, Code: t.ExitCode, At: t.FinishedAt.Unix()}
		}
	}
	return nil
}

// ContainerLogs: the last lines of the server's container, or of the one before it when Kubernetes restarted it.
func (k *Kube) ContainerLogs(ctx context.Context, id string, tail int64, previous bool) []string {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	opts := &corev1.PodLogOptions{Container: mainCtr, Previous: previous, TailLines: &tail}
	raw, err := k.cs.CoreV1().Pods(k.ns).GetLogs(podName(id), opts).DoRaw(ctx)
	if err != nil {
		return nil
	}
	return strings.Split(string(raw), "\n")
}

// crashLogs gathers what the diagnosis reads: the state, the last exit, and the last lines — the previous
// container's when Kubernetes restarted it, then the console's history (the live container's last lines when nobody
// watches the console: no log stream is started for it).
func (a *App) crashLogs(ctx context.Context, id string) (State, *lastExit, []string) {
	st := State{Status: "offline"}
	if a.kube == nil {
		return st, nil, nil
	}
	st = a.state(id)
	exit := a.kube.LastExit(id)
	var lines []string
	if st.Restarts > 0 || st.Status == "crashed" {
		lines = a.kube.ContainerLogs(ctx, id, 400, true)
	}
	var history []string
	if h := a.peekHub(id); h != nil {
		history = h.snapshot()
	}
	if len(history) == 0 {
		history = a.kube.ContainerLogs(ctx, id, 600, false)
	}
	lines = append(lines, history...)
	if len(lines) > 1500 {
		lines = lines[len(lines)-1500:]
	}
	return st, exit, lines
}

// GET /api/servers/{id}/diagnosis
func (a *App) handleDiagnosis(w http.ResponseWriter, r *http.Request, c *Ctx) {
	st, exit, lines := a.crashLogs(r.Context(), c.Server.ID)
	writeJSON(w, 200, map[string]any{
		"status": st.Status, "reason": st.Reason, "restarts": st.Restarts, "lastExit": exit,
		"lines": len(lines), "findings": diagnose(langOf(r), lines, st, exit), "at": now(),
	})
}

// clipLine trims a log line to n bytes, on a rune boundary.
func clipLine(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return strings.TrimSpace(s[:n]) + "…"
}
