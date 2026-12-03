package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Alerts: the panel tells people what happens to their servers — on Discord through a webhook, and by email.
// Per server (its Alerts tab): a crash, with the probable cause from the diagnosis (diagnose.go); back online; the
// disk almost full; an attack the anti-DDoS drops, and its end. For administrators (Admin → Settings): the same for
// every server, and the machines of the cluster going down and coming back. Whoever may change a server's settings
// sets its webhook and its events; each user turns emails on for themselves.

const (
	alertEvery     = 15 * time.Second
	crashQuiet     = 10 * time.Minute // at most one crash alert per server in that time (crash loops, flapping)
	recoveredAfter = 2 * time.Minute  // running that long after a crash: it is back
	diskAlertPct   = 90
	diskRearmPct   = 85
	attackPPS      = 200 // packets per second the anti-DDoS drops for one server: an attack
	attackCalmPPS  = 20
	attackCalmFor  = 5 * time.Minute
	nodeDownAfter  = time.Minute
	alertQueue     = 64

	// Discord webhooks are always sent here: only the id and token come from the user.
	discordWebhooks = "https://discord.com/api/webhooks/"
)

var (
	serverAlertEvents = []string{"crash", "recovered", "disk", "attack"}
	adminAlertEvents  = []string{"crash", "recovered", "disk", "attack", "node", "exposure"}
	defaultAdminAlert = []string{"attack", "node", "exposure"}
)

const alertSchema = `
CREATE TABLE IF NOT EXISTS server_alerts (
	server_id TEXT PRIMARY KEY REFERENCES servers(id) ON DELETE CASCADE,
	webhook TEXT NOT NULL DEFAULT '',
	events TEXT NOT NULL DEFAULT '',
	lang TEXT NOT NULL DEFAULT 'en',
	last_error TEXT NOT NULL DEFAULT '',
	last_sent INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS alert_emails (
	server_id TEXT NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	lang TEXT NOT NULL DEFAULT 'en',
	PRIMARY KEY (server_id, user_id)
) WITHOUT ROWID;
`

// ---------- Channels

// alertChannel: where a server's alerts (or the administrators') go, and which ones.
type alertChannel struct {
	Webhook   string            `json:"webhook"` // "<id>/<token>" of a Discord webhook ("" = none)
	Events    []string          `json:"events"`
	Lang      string            `json:"lang"`
	LastError string            `json:"lastError"`
	LastSent  int64             `json:"lastSent"`
	Emails    map[string]string `json:"emails,omitempty"` // administrators only: user id → language
}

func onlyEvents(events, allowed []string) []string {
	out := []string{}
	for _, e := range events {
		if slices.Contains(allowed, e) && !slices.Contains(out, e) {
			out = append(out, e)
		}
	}
	return out
}

func (db *DB) serverAlerts(id string) alertChannel {
	ch := alertChannel{Events: slices.Clone(serverAlertEvents), Lang: "en"}
	var events string
	if db.QueryRow(`SELECT webhook, events, lang, last_error, last_sent FROM server_alerts WHERE server_id=?`, id).
		Scan(&ch.Webhook, &events, &ch.Lang, &ch.LastError, &ch.LastSent) == nil {
		ch.Events = onlyEvents(strings.Split(events, ","), serverAlertEvents)
	}
	return ch
}

func (db *DB) saveServerAlerts(id string, ch alertChannel) error {
	_, err := db.Exec(`INSERT INTO server_alerts(server_id, webhook, events, lang, last_error) VALUES(?,?,?,?,?)
		ON CONFLICT(server_id) DO UPDATE SET webhook=excluded.webhook, events=excluded.events, lang=excluded.lang, last_error=excluded.last_error`,
		id, ch.Webhook, strings.Join(ch.Events, ","), ch.Lang, ch.LastError)
	return err
}

type alertSub struct {
	UserID int64
	Lang   string
}

