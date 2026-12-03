package main

import (
	"context"
	"net/http"
	"time"
)

// History of each server's resources, for the graphs of its Statistics tab: one sample a minute while the server
// runs (CPU, memory, disk and, for Minecraft servers, players online), kept statsRetention, then averaged per point
// for the range asked. A minute without a sample is a minute the server was off.

const statsSchema = `
CREATE TABLE IF NOT EXISTS server_stats (
  server_id TEXT NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
  ts INTEGER NOT NULL,
  cpu REAL NOT NULL,
  mem INTEGER NOT NULL,
  disk INTEGER NOT NULL,
  players INTEGER NOT NULL DEFAULT -1,
  PRIMARY KEY (server_id, ts)
) WITHOUT ROWID;
`

const (
	statsInterval  = time.Minute
	statsRetention = 8 * 24 * time.Hour
)

// statsRanges: the ranges the graphs offer, and how wide one point is for each (60 to 168 points).
var statsRanges = map[string]struct{ span, bucket time.Duration }{
	"1h":  {time.Hour, time.Minute},
	"6h":  {6 * time.Hour, 5 * time.Minute},
	"24h": {24 * time.Hour, 15 * time.Minute},
	"7d":  {7 * 24 * time.Hour, time.Hour},
}

func (a *App) statsLoop(ctx context.Context) {
	t := time.NewTicker(statsInterval)
	defer t.Stop()
	var pruned time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			a.recordStats(ctx, now)
			if now.Sub(pruned) >= time.Hour {
				pruned = now
				_, _ = a.db.Exec(`DELETE FROM server_stats WHERE ts < ?`, now.Add(-statsRetention).Unix())
			}
		}
	}
}

// statSample: one minute of one server.
type statSample struct {
	ID      string
	CPU     float64 // millicores
	Mem     int64   // bytes
	Disk    int64   // bytes
	Players int     // -1: unknown, or not a Minecraft server
}

// recordStats samples every server that runs, from what the panel already knows (metrics-server, disk scans, the
// Minecraft status cache).
func (a *App) recordStats(ctx context.Context, now time.Time) {
	if a.kube == nil {
		return
	}
	servers, err := a.db.AllServers()
	if err != nil {
		return
	}
	var running []*Server
	for _, s := range servers {
		switch a.state(s.ID).Status {
		case "running", "starting", "stopping":
			running = append(running, s)
		}
	}
	if len(running) == 0 {
		return
	}
	players := a.players(ctx, running)
	samples := make([]statSample, 0, len(running))
	for _, s := range running {
		st := a.kube.State(s.ID)
		smp := statSample{ID: s.ID, CPU: st.CPU, Mem: st.Memory, Disk: a.diskUsed(s.ID), Players: -1}
		if pc, ok := players[s.ID]; ok && pc.ok {
			smp.Players = pc.online
		}
		samples = append(samples, smp)
	}
	_ = a.db.insertStats(now.Truncate(statsInterval).Unix(), samples)
}

func (db *DB) insertStats(ts int64, samples []statSample) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, s := range samples {
		if _, err := tx.Exec(`INSERT OR REPLACE INTO server_stats(server_id, ts, cpu, mem, disk, players) VALUES (?,?,?,?,?,?)`,
			s.ID, ts, s.CPU, s.Mem, s.Disk, s.Players); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// statPoint: one point of the graphs: the samples of one bucket.
type statPoint struct {
	T       int64   `json:"t"`       // start of the bucket (Unix seconds)
	CPU     float64 `json:"cpu"`     // average, millicores
	CPUMax  float64 `json:"cpuMax"`  // highest minute
	Mem     int64   `json:"mem"`     // average, bytes
	MemMax  int64   `json:"memMax"`  // highest minute
	Disk    int64   `json:"disk"`    // bytes, highest
	Players int     `json:"players"` // most players online at once; -1: unknown
	Minutes int     `json:"minutes"` // samples in the bucket: minutes the server ran
}

func (db *DB) statsHistory(id string, from, bucket int64) ([]statPoint, error) {
	rows, err := db.Query(`SELECT (ts/?)*? AS b, AVG(cpu), MAX(cpu), CAST(AVG(mem) AS INTEGER), MAX(mem), MAX(disk), MAX(players), COUNT(*)
		FROM server_stats WHERE server_id=? AND ts>=? GROUP BY b ORDER BY b`, bucket, bucket, id, from)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []statPoint{}
	for rows.Next() {
		var p statPoint
		if err := rows.Scan(&p.T, &p.CPU, &p.CPUMax, &p.Mem, &p.MemMax, &p.Disk, &p.Players, &p.Minutes); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// statSummary: the whole range at a glance.
type statSummary struct {
	CPUAvg      float64 `json:"cpuAvg"`
	CPUPeak     float64 `json:"cpuPeak"`
	MemAvg      int64   `json:"memAvg"`
	MemPeak     int64   `json:"memPeak"`
	PlayersPeak int     `json:"playersPeak"` // -1: unknown
	Uptime      float64 `json:"uptime"`      // share of the range the server ran, 0-1
}

func (db *DB) statsSummary(id string, from int64, span time.Duration) (statSummary, error) {
	var s statSummary
	var n int
	err := db.QueryRow(`SELECT COALESCE(AVG(cpu),0), COALESCE(MAX(cpu),0), CAST(COALESCE(AVG(mem),0) AS INTEGER), COALESCE(MAX(mem),0), COALESCE(MAX(players),-1), COUNT(*)
		FROM server_stats WHERE server_id=? AND ts>=?`, id, from).Scan(&s.CPUAvg, &s.CPUPeak, &s.MemAvg, &s.MemPeak, &s.PlayersPeak, &n)
	if expected := float64(span / statsInterval); expected > 0 {
		s.Uptime = min(1, float64(n)/expected)
	}
	return s, err
}

// GET /api/servers/{id}/stats?range=1h|6h|24h|7d
func (a *App) handleStats(w http.ResponseWriter, r *http.Request, c *Ctx) {
	rg := r.URL.Query().Get("range")
	if rg == "" {
		rg = "24h"
	}
	spec, ok := statsRanges[rg]
	if !ok {
		writeErr(w, r, errCode(400, "Unknown range: use 1h, 6h, 24h or 7d"))
		return
	}
	now := time.Now()
	bucket := int64(spec.bucket / time.Second)
	from := now.Add(-spec.span).Unix() / bucket * bucket
	points, err := a.db.statsHistory(c.Server.ID, from, bucket)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	sum, err := a.db.statsSummary(c.Server.ID, now.Add(-spec.span).Unix(), spec.span)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{
		"range": rg, "from": from, "to": now.Unix(), "bucket": bucket, "points": points, "summary": sum,
		"limits": map[string]int64{"cpu": int64(c.Server.CPUMillis), "mem": int64(c.Server.MemoryMB) << 20, "disk": int64(c.Server.DiskMB) << 20},
	})
}
