package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// What `tcpcat ai policy -o` writes (tcpcat 1.11), for the main machine.
const policySample = `# Brouillon écrit par l'IA de tcpcat à partir d'un scan. Relisez-le avant de l'adopter.
version: 1
name: "exposition publique"
zones:
  host1: ["51.68.227.100"]
rules:
  - name: "seuls les services prévus de 51.68.227.100 sont publics"
    # à fermer d'abord : 6443 Serveur d'API Kubernetes
    # autorisés pour l'instant, limitez-les par adresse source : 22 OpenSSH, 2022 Pterodactyl SFTP, 8080 Service web
    from: internet
    to: host1
    ports: "22,23,80,443,2022,6443,8080,25565"
    allow: [22/tcp, 80/tcp, 443/tcp, 2022/tcp, 8080/tcp, 25565/tcp, 53/udp, nope/tcp]
    require: [80,443,25565]
`

func TestParseTcpcatPolicy(t *testing.T) {
	pol, err := parseTcpcatPolicy([]byte(policySample))
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(pol.Allow) != "[22 80 443 2022 8080 25565]" || fmt.Sprint(pol.Require) != "[80 443 25565]" {
		t.Fatalf("policy (TCP only): %+v", pol)
	}
	if _, err := parseTcpcatPolicy([]byte("rules: [")); err == nil {
		t.Fatal("garbage")
	}
	if a := strings.Join(tcpcatPolicyArgs("/d/r.json", "/d/p.yaml"), " "); a != "ai policy /d/r.json --from internet -o /d/p.yaml" {
		t.Fatalf("args: %s", a)
	}
}

func TestProposals(t *testing.T) {
	pol, _ := parseTcpcatPolicy([]byte(policySample))
	open := []exposedPort{
		{Port: 22, Kind: "ssh"}, {Port: 80, Kind: "panel"}, {Port: 2022, Kind: "other", AI: &aiFinding{Title: "Pterodactyl SFTP"}},
		{Port: 3306, Kind: "other"}, {Port: 6443, Kind: "cluster"}, {Port: 8080, Kind: "other"}, {Port: 25565, Kind: "game"},
	}
	closed := []ClosedPort{{Node: "main", Port: 8080}, {Node: "other", Port: 3306}}
	got := proposals("main", pol, open, closed)
	var b strings.Builder
	for _, p := range got {
		fmt.Fprintf(&b, "%d:%s:%v:%s ", p.Port, p.Action, p.Closed, p.Title)
	}
	// 22, 2022, 8080 allowed for now; 3306 not allowed; never the panel, a game port or a cluster port
	if b.String() != "22:restrict:false: 2022:restrict:false:Pterodactyl SFTP 3306:close:false: 8080:restrict:true: " {
		t.Fatalf("proposals: %s", b.String())
	}
	if proposals("main", nil, open, nil) != nil {
		t.Fatal("no policy: nothing to propose")
	}
}

func TestNftScriptClosed(t *testing.T) {
	c := guardConfig()
	c.Closed = []ShieldClosed{{Node: "node-a", Port: 8080}, {Node: "node-b", Port: 2022}, {Node: "node-a", Port: 30117}, {Node: "Bad Name", Port: 22}, {Node: "node-a", Port: 0}}
	c.sanitize()
	if fmt.Sprint(c.Closed) != "[{node-a 8080} {node-b 2022}]" {
		t.Fatalf("sanitize (a game port is never closed): %v", c.Closed)
	}
	a := *c
	a.forNode("node-a")
	s := nftScript("kubepilot", &a, nil)
	for _, want := range []string{
		"add set inet kubepilot closed_ports { type inet_service; }",
		"add element inet kubepilot closed_ports { 8080 }",
		`add rule inet kubepilot pre tcp dport @closed_ports iif "lo" accept`,
		"add rule inet kubepilot pre tcp dport @closed_ports ip saddr @nodes tcp sport != 61999 accept",
		"add rule inet kubepilot pre tcp dport @closed_ports ip6 saddr @nodes6 tcp sport != 61999 accept",
		`add rule inet kubepilot pre tcp dport @closed_ports counter name "closed" drop`,
		"add counter inet kubepilot closed",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing: %s", want)
		}
	}
	// after the trusted addresses (Allow rules, private networks), like the guard
	if strings.Index(s, "ip saddr @trusted accept") > strings.Index(s, "@closed_ports iif") {
		t.Error("closed ports are checked before the trusted addresses")
	}
	// node-b's port isn't closed on node-a; nothing closed: no rules
	if strings.Contains(s, "2022") {
		t.Error("another machine's closed port")
	}
	none := *guardConfig()
	if s := nftScript("kubepilot", &none, nil); strings.Contains(s, "@closed_ports") || !strings.Contains(s, "flush set inet kubepilot closed_ports") {
		t.Fatal("no closed port: the set is emptied, no rule")
	}
	// without the nodes' addresses, nothing is closed (the machines must keep talking)
	c.Nodes = nil
	c.sanitize()
	if len(c.Closed) != 0 {
		t.Fatalf("no nodes: %v", c.Closed)
	}
}

