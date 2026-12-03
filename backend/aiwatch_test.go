package main

import (
	"strings"
	"testing"
	"time"
)

func TestExposureDailyRun(t *testing.T) {
	app, db := newTestApp(t, false)
	two := []ClusterNode{{Name: "node-a"}, {Name: "node-b"}}
	at := int64(1_800_000_000)
	day := int64(exposureEvery / time.Second)
	var seen int64

	// no results since the agents (re)started, nothing asked: run now
	if !app.exposureStep(exposureState{machines: two}, &seen, at) {
		t.Fatal("no results: should run")
	}
	// one machine: nothing can check it from the outside
	if app.exposureStep(exposureState{machines: two[:1]}, &seen, at) {
		t.Fatal("one machine")
	}
	// asked ten minutes ago and nothing came back yet (a failed run): wait an hour before asking again
	asked := exposureState{machines: two, requested: (at - 600) * 1000}
	if app.exposureStep(asked, &seen, at) {
		t.Fatal("asked a moment ago")
	}
	if !app.exposureStep(asked, &seen, at+3600) {
		t.Fatal("asked an hour ago, no results: should retry")
	}

	// results from a run two hours ago: next one in a day
	done := func(finished int64) exposureState {
		return exposureState{machines: two, requested: (finished - 60) * 1000, statuses: []shieldNodeStatus{
			{Node: "node-a", Audit: &auditReport{ID: (finished - 60) * 1000, Finished: finished, Results: []auditResult{{Node: "node-b", Addr: "198.51.100.20", Open: []int{443}}}}},
			{Node: "node-b", Audit: &auditReport{ID: (finished - 60) * 1000, Finished: finished, Results: []auditResult{{Node: "node-a", Addr: "192.0.2.10", Open: []int{443}}}}},
		}}
	}
	if app.exposureStep(done(at-7200), &seen, at) {
		t.Fatal("fresh results")
	}
	if !app.exposureStep(done(at-day), &seen, at) {
		t.Fatal("results a day old: should run")
	}
	// turned off: never by itself
	if err := db.setExposureAuto(false); err != nil {
		t.Fatal(err)
	}
	if app.exposureStep(done(at-day), &seen, at) || app.exposureStep(exposureState{machines: two}, &seen, at) {
		t.Fatal("auto off")
	}
	// still running: wait
	_ = db.setExposureAuto(true)
	run := done(at - day)
	run.requested = at * 1000
	if app.exposureStep(run, &seen, at+4000) {
		t.Fatal("running")
	}
}

func TestExposureAlertOnlyNew(t *testing.T) {
	app, db := newTestApp(t, false)
	_ = db.updateAdminAlerts(func(ch *alertChannel) {}) // defaults: the exposure alert is on
	if ch := db.adminAlerts(); !strings.Contains(strings.Join(ch.Events, ","), "exposure") {
		t.Fatalf("exposure is a default admin alert: %v", ch.Events)
	}
	two := []ClusterNode{{Name: "node-a"}, {Name: "node-b"}}
	state := func(id int64, open []int, ai *aiReport) exposureState {
		res := auditResult{Node: "node-b", Addr: "2001:db8::20", Probed: 4, Open: open}
		if ai != nil {
			res.AI = map[string]*aiReport{"fr": ai}
		}
		return exposureState{machines: two, requested: id, guard: []int{10250}, statuses: []shieldNodeStatus{
			{Node: "node-a", Audit: &auditReport{ID: id, Finished: id / 1000, Results: []auditResult{res}}},
			{Node: "node-b", Audit: &auditReport{ID: id, Finished: id / 1000}},
		}}
	}
	drain := func() []alertJob {
		var out []alertJob
		for {
			select {
			case j := <-app.alertQ:
				out = append(out, j)
			default:
				return out
			}
		}
	}
	var seen int64
	at := int64(1_800_000_000)

	// 10250 (cluster) and 3306 (the AI: fix) to close; 443 is fine
	fr := &aiReport{Findings: []aiFinding{{Port: 3306, Verdict: "fix", Severity: "high", Title: "MySQL est joignable depuis Internet"}, {Port: 443, Verdict: "ok", Title: "HTTPS"}}}
	app.exposureStep(state(1000_000, []int{443, 3306, 10250}, fr), &seen, at)
	jobs := drain()
	if len(jobs) != 1 || jobs[0].topic != "exposure" || jobs[0].server != nil {
		t.Fatalf("first run: %+v", jobs)
	}
	m := jobs[0].render("fr")
	if m.Title != "L'IA de tcpcat a trouvé 2 ports à fermer" || m.Level != "warning" ||
		m.Text != "• node-b [2001:db8::20]:3306: MySQL est joignable depuis Internet\n• node-b [2001:db8::20]:10250: un port que le cluster n'a pas besoin d'ouvrir à Internet" {
		t.Fatalf("message: %+v", m)
	}
	// English readers: the panel's own words where the AI has none in English
	if m := jobs[0].render("en"); m.Title != "tcpcat's AI found 2 ports to close" || !strings.Contains(m.Text, ":10250: a port the cluster doesn't need open") {
		t.Fatalf("english: %+v", m)
	}
	// the same run looked at again: nothing more
	app.exposureStep(state(1000_000, []int{443, 3306, 10250}, fr), &seen, at)
	if jobs := drain(); len(jobs) != 0 {
		t.Fatalf("same run twice: %+v", jobs)
	}
	// the next day, the same ports: already said
	app.exposureStep(state(2000_000, []int{443, 3306, 10250}, fr), &seen, at)
	if jobs := drain(); len(jobs) != 0 {
		t.Fatalf("nothing new: %+v", jobs)
	}
	// 3306 got closed, then reopened: new again
	app.exposureStep(state(3000_000, []int{443, 10250}, fr), &seen, at)
	app.exposureStep(state(4000_000, []int{443, 3306, 10250}, fr), &seen, at)
	if jobs := drain(); len(jobs) != 1 || jobs[0].render("fr").Title != "L'IA de tcpcat a trouvé un port à fermer" {
		t.Fatalf("reopened: %+v", jobs)
	}
}

