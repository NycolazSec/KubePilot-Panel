package main

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestServerVolumeClaim(t *testing.T) {
	app, db := newTestApp(t, false)
	u, _ := db.CreateUser("owner", "owner@example.com", "correct-horse", true)
	if err := app.seedTemplates(); err != nil {
		t.Fatal(err)
	}
	tpls, _ := db.Templates()
	s := &Server{ID: "abc123", Name: "Survie", OwnerID: u.ID, TemplateID: tpls[0].ID, Env: map[string]string{}, CreatedAt: now()}
	if err := db.InsertServer(s); err != nil {
		t.Fatal(err)
	}
	got, _ := db.Server("abc123")
	if claimName(got) != "srv-abc123-data" {
		t.Fatalf("default claim %q", claimName(got))
	}
	if err := db.SetPlacement("abc123", "node-b", "srv-abc123tq1w2e3-data"); err != nil {
		t.Fatal(err)
	}
	got, _ = db.Server("abc123")
	if got.Node != "node-b" || claimName(got) != "srv-abc123tq1w2e3-data" || !validVolDir(claimName(got), "kp") {
		t.Fatalf("after a transfer: %q %q", got.Node, claimName(got))
	}
	// an edit of the server doesn't move it back
	got.Name = "Survie 2"
	if err := db.UpdateServer(got); err != nil {
		t.Fatal(err)
	}
	if again, _ := db.Server("abc123"); again.Volume != "srv-abc123tq1w2e3-data" || again.Node != "node-b" {
		t.Fatalf("update lost the placement: %+v", again)
	}
	// Kube resolves the claim through the database
	k := &Kube{}
	if k.claim("abc123") != "srv-abc123-data" {
		t.Fatal("no resolver: the default claim")
	}
	k.claimOf = func(id string) string {
		s, err := db.Server(id)
		if err != nil {
			return ""
		}
		return s.Volume
	}
	if k.claim("abc123") != "srv-abc123tq1w2e3-data" || k.claim("nope") != "srv-nope-data" {
		t.Fatalf("claims: %q %q", k.claim("abc123"), k.claim("nope"))
	}
	// without Kubernetes, no transfer
	c := &testClient{t: t, h: app.routes()}
	c.do("POST", "/api/auth/login", map[string]string{"login": "owner", "password": "correct-horse"})
	if code, _ := c.do("GET", "/api/admin/servers/abc123/transfer", nil); code != 409 {
		t.Fatalf("info: %d", code)
	}
	if code, _ := c.do("POST", "/api/admin/servers/abc123/transfer", map[string]string{"node": "node-a"}); code != 409 {
		t.Fatalf("start: %d", code)
	}
}

func TestFilesLockedDuringTransfer(t *testing.T) {
	transfers.Lock()
	transfers.m["mv1"] = &transferState{Server: "mv1", Phase: "copying", Started: now()}
	transfers.Unlock()
	t.Cleanup(func() { transfers.Lock(); delete(transfers.m, "mv1"); transfers.Unlock() })
	if err := transferring("mv1"); err == nil {
		t.Fatal("files reachable during a transfer")
	}
	if _, _, err := (&App{}).openRoot(t.Context(), &Server{ID: "mv1"}); err == nil {
		t.Fatal("openRoot during a transfer")
	}
	updateTransfer(transfers.m["mv1"], func(t *transferState) { t.Phase, t.Ended = "done", now() })
	if err := transferring("mv1"); err != nil || transferring("other") != nil {
		t.Fatal(err)
	}
}

func TestTransferRateAndCopyErrors(t *testing.T) {
	_, db := newTestApp(t, false)
	if db.transferRate() != defaultTransferRate {
		t.Fatalf("default %d", db.transferRate())
	}
	if err := db.setTransferRate(0); err != nil || db.transferRate() != 0 {
		t.Fatalf("no limit: %d %v", db.transferRate(), err)
	}
	_ = db.setTransferRate(25)
	if db.transferRate() != 25 {
		t.Fatal(db.transferRate())
	}
	ctx := t.Context()
	// a lost connection is explained; a damaged copy or an API error stays as it is
	lost := copyError(ctx, errors.New("wait: remote command exited without exit status or exit signal"), "node-b", 10)
	if !strings.Contains(lost.Error(), "lost during the copy") || !strings.Contains(trErr("fr", lost), "node-b") || !strings.Contains(trErr("fr", lost), "débit plus bas") {
		t.Fatalf("lost: %v / %s", lost, trErr("fr", lost))
	}
	if e := copyError(ctx, errors.New("EOF"), "node-b", 0); !strings.Contains(trErr("en", e), "set a speed limit") {
		t.Fatal(trErr("en", e))
	}
	if e := copyError(ctx, fmt.Errorf("x: %w", errTarMismatch), "node-b", 10); !errors.Is(e, errTarMismatch) {
		t.Fatal(e)
	}
	if e := copyError(ctx, errCode(409, "Transfers need Kubernetes"), "node-b", 10); trErr("en", e) != "Transfers need Kubernetes" {
		t.Fatal(trErr("en", e))
	}
}
