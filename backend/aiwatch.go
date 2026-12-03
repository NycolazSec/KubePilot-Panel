package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"
)

// tcpcat's AI on its own (Admin → tcpcat AI). The exposure check (exposure.go) runs once a day, and again soon after
// the agents restart (their last results live in memory), unless an administrator turns it off. When the AI finds
// a port to fix that it hadn't flagged at the last run, the administrators get an alert (event "exposure").

const (
	exposureEvery    = 24 * time.Hour
	exposureRetry    = time.Hour       // no results yet (agents restarted, a run failed): ask again after that
	exposureFirst    = 5 * time.Minute // after the panel starts, the agents report first
	exposureTick     = time.Minute
	exposureAutoKey  = "exposure_auto"
	exposureDeepKey  = "exposure_deep"
	exposureAlertKey = "exposure_alerted"
	exposureAlertMax = 10 // ports listed in one alert
)

// onSetting: a setting that is on unless turned off.
func (db *DB) onSetting(key string) bool {
	var v string
	if db.QueryRow(`SELECT value FROM settings WHERE key=?`, key).Scan(&v) == nil {
		return v != "off"
	}
	return true
}

func (db *DB) setOnSetting(key string, on bool) error {
	v := "on"
	if !on {
		v = "off"
	}
	_, err := db.Exec(`INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, v)
	return err
}

// exposureAuto: the check runs every day by itself.
func (db *DB) exposureAuto() bool            { return db.onSetting(exposureAutoKey) }
func (db *DB) setExposureAuto(on bool) error { return db.setOnSetting(exposureAutoKey, on) }

// exposureDeep: tcpcat's AI takes its time (`ai explain --deep`): it verifies each hypothesis with read-only
// follow-up probes, profiles the machine and plans the fixes. A few minutes instead of a few seconds.
func (db *DB) exposureDeep() bool            { return db.onSetting(exposureDeepKey) }
func (db *DB) setExposureDeep(on bool) error { return db.setOnSetting(exposureDeepKey, on) }

// exposureAlerted: the ports the last alert was about ("node addr port"), so the next runs only tell what is new.
func (db *DB) exposureAlerted() []string {
	var raw string
	var out []string
	if db.QueryRow(`SELECT value FROM settings WHERE key=?`, exposureAlertKey).Scan(&raw) == nil {
		_ = json.Unmarshal([]byte(raw), &out)
	}
	return out
}

func (db *DB) setExposureAlerted(keys []string) error {
	b, _ := json.Marshal(keys)
	_, err := db.Exec(`INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, exposureAlertKey, string(b))
	return err
}

// migrateExposureAlert turns the exposure alert on, once, for administrators who saved their alerts before it
// existed (new panels have it in the defaults). Turned off after that, it stays off.
func (db *DB) migrateExposureAlert() error {
	var done string
	if db.QueryRow(`SELECT value FROM settings WHERE key='alerts_exposure'`).Scan(&done) == nil {
		return nil
	}
	var raw string
	if db.QueryRow(`SELECT value FROM settings WHERE key='alerts'`).Scan(&raw) == nil {
		if err := db.updateAdminAlerts(func(ch *alertChannel) {
			if !slices.Contains(ch.Events, "exposure") {
				ch.Events = append(ch.Events, "exposure")
			}
		}); err != nil {
			return err
		}
	}
	_, err := db.Exec(`INSERT INTO settings(key,value) VALUES('alerts_exposure','1') ON CONFLICT(key) DO NOTHING`)
	return err
}

// toFix: a port that shouldn't be open: a cluster port, whatever tcpcat's AI says to fix, and a port the panel
// doesn't know when the AI has nothing to say about it (an AI verdict on such a port wins: review or ok).
func (p exposedPort) toFix() bool {
	return p.Kind == "cluster" || p.AI != nil && p.AI.Verdict == "fix" || p.Kind == "other" && p.AI == nil
}

