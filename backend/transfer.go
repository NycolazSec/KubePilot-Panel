package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

// Transfer: an administrator moves a server to another machine of the cluster, files included, in one click.
//
// The server stops; a new volume is created on the target machine; the files are streamed there through the
// node agents and verified end to end (tarvol.go); only then does the server switch to it — its node, its volume,
// its standard ports — and start again if it was running. The old volume is deleted last. Until the switch, any
// failure leaves the server where it was, with its files untouched.

const (
	transferBindTimeout = 3 * time.Minute
	selectedNodeAnn     = "volume.kubernetes.io/selected-node" // where a WaitForFirstConsumer volume gets created
	roleIncoming        = "incoming"                           // a transfer's new volume, until the switch
	roleOld             = "data-old"                           // the volume a server left, until it's deleted
	defaultTransferRate = 10                                   // MB/s: fast enough (1 GB in under 2 minutes), slow enough for hosts' anti-DDoS
	maxTransferRate     = 1000
	roleKept            = "data-kept" // the volume a server left when it didn't start on the new machine: never removed automatically
)

type transferState struct {
	Server  string `json:"server"`
	From    string `json:"from"`
	To      string `json:"to"`
	Phase   string `json:"phase"` // stopping, preparing, copying, switching, starting, done, failed
	Done    int64  `json:"done"`  // bytes streamed
	Total   int64  `json:"total"` // bytes of the files
	Rate    int    `json:"rate"`  // MB/s, 0 = no limit
	Files   int    `json:"files,omitempty"`
	Error   string `json:"error,omitempty"`
	Started int64  `json:"started"`
	Ended   int64  `json:"ended,omitempty"`
}

var transfers = struct {
	sync.Mutex
	m map[string]*transferState
}{m: map[string]*transferState{}}

func transferOf(id string) *transferState {
	transfers.Lock()
	defer transfers.Unlock()
	if t := transfers.m[id]; t != nil {
		c := *t
		return &c
	}
	return nil
}

func updateTransfer(t *transferState, f func(t *transferState)) {
	transfers.Lock()
	f(t)
	transfers.Unlock()
}

// transferRate: the speed limit of the next transfer (the last one chosen), in MB/s.
func (db *DB) transferRate() int {
	var raw string
	if db.QueryRow(`SELECT value FROM settings WHERE key='transfer_rate'`).Scan(&raw) == nil {
		var n int
		if _, err := fmt.Sscan(raw, &n); err == nil && n >= 0 && n <= maxTransferRate {
			return n
		}
	}
	return defaultTransferRate
}

