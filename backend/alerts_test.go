package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

const testToken = "aBcD_efGh-ijKLmnOPqrSTuvWXyz0123456789abcdefGHIJKLmnopQRstuvWXyz01"

func TestParseWebhook(t *testing.T) {
	good := map[string]string{
		"https://discord.com/api/webhooks/123456789012345678/" + testToken:                     "123456789012345678/" + testToken,
		"  https://discordapp.com/api/webhooks/123456789012345678/" + testToken + "/  ":        "123456789012345678/" + testToken,
		"https://ptb.discord.com/api/v10/webhooks/123456789012345678/" + testToken + "?wait=1": "123456789012345678/" + testToken,
	}
	for in, want := range good {
		if got, err := parseWebhook(in); err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	for _, in := range []string{
		"http://discord.com/api/webhooks/123456789012345678/" + testToken,
		"https://discord.com.evil.example/api/webhooks/123456789012345678/" + testToken,
		"https://evil.example/https://discord.com/api/webhooks/123456789012345678/" + testToken,
		"https://discord.com/api/webhooks/123456789012345678/../../users/@me",
		"https://discord.com/api/webhooks/abc/" + testToken,
		"https://user@discord.com/api/webhooks/123456789012345678/" + testToken,
		"https://discord.com/api/webhooks/123456789012345678/" + testToken + "#x",
		"",
	} {
		if _, err := parseWebhook(in); err == nil {
			t.Errorf("%q accepted", in)
		}
	}
	if webhookID("123456789012345678/"+testToken) != "123456789012345678" {
		t.Fatal("webhookID")
	}
}

func TestDiscordPayload(t *testing.T) {
	m := alertMsg{Title: "Survie crashed", Text: "**@everyone** [click](https://evil.example) # big", Level: "critical",
		Fields: [][2]string{{"How to fix it", "Raise the `memory`"}}, Lines: []string{"java.lang.OutOfMemoryError ```injected```"},
		URL: "https://panel.example.com/server/abc", Button: "Open the server"}
	var p struct {
		Embeds []struct {
			Title       string `json:"title"`
			Description string `json:"description"`
			Color       int    `json:"color"`
			URL         string `json:"url"`
			Fields      []struct{ Name, Value string }
		} `json:"embeds"`
		AllowedMentions struct {
			Parse []string `json:"parse"`
		} `json:"allowed_mentions"`
	}
	raw := discordPayload("KubePilot", m, time.Unix(0, 0))
	if err := json.Unmarshal(raw, &p); err != nil || len(p.Embeds) != 1 {
		t.Fatalf("%s: %v", raw, err)
	}
	e := p.Embeds[0]
	if p.AllowedMentions.Parse == nil || len(p.AllowedMentions.Parse) != 0 || !strings.Contains(string(raw), `"parse":[]`) {
		t.Errorf("mentions must be off: %s", raw)
	}
	if !strings.Contains(e.Description, `\*\*@everyone\*\* \[click\]\(https://evil.example\) \# big`) {
		t.Errorf("markdown must be escaped: %q", e.Description)
	}
	if !strings.HasSuffix(e.Description, "[Open the server](https://panel.example.com/server/abc)") || e.URL != m.URL || e.Color != 0xE5484D {
		t.Errorf("link, colour: %+v", e)
	}
	if len(e.Fields) != 2 || e.Fields[0].Value != "Raise the \\`memory\\`" || strings.Count(e.Fields[1].Value, "```") != 2 {
		t.Errorf("fields: %+v", e.Fields)
	}
	long := discordPayload("K", alertMsg{Title: strings.Repeat("é", 400), Text: strings.Repeat("x", 5000)}, time.Now())
	_ = json.Unmarshal(long, &p)
	if n := len([]rune(p.Embeds[0].Title)); n != 256 {
		t.Errorf("title %d characters", n)
	}
	if n := len([]rune(p.Embeds[0].Description)); n > 4096 {
		t.Errorf("description %d characters", n)
	}
}

// discordTo sends the webhooks to a test server instead of Discord.
func discordTo(t *testing.T, h http.HandlerFunc) {
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	target, _ := url.Parse(srv.URL)
	old := alertHTTP.Transport
	alertHTTP.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "discord.com" || !strings.HasPrefix(r.URL.Path, "/api/webhooks/") {
			t.Errorf("sent to %s", r.URL)
		}
		r.URL.Scheme, r.URL.Host = target.Scheme, target.Host
		return http.DefaultTransport.RoundTrip(r)
	})
	t.Cleanup(func() { alertHTTP.Transport = old })
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPostDiscord(t *testing.T) {
	ref := "123456789012345678/" + testToken
	calls := 0
	var got []byte
	discordTo(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		switch {
		case strings.Contains(r.URL.Path, "/gone"):
			w.WriteHeader(404)
		case strings.Contains(r.URL.Path, "/bad"):
			w.WriteHeader(400)
			io.WriteString(w, `{"message":"Invalid Form Body","code":50035}`)
		case calls == 1:
			w.Header().Set("Retry-After", "0.05")
			w.WriteHeader(429)
		default:
			got, _ = io.ReadAll(r.Body)
			if r.URL.Path != "/api/webhooks/"+ref || r.URL.Query().Get("wait") != "true" || r.Header.Get("Content-Type") != "application/json" {
				t.Errorf("request: %s %v", r.URL, r.Header)
			}
			w.WriteHeader(200)
		}
	})
	if err := postDiscord(context.Background(), ref, []byte(`{"embeds":[]}`)); err != nil || calls != 2 || string(got) != `{"embeds":[]}` {
		t.Fatalf("rate limit then ok: %v, %d calls, %s", err, calls, got)
	}
	if err := postDiscord(context.Background(), "1/gone", nil); err == nil || !strings.Contains(trErr("en", err), "deleted") {
		t.Errorf("404: %v", err)
	}
	if err := postDiscord(context.Background(), "1/bad", nil); err == nil || !strings.Contains(trErr("en", err), "Invalid Form Body") {
		t.Errorf("400: %v", err)
	}
}

