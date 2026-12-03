package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	yaml "go.yaml.in/yaml/v3"
	"k8s.io/apimachinery/pkg/util/validation"
)

// Ports closed to the Internet, one machine at a time (Admin → Firewall; proposed by tcpcat's AI on Admin → tcpcat
// AI). A closed port works like the cluster port guard: only the machine itself, the machines of the cluster, the
// private networks and the global Allow rules reach it; everyone else's packets are dropped before they get to the
// service (counter "closed"). Over IPv6 only the machines of the cluster do: Allow rules are IPv4.
//
// tcpcat's AI proposes them from its draft exposure policy (`tcpcat ai policy`): an open port the policy doesn't
// allow is to close; one it allows only "for now" (allowed, not required) is to keep for trusted addresses. The
// panel never proposes, and refuses, its own ports, game ports and the cluster's ports (the guard's job).

const closedPortsSchema = `
CREATE TABLE IF NOT EXISTS closed_ports (
  node TEXT NOT NULL,
  port INTEGER NOT NULL,
  note TEXT NOT NULL DEFAULT '',
  source TEXT NOT NULL DEFAULT 'manual', -- manual, ai (a proposal of tcpcat's AI)
  created_at INTEGER NOT NULL,
  PRIMARY KEY (node, port)
);
`

const (
	maxClosedPorts = 200
	policyTimeout  = 30 * time.Second
)

// ClosedPort: a port of a machine that only trusted addresses reach.
type ClosedPort struct {
	Node      string `json:"node"`
	Port      int    `json:"port"`
	Note      string `json:"note"`
	Source    string `json:"source"`
	CreatedAt int64  `json:"createdAt"`
}