// exposureSummary: the latest results in a few numbers (Admin → Overview, the tcpcat AI page).
type exposureSummary struct {
	Available bool  `json:"available"` // the firewall agents run (shield.enabled) and there are two machines or more
	Machines  int   `json:"machines"`
	Fix       int   `json:"fix"`
	Review    int   `json:"review"`
	OK        int   `json:"ok"`
	At        int64 `json:"at"` // when the newest result came (0: none)
	Running   bool  `json:"running"`
	Auto      bool  `json:"auto"`
	Deep      bool  `json:"deep"`
}

func summarize(views []exposureView) (s exposureSummary) {
	for _, v := range views {
		s.At = max(s.At, v.At)
		for _, p := range v.Open {
			switch {
			case p.toFix():
				s.Fix++
			case p.AI != nil && p.AI.Verdict == "review":
				s.Review++
			default:
				s.OK++
			}
		}
	}
	return s
}

// exposureState: what the agents last reported, enough to show it in any language.
type exposureState struct {
	statuses  []shieldNodeStatus
	requested int64 // the latest request (UnixMilli), 0: none since the panel started
	guard     []int
	machines  []ClusterNode
}

func (a *App) exposureState(ctx context.Context) exposureState {
	machines := a.clusterNodeList(ctx)
	a.shield.mu.Lock()
	requested := a.shield.audit
	a.shield.mu.Unlock()
	return exposureState{statuses: a.shieldStatus(ctx), requested: requested, guard: a.guardPorts(ctx, a.db.ShieldSettings(), machines), machines: machines}
}

func (a *App) exposureViews(st exposureState, lang string) ([]exposureView, bool) {
	return a.exposure(st.statuses, st.requested, st.guard, lang)
}

func (a *App) exposureSummary(ctx context.Context) exposureSummary {
	if !a.cfg.Shield {
		return exposureSummary{}
	}
	st := a.exposureState(ctx)
	views, running := a.exposureViews(st, "en")
	s := summarize(views)
	s.Available, s.Machines, s.Running, s.Auto, s.Deep = len(st.machines) >= 2, len(st.machines), running, a.db.exposureAuto(), a.db.exposureDeep()
	return s
}

// requestAudit asks every agent to check the other machines (POST /api/admin/firewall/audit, or the daily run), as
// deep as the setting says.
func (a *App) requestAudit() int64 {
	deep := a.db.exposureDeep()
	a.shield.mu.Lock()
	a.shield.audit, a.shield.deep = time.Now().UnixMilli(), deep
	id := a.shield.audit
	a.shield.mu.Unlock()
	a.shieldChanged()
	return id
}

func (a *App) exposureLoop(ctx context.Context) {
	if !a.cfg.Shield {
		return
	}
	started := time.Now()
	var seen int64 // the run whose results were last looked at for alerts
	t := time.NewTicker(exposureTick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if time.Since(started) >= exposureFirst && a.exposureStep(a.exposureState(ctx), &seen, now()) {
			a.requestAudit()
			a.db.LogActivity("", nil, "", "admin.firewall.audit", "auto")
		}
	}
}

// exposureStep alerts on a run that has just finished, and says whether to start a new one: the last results are a
// day old, or there are none (the agents restarted) and nothing was asked within the hour.
func (a *App) exposureStep(st exposureState, seen *int64, at int64) bool {
	views, running := a.exposureViews(st, "en")
	if !running && st.requested > 0 && st.requested != *seen && len(views) > 0 {
		*seen = st.requested
		a.exposureAlert(st, views)
	}
	if running || len(st.machines) < 2 || !a.db.exposureAuto() {
		return false
	}
	if at-st.requested/1000 < int64(exposureRetry/time.Second) {
		return false // asked a moment ago: wait for it (or retry a failed run later)
	}
	newest := summarize(views).At
	return newest == 0 || at-newest >= int64(exposureEvery/time.Second)
}