func TestCrashStep(t *testing.T) {
	t0 := time.Unix(1_800_000_000, 0)
	at := func(d time.Duration) time.Time { return t0.Add(d) }
	run := State{Status: "running"}
	crash := func(n int32) State { return State{Status: "crashed", Restarts: n} }
	up := func(n int32) State { return State{Status: "running", Restarts: n} }

	// already crashed when the panel starts: nothing
	w := &serverWatch{}
	if ev, _ := w.crashStep(crash(4), false, t0); ev != "" {
		t.Fatal("boot")
	}
	// a crash, its loop, then two minutes up: one crash, one recovered
	w = &serverWatch{}
	w.crashStep(run, false, t0)
	if ev, down := w.crashStep(crash(1), false, at(time.Minute)); ev != "crash" || !down {
		t.Fatalf("crash: %s %v", ev, down)
	}
	for i, st := range []State{up(2), crash(3), up(4), crash(5)} {
		if ev, _ := w.crashStep(st, false, at(time.Duration(2+i)*time.Minute)); ev != "" {
			t.Fatalf("crash loop step %d: %s", i, ev)
		}
	}
	w.crashStep(up(6), false, at(10*time.Minute))
	if ev, _ := w.crashStep(up(6), false, at(11*time.Minute)); ev != "" {
		t.Fatal("recovered too soon")
	}
	if ev, _ := w.crashStep(up(6), false, at(12*time.Minute)); ev != "recovered" {
		t.Fatalf("recovered: %s", ev)
	}
	// crashed then restarted at once: "crash" (not down), no "recovered"; staying down later: told once more
	w = &serverWatch{}
	w.crashStep(run, false, t0)
	if ev, down := w.crashStep(up(1), false, at(time.Minute)); ev != "crash" || down {
		t.Fatalf("restarted: %s %v", ev, down)
	}
	if ev, down := w.crashStep(crash(2), false, at(3*time.Minute)); ev != "crash" || !down {
		t.Fatalf("then down: %s %v", ev, down)
	}
	// a "stop" typed in the console: exit code 0, restarted by Kubernetes: no crash
	w = &serverWatch{}
	w.crashStep(run, false, t0)
	if ev, _ := w.crashStep(up(1), true, at(time.Minute)); ev != "" {
		t.Fatal("clean exit")
	}
	// stopped by someone while crashed: no "recovered" later
	w = &serverWatch{}
	w.crashStep(run, false, t0)
	w.crashStep(crash(1), false, at(time.Minute))
	w.crashStep(State{Status: "offline"}, false, at(2*time.Minute))
	w.crashStep(run, false, at(3*time.Minute))
	if ev, _ := w.crashStep(run, false, at(9*time.Minute)); ev != "" {
		t.Fatalf("after a stop: %s", ev)
	}
	// a new crash within ten minutes of the last alert: quiet
	if ev, _ := w.crashStep(crash(1), false, at(5*time.Minute)); ev != "" {
		t.Fatalf("quiet period: %s", ev)
	}
}