func (db *DB) setTransferRate(n int) error {
	_, err := db.Exec(`INSERT INTO settings(key,value) VALUES('transfer_rate',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, fmt.Sprint(n))
	return err
}

// copyError explains a copy that broke: the panel lost one of the machines in the middle (the files are intact).
func copyError(ctx context.Context, err error, node string, rate int) error {
	var api *apiError
	if errors.As(err, &api) || errors.Is(err, errTarMismatch) || ctx.Err() != nil {
		return err
	}
	if rate > 0 {
		return errCode(502, "The connection to %s was lost during the copy (%s). A network filter, such as the host's anti-DDoS, may cut fast copies between machines: try a lower speed.", node, trErr("en", err))
	}
	return errCode(502, "The connection to %s was lost during the copy (%s). A network filter, such as the host's anti-DDoS, may cut fast copies between machines: set a speed limit.", node, trErr("en", err))
}

// ---------- Kubernetes side

// CreateClaimOn creates a server's new volume on a given node (the selected-node annotation is what the scheduler
// sets for the first pod of a WaitForFirstConsumer volume).
func (k *Kube) CreateClaimOn(ctx context.Context, s *Server, claim, node string) error {
	sc := k.storageClass
	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{Name: claim, Labels: srvLabels(s.ID, roleIncoming), Annotations: map[string]string{selectedNodeAnn: node}},
		Spec: corev1.PersistentVolumeClaimSpec{
			AccessModes:      []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
			StorageClassName: &sc,
			Resources:        corev1.VolumeResourceRequirements{Requests: corev1.ResourceList{corev1.ResourceStorage: mi(s.DiskMB)}},
		},
	}
	_, err := k.cs.CoreV1().PersistentVolumeClaims(k.ns).Create(ctx, pvc, metav1.CreateOptions{})
	return err
}

// WaitClaim waits for a claim's volume to exist and says where it is.
func (k *Kube) WaitClaim(ctx context.Context, claim string, timeout time.Duration) (VolRef, error) {
	deadline := time.Now().Add(timeout)
	for {
		ref, err := k.claimVolume(ctx, claim)
		if !errors.Is(err, ErrNoVolume) {
			return ref, err
		}
		if time.Now().After(deadline) {
			return ref, errCode(504, "The new volume wasn't created in %s", timeout.String())
		}
		select {
		case <-ctx.Done():
			return ref, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

func (k *Kube) LabelClaim(ctx context.Context, claim, role string) error {
	patch, _ := json.Marshal(map[string]any{"metadata": map[string]any{"labels": map[string]string{lblRole: role}}})
	_, err := k.cs.CoreV1().PersistentVolumeClaims(k.ns).Patch(ctx, claim, types.MergePatchType, patch, metav1.PatchOptions{})
	return err
}

func (k *Kube) DeleteClaim(ctx context.Context, claim string) error {
	err := k.cs.CoreV1().PersistentVolumeClaims(k.ns).Delete(ctx, claim, metav1.DeleteOptions{})
	if apierrors.IsNotFound(err) {
		return nil
	}
	return err
}

func (k *Kube) forgetVolume(id string) {
	k.mu.Lock()
	delete(k.vols, id)
	k.mu.Unlock()
}

// end: how the panel reaches a volume (directly on its own node, through the agent elsewhere).
func (k *Kube) end(ref VolRef) volEnd {
	if k.local(ref.Node) {
		return volEnd{Path: ref.Path}
	}
	return volEnd{Node: ref.Node, Dir: filepath.Base(ref.Path)}
}

// ---------- The move

type transferNode struct {
	Name    string `json:"name"`
	Current bool   `json:"current"`
	Free    int64  `json:"free"` // MB of memory not reserved by KubePilot's servers
	Servers int    `json:"servers"`
	Problem string `json:"problem,omitempty"` // why the server can't go there
}

// transferTargets: the machines of the cluster, and whether the server can move to each.
func (a *App) transferTargets(ctx context.Context, s *Server, lang string) ([]transferNode, string, error) {
	nodes, err := a.kube.clusterNodes(ctx)
	if err != nil {
		return nil, "", err
	}
	ref, err := a.kube.Volume(ctx, s.ID)
	from := ref.Node
	if err != nil || from == "" {
		from = a.serverNode(s)
	}
	agents := a.kube.agentNodes(ctx)
	loads := a.nodeLoads()
	var out []transferNode
	for i := range nodes {
		n := &nodes[i]
		tn := transferNode{Name: n.Name, Current: n.Name == from}
		if q, ok := n.Status.Allocatable[corev1.ResourceMemory]; ok {
			tn.Free = q.Value() >> 20
		}
		if l := loads[n.Name]; l != nil {
			tn.Free -= l.mem
			tn.Servers = l.servers
		}
		switch {
		case tn.Current:
			tn.Problem = tr(lang, "The server is already there")
		case usableNode(n, a.kube.local, agents) != nil:
			tn.Problem = trErr(lang, usableNode(n, a.kube.local, agents))
		case tn.Free < int64(s.MemoryMB)/2:
			tn.Problem = tr(lang, "Not enough free memory (%s MB)", fmt.Sprint(max(tn.Free, 0)))
		}
		out = append(out, tn)
	}
	return out, from, nil
}

// transfer moves the server; it runs in the background with the server's lock held.
func (a *App) transfer(ctx context.Context, s *Server, ts *transferState) error {
	hub := a.hub(s.ID)
	set := func(f func(t *transferState)) { updateTransfer(ts, f) }
	wasRunning := a.kube.Replicas(s.ID) > 0 || s.Asleep // an asleep server starts there, and auto-sleep puts it back to sleep
	a.clearAsleep(ctx, s)                               // mc-router must not wake it up in the middle

	// 1. stop it
	if wasRunning || a.kube.PodExists(s.ID) {
		set(func(t *transferState) { t.Phase = "stopping" })
		hub.daemon("Transfer to %s: stopping the server…", ts.To)
		if err := a.kube.SetReplicas(ctx, s.ID, 0); err != nil {
			return err
		}
		grace := 60 * time.Second
		if t, err := a.db.Template(s.TemplateID); err == nil {
			grace = time.Duration(t.StopGrace+20) * time.Second
		}
		if !a.waitPodGone(ctx, s.ID, grace) {
			_ = a.kube.KillPod(ctx, s.ID)
			if !a.waitPodGone(ctx, s.ID, 30*time.Second) {
				return errCode(409, "The server doesn't stop")
			}
		}
	}
	restart := func() {
		if wasRunning {
			if err := a.startServer(a.ctx, s); err != nil {
				hub.daemonErr("Failed to start: %s", err.Error())
			}
		}
	}

	// 2. its new volume, on the target
	set(func(t *transferState) { t.Phase = "preparing" })
	src, err := a.kube.Volume(ctx, s.ID)
	if err != nil {
		restart()
		return err
	}
	claim := "srv-" + s.ID + "t" + randomID(6) + "-data"
	if err := a.kube.CreateClaimOn(ctx, s, claim, ts.To); err != nil {
		restart()
		return err
	}
	switched := false
	defer func() {
		if !switched { // the server stays where it was: the copy goes
			if err := a.kube.DeleteClaim(context.WithoutCancel(ctx), claim); err != nil {
				log.Printf("transfer %s: removing the new volume %s: %v", s.ID, claim, err)
			}
		}
	}()
	dst, err := a.kube.WaitClaim(ctx, claim, transferBindTimeout)
	if err == nil && dst.Node != ts.To {
		err = errCode(500, "The new volume was created on %s instead of %s", dst.Node, ts.To)
	}
	if err != nil {
		restart()
		return err
	}

	// 3. the files, verified
	total, _ := a.kube.VolumeSize(ctx, s.ID)
	set(func(t *transferState) { t.Phase, t.Total = "copying", total })
	hub.daemon("Transfer to %s: copying the files…", ts.To)
	from, to := a.kube.end(src), a.kube.end(dst)
	st, err := copyVolume(ctx, a.kube.nodes, from, to, int64(ts.Rate)<<20, func(n int64) {
		set(func(t *transferState) { t.Done += n })
	})
	if err != nil {
		restart()
		remote := to.Node
		if remote == "" {
			remote = from.Node
		}
		return copyError(ctx, err, remote, ts.Rate)
	}
	set(func(t *transferState) { t.Files, t.Phase = st.Files, "switching" })

	// 4. the switch: from here on the server lives on the target
	oldClaim := claimName(s)
	if err := a.db.SetPlacement(s.ID, ts.To, claim); err != nil {
		restart()
		return err
	}
	switched = true
	s.Node, s.Volume = ts.To, claim
	a.kube.forgetVolume(s.ID)
	a.diskMu.Lock()
	a.disk[s.ID] = st.Bytes
	a.diskMu.Unlock()
	if err := a.kube.LabelClaim(ctx, claim, "data"); err != nil {
		log.Printf("transfer %s: label: %v", s.ID, err)
	}
	if s.HostPorts { // standard ports are taken per machine: new ones there, the game's usual one first
		if err := a.reallocate(ctx, s); err != nil {
			hub.daemonErr("Transfer: the standard ports couldn't be moved: %s", err.Error())
		}
	}
	if sp, err := a.spec(s); err == nil {
		_ = a.kube.EnsureService(ctx, sp)
		if !wasRunning { // the stopped server's StatefulSet points at its new volume and machine
			if err := a.kube.ApplyStatefulSet(ctx, sp, 0); err != nil {
				return a.keepOld(ctx, s, oldClaim, err)
			}
		}
	}
	if wasRunning {
		set(func(t *transferState) { t.Phase = "starting" })
		if err := a.startServer(ctx, s); err != nil {
			return a.keepOld(ctx, s, oldClaim, err)
		}
	}

	// 5. the old volume goes
	_ = a.kube.LabelClaim(ctx, oldClaim, roleOld)
	if err := a.kube.DeleteClaim(ctx, oldClaim); err != nil {
		log.Printf("transfer %s: deleting the old volume %s: %v", s.ID, oldClaim, err)
	}
	hub.daemon("Transfer to %s done: %s files.", ts.To, fmt.Sprint(st.Files))
	return nil
}

// keepOld: the server moved but didn't start there — its old volume is kept (labelled), so nothing is lost.
// It goes with the server, or by hand.
func (a *App) keepOld(ctx context.Context, s *Server, oldClaim string, err error) error {
	_ = a.kube.LabelClaim(ctx, oldClaim, roleKept)
	log.Printf("transfer %s: moved, but: %v (old volume %s kept)", s.ID, err, oldClaim)
	return errCode(500, "The files were moved, but the server didn't start on its new machine: %s", trErr("en", err))
}

// transferCleanup, at start: the volumes of a transfer the panel's restart cut short.
func (a *App) transferCleanup(ctx context.Context) {
	if a.kube == nil {
		return
	}
	list, err := a.kube.cs.CoreV1().PersistentVolumeClaims(a.kube.ns).List(ctx, metav1.ListOptions{LabelSelector: lblRole + " in (" + roleIncoming + "," + roleOld + ")"})
	if err != nil {
		return
	}
	for _, pvc := range list.Items {
		id := pvc.Labels[lblServer]
		if t := transferOf(id); t != nil && t.Ended == 0 {
			continue // a transfer started since
		}
		s, err := a.db.Server(id)
		switch {
		case err == nil && claimName(s) == pvc.Name: // the switch was recorded: it's the server's volume
			_ = a.kube.LabelClaim(ctx, pvc.Name, "data")
			continue
		case err != nil && !errors.Is(err, ErrNotFound):
			continue // the database can't say: keep it
		}
		log.Printf("transfer: removing the volume %s left by an interrupted transfer", pvc.Name)
		_ = a.kube.DeleteClaim(ctx, pvc.Name)
	}
}

// transferring: files can't be reached while they are being moved (an edit would be left behind).
func transferring(id string) error {
	if t := transferOf(id); t != nil && t.Ended == 0 {
		return errCode(409, "The server is being moved to another machine: its files are back when it's done")
	}
	return nil
}

// ---------- API

// GET /api/admin/servers/{id}/transfer
func (a *App) handleTransferInfo(w http.ResponseWriter, r *http.Request, u *User) {
	s, err := a.db.Server(r.PathValue("id"))
	if err != nil {
		writeErr(w, r, err)
		return
	}
	if a.kube == nil {
		writeErr(w, r, errCode(409, "Transfers need Kubernetes"))
		return
	}
	nodes, from, err := a.transferTargets(r.Context(), s, langOf(r))
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"from": from, "nodes": nodes, "state": transferOf(s.ID), "hostPorts": s.HostPorts, "rate": a.db.transferRate()})
}

// POST /api/admin/servers/{id}/transfer {node}
func (a *App) handleTransfer(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		Node string `json:"node"`
		Rate *int   `json:"rate"` // MB/s, 0 = no limit; nil = the last one chosen
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, r, err)
		return
	}
	s, err := a.db.Server(r.PathValue("id"))
	if err != nil {
		writeErr(w, r, err)
		return
	}
	if a.kube == nil {
		writeErr(w, r, errCode(409, "Transfers need Kubernetes"))
		return
	}
	lang := langOf(r)
	nodes, from, err := a.transferTargets(r.Context(), s, lang)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	var target *transferNode
	for i := range nodes {
		if nodes[i].Name == in.Node {
			target = &nodes[i]
		}
	}
	switch {
	case target == nil:
		writeErr(w, r, errCode(400, "Unknown node: %s", in.Node))
		return
	case target.Problem != "":
		writeErr(w, r, errCode(409, target.Problem))
		return
	case a.kube.State(s.ID).Status == "installing":
		writeErr(w, r, errCode(409, "Installation in progress, please wait"))
		return
	}
	rate := a.db.transferRate()
	if in.Rate != nil {
		if *in.Rate < 0 || *in.Rate > maxTransferRate {
			writeErr(w, r, errCode(400, "The speed limit must be between 0 (none) and %s MB/s", fmt.Sprint(maxTransferRate)))
			return
		}
		rate = *in.Rate
	}
	if t := transferOf(s.ID); t != nil && t.Ended == 0 {
		writeErr(w, r, errCode(409, "A transfer of this server is already running"))
		return
	}
	lock := a.serverLock(s.ID)
	if !lock.TryLock() {
		writeErr(w, r, errCode(409, "Another action is already running on this server"))
		return
	}
	if err := a.db.setTransferRate(rate); err != nil {
		writeErr(w, r, err)
		return
	}
	ts := &transferState{Server: s.ID, From: from, To: in.Node, Phase: "stopping", Rate: rate, Started: now()}
	transfers.Lock()
	transfers.m[s.ID] = ts
	transfers.Unlock()
	a.db.LogActivity(s.ID, u, clientIP(r), "server.transfer", from+" → "+in.Node)
	go func() {
		defer lock.Unlock()
		err := a.transfer(a.ctx, s, ts)
		updateTransfer(ts, func(t *transferState) {
			t.Ended = now()
			if err != nil {
				t.Phase, t.Error = "failed", trErr(lang, err)
			} else {
				t.Phase = "done"
			}
		})
		if err != nil {
			log.Printf("transfer %s to %s: %v", s.ID, in.Node, err)
			a.hub(s.ID).daemonErr("Transfer failed: %s", trErr("en", err))
		}
	}()
	writeJSON(w, 202, transferOf(s.ID))
}