func (db *DB) alertEmails(serverID string) []alertSub {
	rows, err := db.Query(`SELECT user_id, lang FROM alert_emails WHERE server_id=?`, serverID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []alertSub
	for rows.Next() {
		var s alertSub
		if rows.Scan(&s.UserID, &s.Lang) == nil {
			out = append(out, s)
		}
	}
	return out
}

func (db *DB) setAlertEmail(serverID string, userID int64, on bool, lang string) error {
	if !on {
		_, err := db.Exec(`DELETE FROM alert_emails WHERE server_id=? AND user_id=?`, serverID, userID)
		return err
	}
	_, err := db.Exec(`INSERT INTO alert_emails(server_id, user_id, lang) VALUES(?,?,?) ON CONFLICT(server_id, user_id) DO UPDATE SET lang=excluded.lang`,
		serverID, userID, lang)
	return err
}

func (db *DB) alertEmailOn(serverID string, userID int64) bool {
	var n int
	_ = db.QueryRow(`SELECT COUNT(*) FROM alert_emails WHERE server_id=? AND user_id=?`, serverID, userID).Scan(&n)
	return n > 0
}

// The administrators' channel lives in the settings table.
var adminAlertsMu sync.Mutex

func (db *DB) adminAlerts() alertChannel {
	ch := alertChannel{Events: slices.Clone(defaultAdminAlert), Lang: "en", Emails: map[string]string{}}
	var raw string
	if db.QueryRow(`SELECT value FROM settings WHERE key='alerts'`).Scan(&raw) == nil {
		_ = json.Unmarshal([]byte(raw), &ch)
		ch.Events = onlyEvents(ch.Events, adminAlertEvents)
		if ch.Emails == nil {
			ch.Emails = map[string]string{}
		}
	}
	return ch
}

// updateAdminAlerts changes the administrators' channel under a lock (the sender writes its last error too).
func (db *DB) updateAdminAlerts(f func(ch *alertChannel)) error {
	adminAlertsMu.Lock()
	defer adminAlertsMu.Unlock()
	ch := db.adminAlerts()
	f(&ch)
	b, _ := json.Marshal(ch)
	_, err := db.Exec(`INSERT INTO settings(key,value) VALUES('alerts',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, string(b))
	return err
}

// ---------- Discord

var webhookRe = regexp.MustCompile(`^https://(?:(?:ptb|canary)\.)?discord(?:app)?\.com/api(?:/v\d{1,2})?/webhooks/(\d{15,25})/([A-Za-z0-9_-]{30,100})/?(?:\?[^#\s]*)?$`)

// parseWebhook keeps the id and token of a Discord webhook address.
func parseWebhook(raw string) (string, error) {
	m := webhookRe.FindStringSubmatch(strings.TrimSpace(raw))
	if m == nil {
		return "", errCode(400, "This isn't a Discord webhook address: copy it from the channel's settings → Integrations → Webhooks")
	}
	return m[1] + "/" + m[2], nil
}

// webhookID: the public half of a webhook, to show which one is set.
func webhookID(ref string) string {
	id, _, _ := strings.Cut(ref, "/")
	return id
}

var alertHTTP = &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// alertMsg: one alert, in one language.
type alertMsg struct {
	Title  string
	Text   string
	Fields [][2]string // name, value
	Lines  []string    // log lines
	Level  string      // critical, warning, ok, info
	URL    string      // the page of the panel it is about
	Button string
}

var alertColors = map[string]int{"critical": 0xE5484D, "warning": 0xF5A524, "ok": 0x30A46C, "info": 0x6656E3}

var mdEscaper = strings.NewReplacer(`\`, `\\`, "*", `\*`, "_", `\_`, "~", `\~`, "`", "\\`", "|", `\|`, ">", `\>`, "#", `\#`, "[", `\[`, "]", `\]`, "(", `\(`, ")", `\)`)

// clipText cuts s to n characters (Discord counts characters), with an ellipsis.
func clipText(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// discordPayload: an embed; names and log lines can't format, link or mention anything.
func discordPayload(panel string, m alertMsg, at time.Time) []byte {
	desc := mdEscaper.Replace(m.Text)
	if m.URL != "" && m.Button != "" {
		desc += "\n\n[" + mdEscaper.Replace(m.Button) + "](" + m.URL + ")"
	}
	embed := map[string]any{
		"title":       clipText(m.Title, 256),
		"description": clipText(desc, 4000),
		"color":       alertColors[m.Level],
		"timestamp":   at.UTC().Format(time.RFC3339),
		"footer":      map[string]string{"text": clipText(panel, 200)},
	}
	if m.URL != "" {
		embed["url"] = m.URL
	}
	var fields []map[string]any
	for _, f := range m.Fields {
		fields = append(fields, map[string]any{"name": clipText(f[0], 256), "value": clipText(mdEscaper.Replace(f[1]), 1024), "inline": len([]rune(f[1])) <= 40})
	}
	if len(m.Lines) > 0 {
		var code []string
		for _, l := range m.Lines {
			code = append(code, clipText(strings.ReplaceAll(l, "`", "ˋ"), 300))
		}
		fields = append(fields, map[string]any{"name": "​", "value": "```\n" + clipText(strings.Join(code, "\n"), 1000) + "\n```"})
	}
	if fields != nil {
		embed["fields"] = fields
	}
	b, _ := json.Marshal(map[string]any{"embeds": []any{embed}, "allowed_mentions": map[string]any{"parse": []string{}}})
	return b
}

// postDiscord sends a message to a webhook, waiting out Discord's rate limit (a few seconds) twice at most.
func postDiscord(ctx context.Context, ref string, body []byte) error {
	id, token, _ := strings.Cut(ref, "/")
	for range 3 {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, discordWebhooks+id+"/"+token+"?wait=true", bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "KubePilot/"+version)
		resp, err := alertHTTP.Do(req)
		if err != nil {
			return errCode(502, "Discord can't be reached: %s", strings.ReplaceAll(err.Error(), token, "…"))
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
		resp.Body.Close()
		switch {
		case resp.StatusCode < 300:
			return nil
		case resp.StatusCode == http.StatusTooManyRequests:
			wait := 2 * time.Second
			if s, err := strconv.ParseFloat(resp.Header.Get("Retry-After"), 64); err == nil && s > 0 {
				wait = time.Duration(min(s, 30) * float64(time.Second))
			}
			select {
			case <-time.After(wait):
			case <-ctx.Done():
				return ctx.Err()
			}
		case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusUnauthorized:
			return errCode(400, "Discord doesn't know this webhook any more: it was deleted, or its address changed")
		default:
			var e struct {
				Message string `json:"message"`
			}
			_ = json.Unmarshal(raw, &e)
			return errCode(502, "Discord refused the message (%d %s)", resp.StatusCode, clipText(e.Message, 200))
		}
	}
	return errCode(502, "Discord limits this webhook for now: try again in a minute")
}

// ---------- Sending

type alertJob struct {
	topic  string  // the event people subscribe to: crash, recovered, disk, attack, node, exposure
	server *Server // nil: about the cluster
	render func(lang string) alertMsg
}

func (a *App) raise(j alertJob) {
	select {
	case a.alertQ <- j:
	default:
		log.Printf("alerts: queue full, %s alert dropped", j.topic)
	}
}

func (a *App) alertWorker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case j := <-a.alertQ:
			a.deliver(ctx, j)
		}
	}
}

// deliver sends one alert to the server's channel and subscribers, then to the administrators' — each person
// once, in their language.
func (a *App) deliver(ctx context.Context, j alertJob) {
	panel := a.db.Settings().PanelName
	msgs := map[string]alertMsg{}
	msg := func(lang string) alertMsg {
		if m, ok := msgs[lang]; ok {
			return m
		}
		m := j.render(lang)
		msgs[lang] = m
		return m
	}
	emailed := map[int64]bool{}
	if j.server != nil {
		ch := a.db.serverAlerts(j.server.ID)
		if slices.Contains(ch.Events, j.topic) {
			if ch.Webhook != "" {
				err := postDiscord(ctx, ch.Webhook, discordPayload(panel, msg(ch.Lang), time.Now()))
				a.serverAlertResult(j.server.ID, ch.Lang, err)
			}
			for _, sub := range a.db.alertEmails(j.server.ID) {
				u, err := a.db.UserByID(sub.UserID)
				if err != nil {
					continue
				}
				if _, ok := a.permsFor(u, j.server); !ok || emailed[u.ID] {
					continue
				}
				emailed[u.ID] = true
				a.mailAlert(ctx, u, panel, msg(sub.Lang), tr(sub.Lang, "You get this email because you turned on the alerts of %s. Turn them off in its Alerts tab.", j.server.Name))
			}
		}
	}
	adm := a.db.adminAlerts()
	if !slices.Contains(adm.Events, j.topic) {
		return
	}
	if adm.Webhook != "" {
		err := postDiscord(ctx, adm.Webhook, discordPayload(panel, msg(adm.Lang), time.Now()))
		a.adminAlertResult(adm.Lang, err)
	}
	for id, lang := range adm.Emails {
		uid, _ := strconv.ParseInt(id, 10, 64)
		u, err := a.db.UserByID(uid)
		if err != nil || !u.IsAdmin || emailed[u.ID] {
			continue
		}
		emailed[u.ID] = true
		a.mailAlert(ctx, u, panel, msg(lang), tr(lang, "You get this email because you turned on the administrators' alerts. Turn them off in Admin → Settings."))
	}
}

func (a *App) serverAlertResult(id, lang string, err error) {
	if err != nil {
		log.Printf("alerts: server %s: discord: %v", id, err)
		_, _ = a.db.Exec(`UPDATE server_alerts SET last_error=? WHERE server_id=?`, trErr(lang, err), id)
		return
	}
	_, _ = a.db.Exec(`UPDATE server_alerts SET last_error='', last_sent=? WHERE server_id=?`, now(), id)
}

func (a *App) adminAlertResult(lang string, err error) {
	if err != nil {
		log.Printf("alerts: administrators: discord: %v", err)
	}
	_ = a.db.updateAdminAlerts(func(ch *alertChannel) {
		if err != nil {
			ch.LastError = trErr(lang, err)
		} else {
			ch.LastError, ch.LastSent = "", now()
		}
	})
}

func (a *App) mailAlert(ctx context.Context, u *User, panel string, m alertMsg, footer string) error {
	if a.mail == nil || u.Email == "" {
		return nil
	}
	c := mailContent{Panel: panel, Title: m.Title, Paragraphs: strings.Split(m.Text, "\n"), Footer: footer}
	for _, f := range m.Fields {
		c.Paragraphs = append(c.Paragraphs, f[0]+": "+f[1])
	}
	for _, l := range m.Lines {
		c.Paragraphs = append(c.Paragraphs, "› "+clipText(l, 300))
	}
	if m.URL != "" {
		c.Button, c.URL = m.Button, m.URL
	}
	msg, err := c.render("[" + panel + "] " + m.Title)
	if err == nil {
		ctx, cancel := context.WithTimeout(ctx, mailTimeout+15*time.Second)
		defer cancel()
		err = a.mail.send(ctx, u.Email, msg)
	}
	if err != nil {
		log.Printf("alerts: email to user %d: %v", u.ID, err)
	}
	return err
}

// ---------- What happened

// serverWatch follows one server between two checks.
type serverWatch struct {
	seen        bool
	status      string
	restarts    int32
	inCrash     bool      // between a crash and two minutes of running again (or a stop)
	alerted     bool      // this crash was told
	alertedDown bool      // … while the server was down (not restarted at once)
	lastAlert   time.Time // the last crash alert
	upSince     time.Time

	diskSeen bool
	diskHigh bool

	attack    bool
	calmSince time.Time
	peak      float64
}

// crashStep: what the server's new state means — "crash" (down tells whether it is still down), "recovered" or "".
// clean: the container's last exit was a normal one (code 0, a "stop" typed in the console): no crash.
func (w *serverWatch) crashStep(st State, clean bool, t time.Time) (event string, down bool) {
	if !w.seen { // the panel just started: what is already broken was told before
		w.seen, w.status, w.restarts, w.inCrash = true, st.Status, st.Restarts, st.Status == "crashed"
		return "", false
	}
	restarted := st.Restarts > w.restarts && !clean
	crashed := st.Status == "crashed" && w.status != "crashed"
	w.status, w.restarts = st.Status, st.Restarts
	down = st.Status == "crashed"
	switch {
	case restarted || crashed:
		w.upSince = time.Time{}
		if st.Status == "running" { // Kubernetes restarted it: up since now
			w.upSince = t
		}
		if !w.inCrash {
			w.inCrash, w.alerted, w.alertedDown = true, false, false
		}
		if !w.alerted && t.Sub(w.lastAlert) >= crashQuiet {
			w.alerted, w.alertedDown, w.lastAlert = true, down, t
			return "crash", down
		}
		if w.alerted && !w.alertedDown && down && t.Sub(w.lastAlert) >= time.Minute { // restarted, then it stayed down
			w.alertedDown, w.lastAlert = true, t
			return "crash", true
		}
	case !w.inCrash:
	case st.Status == "running":
		if w.upSince.IsZero() {
			w.upSince = t
		}
		if t.Sub(w.upSince) >= recoveredAfter {
			w.inCrash = false
			if w.alertedDown {
				return "recovered", false
			}
		}
	case st.Status == "offline" || st.Status == "sleeping" || st.Status == "stopping":
		w.inCrash = false // stopped by someone: no news to give
	}
	return "", false
}

// diskStep: true when the disk passes 90 % of its limit (once, until it goes back under 85 %).
func (w *serverWatch) diskStep(used, limit int64) bool {
	if used <= 0 || limit <= 0 { // not measured yet
		return false
	}
	pct := used * 100 / limit
	if !w.diskSeen {
		w.diskSeen, w.diskHigh = true, pct >= diskAlertPct
		return false
	}
	switch {
	case !w.diskHigh && pct >= diskAlertPct:
		w.diskHigh = true
		return true
	case w.diskHigh && pct < diskRearmPct:
		w.diskHigh = false
	}
	return false
}

// attackStep: "attack" when the anti-DDoS starts dropping a flood for the server, "attack-over" five quiet
// minutes later.
func (w *serverWatch) attackStep(pps float64, t time.Time) string {
	switch {
	case pps >= attackPPS:
		w.calmSince = time.Time{}
		w.peak = max(w.peak, pps)
		if !w.attack {
			w.attack = true
			return "attack"
		}
	case w.attack && pps < attackCalmPPS:
		if w.calmSince.IsZero() {
			w.calmSince = t
		} else if t.Sub(w.calmSince) >= attackCalmFor {
			w.attack = false
			return "attack-over"
		}
	case w.attack:
		w.calmSince = time.Time{}
	}
	return ""
}

type dropSample struct {
	since, updated int64
	value          uint64
}

type nodeWatch struct {
	seen      bool
	downSince time.Time
	alerted   bool
}

type alertWatch struct {
	servers map[string]*serverWatch
	drops   map[string]dropSample // by node and server
	nodes   map[string]*nodeWatch
}

// dropRates: packets per second the anti-DDoS dropped for each server since the last reports of the machines.
func (w *alertWatch) dropRates(nodes []shieldNodeStatus) map[string]float64 {
	rates := map[string]float64{}
	for _, n := range nodes {
		for id, v := range n.Servers {
			key := n.Node + "/" + id
			prev, ok := w.drops[key]
			w.drops[key] = dropSample{since: n.Since, updated: n.Updated, value: v}
			if !ok || prev.since != n.Since || v < prev.value || n.Updated <= prev.updated { // new agent, or nothing new
				continue
			}
			rates[id] += float64(v-prev.value) / float64(n.Updated-prev.updated)
		}
	}
	return rates
}

// nodeStep: "node" when a machine has been down a minute, "node-up" when it answers again.
func (w *nodeWatch) step(ready bool, t time.Time) string {
	if !w.seen {
		w.seen = true
		if ready {
			return ""
		}
	}
	switch {
	case !ready && w.downSince.IsZero():
		w.downSince = t
	case !ready && !w.alerted && t.Sub(w.downSince) >= nodeDownAfter:
		w.alerted = true
		return "node"
	case ready && !w.downSince.IsZero():
		told := w.alerted
		w.downSince, w.alerted = time.Time{}, false
		if told {
			return "node-up"
		}
	}
	return ""
}

func (a *App) alertLoop(ctx context.Context) {
	if a.kube == nil {
		return
	}
	go a.alertWorker(ctx)
	w := &alertWatch{servers: map[string]*serverWatch{}, drops: map[string]dropSample{}, nodes: map[string]*nodeWatch{}}
	t := time.NewTicker(alertEvery)
	defer t.Stop()
	for {
		a.checkAlerts(ctx, w, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (a *App) checkAlerts(ctx context.Context, w *alertWatch, t time.Time) {
	servers, err := a.db.AllServers()
	if err != nil {
		return
	}
	var rates map[string]float64
	if a.cfg.Shield {
		rates = w.dropRates(a.shieldStatus(ctx))
	}
	live := map[string]bool{}
	for _, s := range servers {
		live[s.ID] = true
		sw := w.servers[s.ID]
		if sw == nil {
			sw = &serverWatch{}
			w.servers[s.ID] = sw
		}
		if s.Suspended {
			continue
		}
		st := a.state(s.ID)
		clean := false
		if st.Restarts > sw.restarts {
			e := a.kube.LastExit(s.ID)
			clean = e != nil && e.Code == 0
		}
		if ev, down := sw.crashStep(st, clean, t); ev == "crash" {
			a.raise(a.crashAlert(ctx, s, down))
		} else if ev == "recovered" {
			a.raise(alertJob{topic: "recovered", server: s, render: func(lang string) alertMsg {
				return a.serverMsg(lang, s, "ok", tr(lang, "%s is back online", s.Name), tr(lang, "It has been running for two minutes since its crash."))
			}})
		}
		if limit := int64(s.DiskMB) << 20; sw.diskStep(a.diskUsed(s.ID), limit) {
			used := a.diskUsed(s.ID)
			a.raise(alertJob{topic: "disk", server: s, render: func(lang string) alertMsg {
				return a.serverMsg(lang, s, "warning", tr(lang, "%s: the disk is %d%% full", s.Name, used*100/limit),
					tr(lang, "%s used of %s. When it is full, the server can no longer save and won't start: delete what isn't needed in the Files tab, or ask for more space.", humanBytes(lang, used), humanBytes(lang, limit)))
			}})
		}
		if rates != nil {
			switch sw.attackStep(rates[s.ID], t) {
			case "attack":
				pps := rates[s.ID]
				a.raise(alertJob{topic: "attack", server: s, render: func(lang string) alertMsg {
					return a.serverMsg(lang, s, "warning", tr(lang, "%s is under attack", s.Name),
						tr(lang, "The anti-DDoS is dropping about %d packets per second aimed at the server. It keeps running; players may lag.", int(pps)))
				}})
			case "attack-over":
				peak := sw.peak
				sw.peak = 0
				a.raise(alertJob{topic: "attack", server: s, render: func(lang string) alertMsg {
					return a.serverMsg(lang, s, "ok", tr(lang, "The attack on %s is over", s.Name),
						tr(lang, "Nothing unusual for five minutes. At its peak, about %d packets per second were dropped.", int(peak)))
				}})
			}
		}
	}
	for id := range w.servers {
		if !live[id] {
			delete(w.servers, id)
		}
	}
	for key := range w.drops {
		if _, id, _ := strings.Cut(key, "/"); !live[id] {
			delete(w.drops, key)
		}
	}
	a.checkNodes(ctx, w, t)
}

func (a *App) checkNodes(ctx context.Context, w *alertWatch, t time.Time) {
	nodes, err := a.kube.Nodes(ctx)
	if err != nil {
		return
	}
	live := map[string]bool{}
	for _, n := range nodes {
		live[n.Name] = true
		nw := w.nodes[n.Name]
		if nw == nil {
			nw = &nodeWatch{}
			w.nodes[n.Name] = nw
		}
		name := n.Name
		switch nw.step(n.Ready, t) {
		case "node":
			a.raise(alertJob{topic: "node", render: func(lang string) alertMsg {
				return a.adminMsg(lang, "critical", tr(lang, "The machine %s is down", name),
					tr(lang, "Kubernetes hasn't heard from it for a minute: its servers can't be reached until it is back."))
			}})
		case "node-up":
			a.raise(alertJob{topic: "node", render: func(lang string) alertMsg {
				return a.adminMsg(lang, "ok", tr(lang, "The machine %s is back", name), tr(lang, "It answers Kubernetes again."))
			}})
		}
	}
	for name := range w.nodes {
		if !live[name] {
			delete(w.nodes, name)
		}
	}
}

func (a *App) serverMsg(lang string, s *Server, level, title, text string) alertMsg {
	m := alertMsg{Title: title, Text: text, Level: level}
	if a.cfg.PublicURL != "" {
		m.URL, m.Button = a.cfg.PublicURL+"/server/"+s.ID, tr(lang, "Open the server")
	}
	return m
}

func (a *App) adminMsg(lang, level, title, text string) alertMsg {
	m := alertMsg{Title: title, Text: text, Level: level}
	if a.cfg.PublicURL != "" {
		m.URL, m.Button = a.cfg.PublicURL+"/admin/nodes", tr(lang, "Open the machines")
	}
	return m
}

// crashAlert: the crash, with the probable cause and how to fix it. The logs are read once, when it is sent.
func (a *App) crashAlert(ctx context.Context, s *Server, down bool) alertJob {
	var once sync.Once
	var st State
	var exit *lastExit
	var lines []string
	return alertJob{topic: "crash", server: s, render: func(lang string) alertMsg {
		once.Do(func() { st, exit, lines = a.crashLogs(ctx, s.ID) })
		title := tr(lang, "%s crashed", s.Name)
		if !down {
			title = tr(lang, "%s crashed and was restarted", s.Name)
		}
		findings := diagnose(lang, lines, st, exit)
		m := a.serverMsg(lang, s, "critical", title, tr(lang, "The panel found no known cause in its last lines: its console says more."))
		if len(findings) > 0 {
			f := findings[0]
			m.Text = tr(lang, "Probable cause: %s", f.Title) + "\n" + f.Cause
			m.Fields = append(m.Fields, [2]string{tr(lang, "How to fix it"), f.Fix})
			m.Lines = f.Evidence
		}
		if exit != nil {
			m.Fields = append(m.Fields, [2]string{tr(lang, "Exit"), strings.TrimSpace(fmt.Sprintf("%d %s", exit.Code, exit.Reason))})
		}
		if st.Restarts > 0 {
			m.Fields = append(m.Fields, [2]string{tr(lang, "Restarts"), strconv.Itoa(int(st.Restarts))})
		}
		return m
	}}
}

// ---------- API

type alertView struct {
	Events    []string `json:"events"`
	Available []string `json:"available"`
	Webhook   string   `json:"webhook"` // the webhook's id ("" = none): its token is never shown again
	LastError string   `json:"lastError"`
	LastSent  int64    `json:"lastSent"`
	CanEdit   bool     `json:"canEdit"`
	Mail      bool     `json:"mail"`  // the panel can send emails
	Email     string   `json:"email"` // where they go
	Emailed   bool     `json:"emailed"`
	Shield    bool     `json:"shield"` // the anti-DDoS runs (attack alerts)
}

type alertUpdate struct {
	Webhook *string  `json:"webhook"` // nil: keep; "": remove
	Events  []string `json:"events"`
}

// GET /api/servers/{id}/alerts
func (a *App) handleServerAlerts(w http.ResponseWriter, r *http.Request, c *Ctx) {
	ch := a.db.serverAlerts(c.Server.ID)
	writeJSON(w, 200, alertView{Events: ch.Events, Available: serverAlertEvents, Webhook: webhookID(ch.Webhook), LastError: ch.LastError,
		LastSent: ch.LastSent, CanEdit: c.Can("settings"), Mail: a.mail != nil, Email: c.User.Email,
		Emailed: a.db.alertEmailOn(c.Server.ID, c.User.ID), Shield: a.cfg.Shield})
}

// PUT /api/servers/{id}/alerts
func (a *App) handleServerAlertsSave(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in alertUpdate
	if err := readJSON(r, &in); err != nil {
		writeErr(w, r, err)
		return
	}
	ch := a.db.serverAlerts(c.Server.ID)
	if in.Webhook != nil {
		ch.Webhook, ch.LastError = "", ""
		if *in.Webhook != "" {
			ref, err := parseWebhook(*in.Webhook)
			if err != nil {
				writeErr(w, r, err)
				return
			}
			ch.Webhook = ref
		}
	}
	if in.Events != nil {
		ch.Events = onlyEvents(in.Events, serverAlertEvents)
	}
	ch.Lang = langOf(r)
	if err := a.db.saveServerAlerts(c.Server.ID, ch); err != nil {
		writeErr(w, r, err)
		return
	}
	c.log(a, "server.alerts.update", strings.Join(ch.Events, ", "))
	a.handleServerAlerts(w, r, c)
}

// PUT /api/servers/{id}/alerts/email: the user's own emails for this server.
func (a *App) handleServerAlertsEmail(w http.ResponseWriter, r *http.Request, c *Ctx) {
	var in struct {
		On bool `json:"on"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, r, err)
		return
	}
	if in.On && a.mail == nil {
		writeErr(w, r, errCode(409, "The panel can't send emails: an administrator has to set up SMTP first"))
		return
	}
	if err := a.db.setAlertEmail(c.Server.ID, c.User.ID, in.On, langOf(r)); err != nil {
		writeErr(w, r, err)
		return
	}
	a.handleServerAlerts(w, r, c)
}

// POST /api/servers/{id}/alerts/test: a test alert to the webhook, and to the user's email if they turned it on.
func (a *App) handleServerAlertsTest(w http.ResponseWriter, r *http.Request, c *Ctx) {
	if !a.alertTests.allow("server:" + c.Server.ID) {
		writeErr(w, r, errCode(429, "Too many tests: wait a minute"))
		return
	}
	lang := langOf(r)
	m := a.serverMsg(lang, c.Server, "info", tr(lang, "Test alert"), tr(lang, "The alerts of %s arrive here.", c.Server.Name))
	ch := a.db.serverAlerts(c.Server.ID)
	out := map[string]string{}
	if ch.Webhook != "" {
		err := postDiscord(r.Context(), ch.Webhook, discordPayload(a.db.Settings().PanelName, m, time.Now()))
		a.serverAlertResult(c.Server.ID, lang, err)
		out["discord"] = resultText(lang, err)
	}
	if a.mail != nil && a.db.alertEmailOn(c.Server.ID, c.User.ID) {
		out["email"] = resultText(lang, a.mailAlert(r.Context(), c.User, a.db.Settings().PanelName, m, ""))
	}
	if len(out) == 0 {
		writeErr(w, r, errCode(409, "Nothing to test: add a Discord webhook or turn on your emails first"))
		return
	}
	writeJSON(w, 200, out)
}

func resultText(lang string, err error) string {
	if err != nil {
		return trErr(lang, err)
	}
	return ""
}

// GET /api/admin/alerts
func (a *App) handleAdminAlerts(w http.ResponseWriter, r *http.Request, u *User) {
	ch := a.db.adminAlerts()
	_, emailed := ch.Emails[strconv.FormatInt(u.ID, 10)]
	writeJSON(w, 200, alertView{Events: ch.Events, Available: adminAlertEvents, Webhook: webhookID(ch.Webhook), LastError: ch.LastError,
		LastSent: ch.LastSent, CanEdit: true, Mail: a.mail != nil, Email: u.Email, Emailed: emailed, Shield: a.cfg.Shield})
}

// PUT /api/admin/alerts
func (a *App) handleAdminAlertsSave(w http.ResponseWriter, r *http.Request, u *User) {
	var in alertUpdate
	if err := readJSON(r, &in); err != nil {
		writeErr(w, r, err)
		return
	}
	ref := ""
	if in.Webhook != nil && *in.Webhook != "" {
		var err error
		if ref, err = parseWebhook(*in.Webhook); err != nil {
			writeErr(w, r, err)
			return
		}
	}
	err := a.db.updateAdminAlerts(func(ch *alertChannel) {
		if in.Webhook != nil {
			ch.Webhook, ch.LastError = ref, ""
		}
		if in.Events != nil {
			ch.Events = onlyEvents(in.Events, adminAlertEvents)
		}
		ch.Lang = langOf(r)
	})
	if err != nil {
		writeErr(w, r, err)
		return
	}
	a.db.LogActivity("", u, clientIP(r), "admin.alerts.update", strings.Join(a.db.adminAlerts().Events, ", "))
	a.handleAdminAlerts(w, r, u)
}

// PUT /api/admin/alerts/email
func (a *App) handleAdminAlertsEmail(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		On bool `json:"on"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, r, err)
		return
	}
	if in.On && a.mail == nil {
		writeErr(w, r, errCode(409, "The panel can't send emails: an administrator has to set up SMTP first"))
		return
	}
	lang := langOf(r)
	err := a.db.updateAdminAlerts(func(ch *alertChannel) {
		if id := strconv.FormatInt(u.ID, 10); in.On {
			ch.Emails[id] = lang
		} else {
			delete(ch.Emails, id)
		}
	})
	if err != nil {
		writeErr(w, r, err)
		return
	}
	a.handleAdminAlerts(w, r, u)
}

// POST /api/admin/alerts/test
func (a *App) handleAdminAlertsTest(w http.ResponseWriter, r *http.Request, u *User) {
	if !a.alertTests.allow("admin") {
		writeErr(w, r, errCode(429, "Too many tests: wait a minute"))
		return
	}
	lang := langOf(r)
	m := a.adminMsg(lang, "info", tr(lang, "Test alert"), tr(lang, "The administrators' alerts arrive here."))
	ch := a.db.adminAlerts()
	out := map[string]string{}
	if ch.Webhook != "" {
		err := postDiscord(r.Context(), ch.Webhook, discordPayload(a.db.Settings().PanelName, m, time.Now()))
		a.adminAlertResult(lang, err)
		out["discord"] = resultText(lang, err)
	}
	if _, on := ch.Emails[strconv.FormatInt(u.ID, 10)]; on && a.mail != nil {
		out["email"] = resultText(lang, a.mailAlert(r.Context(), u, a.db.Settings().PanelName, m, ""))
	}
	if len(out) == 0 {
		writeErr(w, r, errCode(409, "Nothing to test: add a Discord webhook or turn on your emails first"))
		return
	}
	writeJSON(w, 200, out)
}