func TestDiskAndAttackSteps(t *testing.T) {
	w := &serverWatch{}
	const gb = int64(1) << 30
	if w.diskStep(0, 10*gb) || w.diskStep(95*gb/10, 10*gb) { // not measured, then already full at boot
		t.Fatal("boot")
	}
	w = &serverWatch{}
	steps := []struct {
		used int64
		want bool
	}{{5 * gb, false}, {9 * gb, true}, {95 * gb / 10, false}, {87 * gb / 10, false}, {8 * gb, false}, {92 * gb / 10, true}}
	for i, s := range steps {
		if got := w.diskStep(s.used, 10*gb); got != s.want {
			t.Fatalf("disk step %d: %v", i, got)
		}
	}

	t0 := time.Unix(1_800_000_000, 0)
	a := &serverWatch{}
	seq := []struct {
		pps  float64
		d    time.Duration
		want string
	}{{5, 0, ""}, {900, 15 * time.Second, "attack"}, {3000, 30 * time.Second, ""}, {10, time.Minute, ""}, {500, 2 * time.Minute, ""},
		{5, 3 * time.Minute, ""}, {5, 7 * time.Minute, ""}, {5, 8*time.Minute + 15*time.Second, "attack-over"}, {5, 20 * time.Minute, ""}}
	for i, s := range seq {
		if got := a.attackStep(s.pps, t0.Add(s.d)); got != s.want {
			t.Fatalf("attack step %d: %q", i, got)
		}
	}
	if a.peak != 3000 {
		t.Fatalf("peak %v", a.peak)
	}

	aw := &alertWatch{drops: map[string]dropSample{}}
	if r := aw.dropRates([]shieldNodeStatus{{Node: "n1", Since: 1, Updated: 100, Servers: map[string]uint64{"abc": 1000}}}); len(r) != 0 {
		t.Fatal("first report has no rate")
	}
	r := aw.dropRates([]shieldNodeStatus{
		{Node: "n1", Since: 1, Updated: 110, Servers: map[string]uint64{"abc": 6000}},
		{Node: "n2", Since: 5, Updated: 110, Servers: map[string]uint64{"abc": 50}},
	})
	if r["abc"] != 500 {
		t.Fatalf("rate %v", r)
	}
	if r := aw.dropRates([]shieldNodeStatus{{Node: "n1", Since: 120, Updated: 125, Servers: map[string]uint64{"abc": 10}}}); r["abc"] != 0 {
		t.Fatalf("an agent that restarted has no rate yet: %v", r)
	}
}

func TestNodeStep(t *testing.T) {
	t0 := time.Unix(1_800_000_000, 0)
	w := &nodeWatch{}
	seq := []struct {
		ready bool
		d     time.Duration
		want  string
	}{{true, 0, ""}, {false, 15 * time.Second, ""}, {true, 30 * time.Second, ""}, {false, time.Minute, ""}, {false, 90 * time.Second, ""},
		{false, 2 * time.Minute, "node"}, {false, 5 * time.Minute, ""}, {true, 6 * time.Minute, "node-up"}, {true, 7 * time.Minute, ""}}
	for i, s := range seq {
		if got := w.step(s.ready, t0.Add(s.d)); got != s.want {
			t.Fatalf("node step %d: %q", i, got)
		}
	}
}

