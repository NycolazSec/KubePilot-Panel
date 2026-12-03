package main

import (
	"testing"
	"time"
)

func TestStatsHistory(t *testing.T) {
	app, db := newTestApp(t, false)
	if _, err := db.CreateUser("owner", "owner@example.com", "correct-horse-1", false); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateUser("other", "other@example.com", "correct-horse-2", false); err != nil {
		t.Fatal(err)
	}
	u, _ := db.UserByLogin("owner")
	if err := app.seedTemplates(); err != nil {
		t.Fatal(err)
	}
	tpls, _ := db.Templates()
	srv := &Server{ID: "st4ts000", Name: "Survie", OwnerID: u.ID, TemplateID: tpls[0].ID, Env: map[string]string{}, MemoryMB: 2048, CPUMillis: 1500, DiskMB: 4096, CreatedAt: now()}
	if err := db.InsertServer(srv); err != nil {
		t.Fatal(err)
	}

	// 20 minutes of samples, ending now: CPU 100..290 millicores, players unknown for the first 10
	end := time.Now().Truncate(time.Minute).Unix()
	for i := int64(0); i < 20; i++ {
		players := -1
		if i >= 10 {
			players = int(i - 10)
		}
		if err := db.insertStats(end-(19-i)*60, []statSample{{ID: srv.ID, CPU: float64(100 + 10*i), Mem: (100 + i) << 20, Disk: 50 << 20, Players: players}}); err != nil {
			t.Fatal(err)
		}
	}
	// a sample older than any range, and one of another server: neither counts
	_ = db.insertStats(end-9*24*3600, []statSample{{ID: srv.ID, CPU: 9999, Players: -1}})

	pts, err := db.statsHistory(srv.ID, end-3600, 60)
	if err != nil || len(pts) != 20 || pts[0].CPU != 100 || pts[19].Players != 9 || pts[0].Players != -1 || pts[0].Minutes != 1 {
		t.Fatalf("one point a minute: %d %+v %v", len(pts), pts, err)
	}
	pts, _ = db.statsHistory(srv.ID, (end-6*3600)/300*300, 300)
	total, peak := 0, 0.0
	for _, p := range pts {
		total += p.Minutes
		peak = max(peak, p.CPUMax)
		if p.CPU > p.CPUMax || p.Mem > p.MemMax {
			t.Fatalf("average above the peak: %+v", p)
		}
	}
	if total != 20 || peak != 290 || len(pts) < 4 || len(pts) > 5 {
		t.Fatalf("5-minute buckets: %d points, %d minutes, peak %v", len(pts), total, peak)
	}
	sum, err := db.statsSummary(srv.ID, end-3600, time.Hour)
	if err != nil || sum.CPUPeak != 290 || sum.CPUAvg != 195 || sum.PlayersPeak != 9 || sum.Uptime < 0.33 || sum.Uptime > 0.34 {
		t.Fatalf("summary: %+v %v", sum, err)
	}

	// the API: the owner sees it, another user doesn't, ranges are checked
	c := &testClient{t: t, h: app.routes()}
	c.do("POST", "/api/auth/login", map[string]string{"login": "owner", "password": "correct-horse-1"})
	code, body := c.do("GET", "/api/servers/"+srv.ID+"/stats?range=1h", nil)
	if code != 200 || len(body["points"].([]any)) != 20 || body["limits"].(map[string]any)["mem"].(float64) != 2048<<20 {
		t.Fatalf("stats: %d %v", code, body)
	}
	if code, _ := c.do("GET", "/api/servers/"+srv.ID+"/stats?range=1y", nil); code != 400 {
		t.Fatalf("unknown range: %d", code)
	}
	o := &testClient{t: t, h: app.routes()}
	o.do("POST", "/api/auth/login", map[string]string{"login": "other", "password": "correct-horse-2"})
	if code, _ := o.do("GET", "/api/servers/"+srv.ID+"/stats", nil); code != 404 {
		t.Fatalf("someone else's server: %d", code)
	}

	// deleting the server deletes its history
	if _, err := db.Exec(`DELETE FROM servers WHERE id=?`, srv.ID); err != nil {
		t.Fatal(err)
	}
	var n int
	_ = db.QueryRow(`SELECT COUNT(*) FROM server_stats`).Scan(&n)
	if n != 0 {
		t.Fatalf("history left behind: %d", n)
	}
}
