//go:build k8s

package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// On a real cluster, in a throwaway namespace (KP_TEST_NS, created and deleted here):
// go test -tags k8s -run TestTransferVolumesOnCluster -args… with KUBECONFIG, KP_TEST_NODES="a,b",
// KP_TEST_STORAGE_ROOT (the StorageClass' folder for that namespace) and KP_TEST_STORAGE_CLASS.
func TestTransferVolumesOnCluster(t *testing.T) {
	ns := os.Getenv("KP_TEST_NS")
	if ns == "" {
		t.Skip("KP_TEST_NS not set")
	}
	k, err := newKube(Config{Kubeconfig: os.Getenv("KUBECONFIG"), Namespace: ns, StorageRoot: os.Getenv("KP_TEST_STORAGE_ROOT"), StorageClass: os.Getenv("KP_TEST_STORAGE_CLASS")})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := k.cs.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: ns}}, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = k.cs.CoreV1().Namespaces().Delete(context.Background(), ns, metav1.DeleteOptions{}) })
	s := &Server{ID: "xfertest1", DiskMB: 64}
	for _, node := range filepath.SplitList(os.Getenv("KP_TEST_NODES")) {
		claim := "srv-xfertest1t" + randomID(6) + "-data"
		if err := k.CreateClaimOn(ctx, s, claim, node); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		ref, err := k.WaitClaim(ctx, claim, time.Minute)
		if err != nil {
			t.Fatalf("%s: %v", node, err)
		}
		t.Logf("%s: bound in %s at %s", node, time.Since(start).Round(time.Second), ref.Path)
		if ref.Node != node || ref.Claim != claim || filepath.Base(ref.Path) != claim || !validVolDir(filepath.Base(ref.Path), ns) {
			t.Fatalf("%s: %+v", node, ref)
		}
		if err := k.LabelClaim(ctx, claim, "data"); err != nil {
			t.Fatal(err)
		}
		pvc, _ := k.cs.CoreV1().PersistentVolumeClaims(ns).Get(ctx, claim, metav1.GetOptions{})
		if pvc.Labels[lblRole] != "data" || pvc.Labels[lblServer] != "xfertest1" {
			t.Fatalf("labels %v", pvc.Labels)
		}
		// the server's claim follows the database
		k.claimOf = func(string) string { return claim }
		if got, err := k.Volume(ctx, "xfertest1"); err != nil || got.Claim != claim || got.Node != node {
			t.Fatalf("Volume: %+v %v", got, err)
		}
		if err := k.DeleteClaim(ctx, claim); err != nil {
			t.Fatal(err)
		}
		if err := k.DeleteClaim(ctx, claim); err != nil { // already gone: fine
			t.Fatal(err)
		}
	}
}