func TestAlertsAPI(t *testing.T) {
	app, db := newTestApp(t, false)
	owner, _ := db.CreateUser("owner", "owner@example.com", "correct-horse", false)
	helper, _ := db.CreateUser("helper", "helper@example.com", "correct-horse", false)
	if err := app.seedTemplates(); err != nil {
		t.Fatal(err)
	}
	tpls, _ := db.Templates()
	srv := &Server{ID: "abc123", Name: "Survie", OwnerID: owner.ID, TemplateID: tpls[0].ID, Env: map[string]string{}, MemoryMB: 1024, DiskMB: 2048, CreatedAt: now()}
	if err := db.InsertServer(srv); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO server_users(server_id, user_id, permissions, created_at) VALUES(?,?,?,?)`, srv.ID, helper.ID, "console", now()); err != nil {
		t.Fatal(err)
	}
	h := app.routes()
	oc := &testClient{t: t, h: h}
	oc.do("POST", "/api/auth/login", map[string]string{"login": "owner", "password": "correct-horse"})
	hc := &testClient{t: t, h: h, ip: "203.0.113.8"}
	hc.do("POST", "/api/auth/login", map[string]string{"login": "helper", "password": "correct-horse"})

	code, v := oc.do("GET", "/api/servers/abc123/alerts", nil)
	if code != 200 || v["canEdit"] != true || v["webhook"] != "" || len(v["events"].([]any)) != 4 || v["mail"] != false {
		t.Fatalf("defaults: %d %v", code, v)
	}
	if code, _ := oc.do("PUT", "/api/servers/abc123/alerts", map[string]any{"webhook": "https://evil.example/x"}); code != 400 {
		t.Fatalf("bad webhook: %d", code)
	}
	hook := "https://discord.com/api/webhooks/123456789012345678/" + testToken
	code, v = oc.do("PUT", "/api/servers/abc123/alerts", map[string]any{"webhook": hook, "events": []string{"crash", "nope", "disk"}})
	if code != 200 || v["webhook"] != "123456789012345678" || strings.Join(toStrings(v["events"]), ",") != "crash,disk" {
		t.Fatalf("save: %d %v", code, v)
	}
	// the token never comes back
	_, raw := oc.do("GET", "/api/servers/abc123/alerts", nil)
	if b, _ := json.Marshal(raw); strings.Contains(string(b), testToken) {
		t.Fatal("the webhook token leaks")
	}
	// events only: the webhook stays
	if _, v = oc.do("PUT", "/api/servers/abc123/alerts", map[string]any{"events": []string{"crash"}}); v["webhook"] != "123456789012345678" {
		t.Fatalf("webhook lost: %v", v)
	}
	// a sub-user without the settings permission sees, but can't change; emails need SMTP
	if code, v := hc.do("GET", "/api/servers/abc123/alerts", nil); code != 200 || v["canEdit"] != false {
		t.Fatalf("helper: %d %v", code, v)
	}
	if code, _ := hc.do("PUT", "/api/servers/abc123/alerts", map[string]any{"events": []string{}}); code != 403 {
		t.Fatalf("helper edit: %d", code)
	}
	if code, _ := hc.do("PUT", "/api/servers/abc123/alerts/email", map[string]any{"on": true}); code != 409 {
		t.Fatalf("email without SMTP: %d", code)
	}
	if code, _ := hc.do("POST", "/api/servers/abc123/alerts/test", nil); code != 403 {
		t.Fatalf("helper test: %d", code)
	}
	// subscriptions follow access
	_ = db.setAlertEmail(srv.ID, helper.ID, true, "fr")
	if subs := db.alertEmails(srv.ID); len(subs) != 1 || subs[0].Lang != "fr" {
		t.Fatalf("subs: %+v", subs)
	}
	// the test sends to the webhook
	var sent []byte
	discordTo(t, func(w http.ResponseWriter, r *http.Request) { sent, _ = io.ReadAll(r.Body); w.WriteHeader(204) })
	if code, v := oc.do("POST", "/api/servers/abc123/alerts/test", nil); code != 200 || v["discord"] != "" || !strings.Contains(string(sent), "Survie") {
		t.Fatalf("test: %d %v %s", code, v, sent)
	}
	if ch := db.serverAlerts(srv.ID); ch.LastSent == 0 || ch.LastError != "" {
		t.Fatalf("last sent: %+v", ch)
	}
	// deleting the server deletes its alerts
	if _, err := db.Exec(`DELETE FROM servers WHERE id=?`, srv.ID); err != nil {
		t.Fatal(err)
	}
	var n int
	_ = db.QueryRow(`SELECT (SELECT COUNT(*) FROM server_alerts) + (SELECT COUNT(*) FROM alert_emails)`).Scan(&n)
	if n != 0 {
		t.Fatalf("%d alert rows left", n)
	}

	// administrators
	admin, _ := db.CreateUser("root", "root@example.com", "correct-horse", true)
	ac := &testClient{t: t, h: h, ip: "203.0.113.9"}
	ac.do("POST", "/api/auth/login", map[string]string{"login": "root", "password": "correct-horse"})
	if code, _ := oc.do("GET", "/api/admin/alerts", nil); code != 403 {
		t.Fatalf("admin alerts for a user: %d", code)
	}
	code, v = ac.do("PUT", "/api/admin/alerts", map[string]any{"webhook": hook, "events": []string{"node", "crash"}})
	if code != 200 || v["webhook"] != "123456789012345678" || strings.Join(toStrings(v["events"]), ",") != "node,crash" {
		t.Fatalf("admin save: %d %v", code, v)
	}
	_ = admin
}

func toStrings(v any) []string {
	var out []string
	for _, x := range v.([]any) {
		out = append(out, x.(string))
	}
	return out
}

func TestDeliver(t *testing.T) {
	app, db := newTestApp(t, false)
	owner, _ := db.CreateUser("owner", "owner@example.com", "correct-horse", false)
	srv := &Server{ID: "abc123", Name: "Survie", OwnerID: owner.ID, Env: map[string]string{}, CreatedAt: now()}
	if err := app.seedTemplates(); err != nil {
		t.Fatal(err)
	}
	tpls, _ := db.Templates()
	srv.TemplateID = tpls[0].ID
	if err := db.InsertServer(srv); err != nil {
		t.Fatal(err)
	}
	hook := "111111111111111111/" + testToken
	_ = db.saveServerAlerts(srv.ID, alertChannel{Webhook: hook, Events: []string{"crash"}, Lang: "fr"})
	_ = db.updateAdminAlerts(func(ch *alertChannel) {
		ch.Webhook, ch.Events, ch.Lang = "222222222222222222/"+testToken, []string{"node"}, "en"
	})
	got := map[string]string{}
	discordTo(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got[strings.Split(strings.TrimPrefix(r.URL.Path, "/api/webhooks/"), "/")[0]] = string(b)
		w.WriteHeader(204)
	})
	render := func(lang string) alertMsg {
		return alertMsg{Title: tr(lang, "%s crashed", "Survie"), Level: "critical"}
	}
	app.deliver(context.Background(), alertJob{topic: "crash", server: srv, render: render})
	app.deliver(context.Background(), alertJob{topic: "disk", server: srv, render: render}) // not subscribed
	app.deliver(context.Background(), alertJob{topic: "node", render: func(lang string) alertMsg { return alertMsg{Title: tr(lang, "The machine %s is down", "n1")} }})
	if len(got) != 2 || !strings.Contains(got["111111111111111111"], "Survie a planté") || !strings.Contains(got["222222222222222222"], "The machine n1 is down") {
		t.Fatalf("delivered: %v", got)
	}
}