func exposureKey(node, addr string, port int) string {
	return fmt.Sprintf("%s %s %d", node, addr, port)
}

// exposureAlert tells the administrators about the ports to fix this run found and the last alert didn't mention.
func (a *App) exposureAlert(st exposureState, views []exposureView) {
	type hit struct {
		node, addr string
		port       int
	}
	var hits []hit
	var keys []string
	for _, v := range views {
		for _, p := range v.Open {
			if p.toFix() {
				hits = append(hits, hit{v.Node, v.Addr, p.Port})
				keys = append(keys, exposureKey(v.Node, v.Addr, p.Port))
			}
		}
	}
	before := a.db.exposureAlerted()
	_ = a.db.setExposureAlerted(keys)
	var fresh []hit
	for i, k := range keys {
		if !slices.Contains(before, k) {
			fresh = append(fresh, hits[i])
		}
	}
	if len(fresh) == 0 {
		return
	}
	sort.Slice(fresh, func(i, j int) bool {
		if fresh[i].node != fresh[j].node {
			return fresh[i].node < fresh[j].node
		}
		if fresh[i].addr != fresh[j].addr {
			return fresh[i].addr < fresh[j].addr
		}
		return fresh[i].port < fresh[j].port
	})
	a.raise(alertJob{topic: "exposure", render: func(lang string) alertMsg {
		// each port with the AI's title in the reader's language, else what the panel knows of it
		local, _ := a.exposureViews(st, lang)
		titles := map[string]string{}
		for _, v := range local {
			for _, p := range v.Open {
				title := tr(lang, "a port the cluster doesn't need open to the Internet")
				if p.AI != nil && p.AI.Title != "" {
					title = p.AI.Title
				}
				titles[exposureKey(v.Node, v.Addr, p.Port)] = title
			}
		}
		var lines []string
		for i, h := range fresh {
			if i == exposureAlertMax {
				lines = append(lines, tr(lang, "and %d more", len(fresh)-i))
				break
			}
			addr := h.addr
			if strings.Contains(addr, ":") {
				addr = "[" + addr + "]"
			}
			lines = append(lines, fmt.Sprintf("• %s %s:%d: %s", h.node, addr, h.port, titles[exposureKey(h.node, h.addr, h.port)]))
		}
		title := tr(lang, "tcpcat's AI found a port to close")
		if len(fresh) > 1 {
			title = tr(lang, "tcpcat's AI found %d ports to close", len(fresh))
		}
		m := alertMsg{Title: title, Text: strings.Join(lines, "\n"), Level: "warning"}
		if a.cfg.PublicURL != "" {
			m.URL, m.Button = a.cfg.PublicURL+"/admin/ai", tr(lang, "Open tcpcat's AI")
		}
		return m
	}})
}

// PUT /api/admin/firewall/audit {auto, deep}: the daily run on or off, the deep analysis on or off.
func (a *App) handleAdminExposureAuto(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		Auto *bool `json:"auto"`
		Deep *bool `json:"deep"`
	}
	if err := readJSON(r, &in); err != nil || in.Auto == nil && in.Deep == nil {
		writeErr(w, r, errCode(400, "Say whether the check runs by itself (auto) or deep (deep): true or false"))
		return
	}
	for _, s := range []struct {
		v   *bool
		set func(bool) error
		act string
	}{{in.Auto, a.db.setExposureAuto, "admin.firewall.audit.auto"}, {in.Deep, a.db.setExposureDeep, "admin.firewall.audit.deep"}} {
		if s.v == nil {
			continue
		}
		if err := s.set(*s.v); err != nil {
			writeErr(w, r, err)
			return
		}
		a.db.LogActivity("", u, clientIP(r), s.act, fmt.Sprint(*s.v))
	}
	writeJSON(w, 200, map[string]bool{"auto": a.db.exposureAuto(), "deep": a.db.exposureDeep()})
}