func (db *DB) ClosedPorts() ([]ClosedPort, error) {
	rows, err := db.Query(`SELECT node, port, note, source, created_at FROM closed_ports ORDER BY node, port`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ClosedPort{}
	for rows.Next() {
		var c ClosedPort
		if err := rows.Scan(&c.Node, &c.Port, &c.Note, &c.Source, &c.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (db *DB) closePort(c *ClosedPort) error {
	var n int
	_ = db.QueryRow(`SELECT COUNT(*) FROM closed_ports`).Scan(&n)
	if n >= maxClosedPorts {
		return errCode(400, "At most %d closed ports", maxClosedPorts)
	}
	c.CreatedAt = now()
	res, err := db.Exec(`INSERT INTO closed_ports(node, port, note, source, created_at) VALUES(?,?,?,?,?) ON CONFLICT(node, port) DO NOTHING`,
		c.Node, c.Port, c.Note, c.Source, c.CreatedAt)
	if err != nil {
		return err
	}
	if k, _ := res.RowsAffected(); k == 0 {
		return errCode(409, "Port %d is already closed on %s", c.Port, c.Node)
	}
	return nil
}

func (db *DB) reopenPort(node string, port int) error {
	res, err := db.Exec(`DELETE FROM closed_ports WHERE node=? AND port=?`, node, port)
	if err != nil {
		return err
	}
	if k, _ := res.RowsAffected(); k == 0 {
		return errCode(404, "Not found")
	}
	return nil
}

// ---------- What can't be closed

// whyNotClose says why a port must stay open ("" if it may be closed).
func (a *App) whyNotClose(port int) string {
	switch {
	case port == 80 || port == 443:
		return "The panel and the websites answer on 80 and 443"
	case a.cfg.SFTPPort > 0 && port == a.cfg.SFTPPort:
		return "The panel's SFTP answers on this port"
	case slices.Contains(clusterPorts, port):
		return "This is one of the cluster's ports: the cluster port guard closes it (Admin → Firewall)"
	case a.cfg.MinecraftRouter && port == a.cfg.RouterPort:
		return "The Minecraft router answers on this port"
	}
	if allocs, err := a.db.Allocations(""); err == nil {
		for _, al := range allocs {
			if al.Port == port {
				return "A game server uses this port"
			}
		}
	}
	return ""
}

// ---------- API

type closePortIn struct {
	Node   string `json:"node"`
	Port   int    `json:"port"`
	Note   string `json:"note"`
	Source string `json:"source"`
}

// POST /api/admin/firewall/closed {node, port, note, source}
func (a *App) handleAdminClosePort(w http.ResponseWriter, r *http.Request, u *User) {
	if err := a.requireShield(); err != nil {
		writeErr(w, r, err)
		return
	}
	var in closePortIn
	if err := readJSON(r, &in); err != nil {
		writeErr(w, r, err)
		return
	}
	if in.Port < 1 || in.Port > 65535 {
		writeErr(w, r, errCode(400, "Invalid port"))
		return
	}
	known := false
	for _, m := range a.clusterNodeList(r.Context()) {
		known = known || m.Name == in.Node
	}
	if !known {
		writeErr(w, r, errCode(400, "Unknown machine"))
		return
	}
	if why := a.whyNotClose(in.Port); why != "" {
		writeErr(w, r, errCode(409, why))
		return
	}
	if in.Port == 22 {
		// SSH only for the Allow rules: there has to be one, or the administrator locks themselves out
		rules, _ := a.db.FirewallRules("")
		if !slices.ContainsFunc(rules, func(f *FirewallRule) bool { return f.Action == "allow" }) {
			writeErr(w, r, errCode(409, "Add your IP as a global Allow rule first: SSH would only answer the machines of the cluster"))
			return
		}
	}
	if in.Source != "ai" {
		in.Source = "manual"
	}
	c := &ClosedPort{Node: in.Node, Port: in.Port, Note: clip(in.Note, 200), Source: in.Source}
	if err := a.db.closePort(c); err != nil {
		writeErr(w, r, err)
		return
	}
	a.shieldChanged()
	a.db.LogActivity("", u, clientIP(r), "admin.firewall.close", fmt.Sprintf("%s %d %s", c.Node, c.Port, c.Source))
	writeJSON(w, 200, c)
}

// DELETE /api/admin/firewall/closed/{node}/{port}
func (a *App) handleAdminReopenPort(w http.ResponseWriter, r *http.Request, u *User) {
	node := r.PathValue("node")
	port, _ := strconv.Atoi(r.PathValue("port"))
	if err := a.db.reopenPort(node, port); err != nil {
		writeErr(w, r, err)
		return
	}
	a.shieldChanged()
	a.db.LogActivity("", u, clientIP(r), "admin.firewall.reopen", fmt.Sprintf("%s %d", node, port))
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// ---------- Agent side: the configuration

// ShieldClosed: a closed port in the agents' configuration (each agent keeps its own).
type ShieldClosed struct {
	Node string `json:"node"`
	Port int    `json:"port"`
}

func (a *App) shieldClosed() []ShieldClosed {
	list, _ := a.db.ClosedPorts()
	out := []ShieldClosed{}
	for _, c := range list {
		out = append(out, ShieldClosed{Node: c.Node, Port: c.Port})
	}
	return out
}

// cleanClosed: the configuration's closed ports, checked (valid machine and port, never a game port), for every
// machine; forNode keeps the agent's own.
func cleanClosed(list []ShieldClosed, game []int) []ShieldClosed {
	out := []ShieldClosed{}
	seen := map[ShieldClosed]bool{}
	for _, c := range list {
		if c.Port < 1 || c.Port > 65535 || len(validation.IsDNS1123Subdomain(c.Node)) > 0 || slices.Contains(game, c.Port) || seen[c] {
			continue
		}
		seen[c] = true
		out = append(out, c)
	}
	return out
}

func closedPortsOf(list []ShieldClosed) []int {
	ports := []int{}
	for _, c := range list {
		ports = append(ports, c.Port)
	}
	return cleanPorts(ports)
}

// ---------- tcpcat's draft policy

// aiPolicy: what `tcpcat ai policy` drafts for one address: the ports it allows from the Internet, and among them
// the ones that must stay public (the others are allowed only for now: keep them for trusted addresses).
type aiPolicy struct {
	Allow   []int `json:"allow"`
	Require []int `json:"require"`
}

// parseTcpcatPolicy reads the draft (YAML): every rule's allow ("22/tcp") and require lists, TCP only.
func parseTcpcatPolicy(raw []byte) (*aiPolicy, error) {
	var doc struct {
		Rules []struct {
			Allow   []string `yaml:"allow"`
			Require []string `yaml:"require"`
		} `yaml:"rules"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("tcpcat's policy: %v", err)
	}
	ports := func(list []string) []int {
		var out []int
		for _, s := range list {
			p, proto, _ := strings.Cut(strings.TrimSpace(s), "/")
			if proto != "" && proto != "tcp" {
				continue
			}
			if n, err := strconv.Atoi(p); err == nil {
				out = append(out, n)
			}
		}
		return out
	}
	pol := &aiPolicy{Allow: []int{}, Require: []int{}}
	for _, r := range doc.Rules {
		pol.Allow = append(pol.Allow, ports(r.Allow)...)
		pol.Require = append(pol.Require, ports(r.Require)...)
	}
	pol.Allow, pol.Require = cleanPorts(pol.Allow), cleanPorts(pol.Require)
	if len(pol.Allow) > aiMaxFindings {
		pol.Allow = pol.Allow[:aiMaxFindings]
	}
	if len(pol.Require) > aiMaxFindings {
		pol.Require = pol.Require[:aiMaxFindings]
	}
	return pol, nil
}

// tcpcatPolicyArgs: the AI drafts the exposure policy of a saved scan, as seen from the Internet.
func tcpcatPolicyArgs(report, out string) []string {
	return []string{"ai", "policy", report, "--from", "internet", "-o", out}
}

// runPolicy drafts the policy of a scan (best effort: nil without it).
func runPolicy(ctx context.Context, dir, report string) *aiPolicy {
	out := dir + "/policy.yaml"
	pctx, cancel := context.WithTimeout(ctx, policyTimeout)
	defer cancel()
	var tail tailBuffer
	_ = runTool(pctx, dir, &tail, tcpcatPolicyArgs(report, out)...)
	b, err := os.ReadFile(out)
	if err != nil {
		return nil
	}
	pol, err := parseTcpcatPolicy(b)
	if err != nil {
		return nil
	}
	return pol
}

// ---------- Proposals

// aiProposal: a port tcpcat's AI would close, or keep for trusted addresses, on one machine.
type aiProposal struct {
	Port   int    `json:"port"`
	Action string `json:"action"` // close: the policy doesn't allow it; restrict: allowed for now, not required
	Title  string `json:"title,omitempty"`
	Closed bool   `json:"closed"` // already closed by the panel (the next check shows it)
}

// proposals: what the draft policy says about the open ports of one address, without the ports the panel needs.
func proposals(node string, pol *aiPolicy, open []exposedPort, closed []ClosedPort) []aiProposal {
	if pol == nil {
		return nil
	}
	out := []aiProposal{}
	for _, p := range open {
		if p.Kind == "game" || p.Kind == "panel" || p.Kind == "sftp" || p.Kind == "cluster" || slices.Contains(clusterPorts, p.Port) {
			continue
		}
		action := ""
		switch {
		case !slices.Contains(pol.Allow, p.Port):
			action = "close"
		case !slices.Contains(pol.Require, p.Port):
			action = "restrict"
		default:
			continue
		}
		pr := aiProposal{Port: p.Port, Action: action}
		if p.AI != nil {
			pr.Title = p.AI.Title
		}
		pr.Closed = slices.ContainsFunc(closed, func(c ClosedPort) bool { return c.Node == node && c.Port == p.Port })
		out = append(out, pr)
	}
	return out
}