func TestClosePortAPI(t *testing.T) {
	app, db := newTestApp(t, false)
	app.cfg.Shield, app.cfg.SFTPPort = true, 2022
	k := &Kube{}
	k.nodeCache.nodes = []corev1.Node{{ObjectMeta: metav1.ObjectMeta{Name: "node-a"}}, {ObjectMeta: metav1.ObjectMeta{Name: "node-b"}}}
	k.nodeCache.at = time.Now().Add(time.Hour) // stays fresh for the test
	app.kube = k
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

	if code, _ := bc.do("POST", "/api/admin/firewall/closed", map[string]any{"node": "node-a", "port": 8080}); code != 403 {
		t.Fatalf("not an admin: %d", code)
	}
	for _, c := range []struct {
		node string
		port int
		code int
	}{{"node-z", 8080, 400}, {"node-a", 0, 400}, {"node-a", 443, 409}, {"node-a", 2022, 409}, {"node-a", 6443, 409}, {"node-a", 22, 409}} {
		if code, v := ac.do("POST", "/api/admin/firewall/closed", map[string]any{"node": c.node, "port": c.port}); code != c.code {
			t.Errorf("%s:%d: %d %v", c.node, c.port, code, v)
		}
	}
	code, v := ac.do("POST", "/api/admin/firewall/closed", map[string]any{"node": "node-a", "port": 8080, "note": "proposed", "source": "ai"})
	if code != 200 || v["source"] != "ai" {
		t.Fatalf("close: %d %v", code, v)
	}
	if code, _ := ac.do("POST", "/api/admin/firewall/closed", map[string]any{"node": "node-a", "port": 8080}); code != 409 {
		t.Fatalf("twice: %d", code)
	}
	// SSH once there is an Allow rule for the administrator's own address
	if err := db.AddFirewallRule(&FirewallRule{CIDR: "203.0.113.7", Action: "allow", Note: "me"}); err != nil {
		t.Fatal(err)
	}
	if code, v := ac.do("POST", "/api/admin/firewall/closed", map[string]any{"node": "node-b", "port": 22, "source": "nope"}); code != 200 || v["source"] != "manual" {
		t.Fatalf("ssh with an Allow rule: %d %v", code, v)
	}
	if list, _ := db.ClosedPorts(); len(list) != 2 || list[0].Node != "node-a" || list[1].Port != 22 {
		t.Fatalf("list: %+v", list)
	}
	if got := app.shieldClosed(); fmt.Sprint(got) != "[{node-a 8080} {node-b 22}]" {
		t.Fatalf("config: %v", got)
	}
	if code, _ := ac.do("DELETE", "/api/admin/firewall/closed/node-a/8080", nil); code != 200 {
		t.Fatalf("reopen: %d", code)
	}
	if code, _ := ac.do("DELETE", "/api/admin/firewall/closed/node-a/8080", nil); code != 404 {
		t.Fatalf("reopen twice: %d", code)
	}
}