func TestExposureAutoAPI(t *testing.T) {
	app, db := newTestApp(t, false)
	if _, err := db.CreateUser("root", "root@example.com", "correct-horse", true); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateUser("bob", "bob@example.com", "correct-horse", false); err != nil {
		t.Fatal(err)
	}
	h := app.routes()
	ac := &testClient{t: t, h: h}
	ac.do("POST", "/api/auth/login", map[string]string{"login": "root", "password": "correct-horse"})
	bc := &testClient{t: t, h: h, ip: "203.0.113.8"}
	bc.do("POST", "/api/auth/login", map[string]string{"login": "bob", "password": "correct-horse"})

	if !db.exposureAuto() {
		t.Fatal("on by default")
	}
	if code, _ := bc.do("PUT", "/api/admin/firewall/audit", map[string]any{"auto": false}); code != 403 {
		t.Fatalf("not an admin: %d", code)
	}
	if code, _ := ac.do("PUT", "/api/admin/firewall/audit", map[string]any{}); code != 400 {
		t.Fatalf("missing auto: %d", code)
	}
	if code, v := ac.do("PUT", "/api/admin/firewall/audit", map[string]any{"auto": false}); code != 200 || v["auto"] != false || db.exposureAuto() || v["deep"] != true {
		t.Fatalf("off: %d %v", code, v)
	}
	// deep by default; turned off alone, the daily run stays as it was
	if code, v := ac.do("PUT", "/api/admin/firewall/audit", map[string]any{"deep": false}); code != 200 || v["deep"] != false || v["auto"] != false || db.exposureDeep() {
		t.Fatalf("deep off: %d %v", code, v)
	}
	app.requestAudit()
	if app.shield.deep {
		t.Fatal("a quick check was asked")
	}
	_ = db.setExposureDeep(true)
	app.requestAudit()
	if !app.shield.deep {
		t.Fatal("a deep check was asked")
	}
	if s := app.exposureSummary(t.Context()); s.Available || s.Auto { // the firewall agents are off in tests
		t.Fatalf("summary: %+v", s)
	}
}

func TestExposureAlertMigration(t *testing.T) {
	dir := t.TempDir()
	db, err := openDB(dir + "/kp.db")
	if err != nil {
		t.Fatal(err)
	}
	// saved before the exposure alert existed: the flag is set already, so undo it to replay an old panel
	_ = db.updateAdminAlerts(func(ch *alertChannel) { ch.Events = []string{"node"} })
	_, _ = db.Exec(`DELETE FROM settings WHERE key='alerts_exposure'`)
	db.Close()
	if db, err = openDB(dir + "/kp.db"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(db.adminAlerts().Events, ","); got != "node,exposure" {
		t.Fatalf("migrated: %s", got)
	}
	// turned off afterwards: stays off
	_ = db.updateAdminAlerts(func(ch *alertChannel) { ch.Events = []string{"node"} })
	db.Close()
	if db, err = openDB(dir + "/kp.db"); err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if got := strings.Join(db.adminAlerts().Events, ","); got != "node" {
		t.Fatalf("turned off: %s", got)
	}
}

func TestSummarize(t *testing.T) {
	ai := func(v string) *aiFinding { return &aiFinding{Verdict: v} }
	s := summarize([]exposureView{
		{At: 10, Open: []exposedPort{{Port: 22, Kind: "ssh", AI: ai("review")}, {Port: 443, Kind: "panel", AI: ai("ok")}, {Port: 6443, Kind: "cluster"}}},
		{At: 30, Open: []exposedPort{{Port: 9000, Kind: "other"}, {Port: 25565, Kind: "game"}, {Port: 3306, Kind: "other", AI: ai("fix")}, {Port: 8080, Kind: "other", AI: ai("review")}}},
	})
	if s.Fix != 3 || s.Review != 2 || s.OK != 2 || s.At != 30 { // 8080: unknown to the panel, the AI says review
		t.Fatalf("%+v", s)
	}
}
