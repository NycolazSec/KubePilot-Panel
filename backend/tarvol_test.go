package main

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/types"
)

// makeVolume fills a folder with what game servers hold: nested folders, big and empty files, modes, owners,
// links (one pointing outside), a read-only folder, a FIFO.
// tempVolDir: a temporary folder the test can remove even when it holds read-only folders (CI doesn't run as root).
func tempVolDir(t *testing.T) string {
	dir := t.TempDir()
	t.Cleanup(func() { // runs before TempDir's own cleanup
		_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err == nil && d.IsDir() {
				_ = os.Chmod(p, 0o700)
			}
			return nil
		})
	})
	return dir
}

func makeVolume(t *testing.T, dir string) {
	t.Helper()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(dir, "world/region"), 0o750))
	must(os.MkdirAll(filepath.Join(dir, "plugins/Essentials"), 0o755))
	must(os.MkdirAll(filepath.Join(dir, "node_modules/.bin"), 0o755))
	big := bytes.Repeat([]byte("minecraft-region-"), 200_000)
	must(os.WriteFile(filepath.Join(dir, "world/region/r.0.0.mca"), big, 0o644))
	must(os.WriteFile(filepath.Join(dir, "server.properties"), []byte("motd=héllo\n"), 0o600))
	must(os.WriteFile(filepath.Join(dir, "empty.txt"), nil, 0o644))
	must(os.WriteFile(filepath.Join(dir, "start.sh"), []byte("#!/bin/sh\n"), 0o755))
	must(os.WriteFile(filepath.Join(dir, "plugins/Essentials/config.yml"), []byte("a: 1\n"), 0o640))
	must(os.Symlink("../lib/cli.js", filepath.Join(dir, "node_modules/.bin/tool")))
	must(os.Symlink("/etc/passwd", filepath.Join(dir, "outside")))
	must(os.MkdirAll(filepath.Join(dir, "locked"), 0o755))
	must(os.WriteFile(filepath.Join(dir, "locked/keep"), []byte("x"), 0o444))
	must(os.Chmod(filepath.Join(dir, "locked"), 0o555))
	must(syscall.Mkfifo(filepath.Join(dir, "pipe"), 0o600))
	if os.Geteuid() == 0 {
		must(os.Lchown(filepath.Join(dir, "server.properties"), 1000, 1000))
		must(os.Lchown(filepath.Join(dir, "world"), 988, 988))
		must(os.Lchown(filepath.Join(dir, "node_modules/.bin/tool"), 1000, 1000))
	}
	old := time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)
	must(os.Chtimes(filepath.Join(dir, "server.properties"), old, old))
	must(os.Chtimes(filepath.Join(dir, "plugins"), old, old))
}

type entry struct {
	mode     fs.FileMode
	uid, gid uint32
	size     int64
	mtime    int64
	link     string
	sum      string
}

// snapshot describes a folder, without following links (FIFOs left out: they are not copied).
func snapshot(t *testing.T, dir string) map[string]entry {
	t.Helper()
	out := map[string]entry{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		if info.Mode()&fs.ModeNamedPipe != 0 {
			return nil
		}
		st := info.Sys().(*syscall.Stat_t)
		e := entry{mode: info.Mode(), uid: st.Uid, gid: st.Gid}
		switch {
		case info.Mode()&fs.ModeSymlink != 0:
			e.link, _ = os.Readlink(p)
		case info.Mode().IsRegular():
			b, _ := os.ReadFile(p)
			e.size, e.mtime, e.sum = info.Size(), info.ModTime().Unix(), string(b[:min(len(b), 64)])+string(rune(len(b)))
		case info.IsDir() && rel != ".":
			e.mtime = info.ModTime().Unix()
		}
		out[rel] = e
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func sameTree(t *testing.T, a, b string) {
	t.Helper()
	sa, sb := snapshot(t, a), snapshot(t, b)
	if len(sa) != len(sb) {
		t.Errorf("%d entries, copy has %d", len(sa), len(sb))
	}
	for p, e := range sa {
		if p == "." {
			continue
		}
		if got, ok := sb[p]; !ok || got != e {
			t.Errorf("%s: %+v, copy %+v (present %v)", p, e, got, ok)
		}
	}
}

func TestVolTarRoundTrip(t *testing.T) {
	src, dst := tempVolDir(t), tempVolDir(t)
	makeVolume(t, src)
	var moved int64
	st, err := copyVolume(context.Background(), nil, volEnd{Path: src}, volEnd{Path: dst}, 0, func(n int64) { moved += n })
	if err != nil {
		t.Fatal(err)
	}
	if st.Files != 6 || st.Links != 2 || st.Dirs != 7 || st.Skipped != 1 || st.Bytes < 3_400_000 || moved < st.Bytes || len(st.Digest) != 64 {
		t.Fatalf("stats %+v, %d bytes moved", st, moved)
	}
	sameTree(t, src, dst)
	// into a volume that isn't empty: refused
	if _, err := copyVolume(context.Background(), nil, volEnd{Path: src}, volEnd{Path: dst}, 0, nil); err == nil || !strings.Contains(err.Error(), "isn't empty") {
		t.Fatalf("non-empty destination: %v", err)
	}
}

func TestVolTarDetectsDamage(t *testing.T) {
	src := tempVolDir(t)
	makeVolume(t, src)
	root, _ := os.OpenRoot(src)
	defer root.Close()
	var buf bytes.Buffer
	if _, err := writeVolTar(root, &buf); err != nil {
		t.Fatal(err)
	}
	extract := func(b []byte) error {
		dst, err := os.OpenRoot(tempVolDir(t))
		if err != nil {
			t.Fatal(err)
		}
		defer dst.Close()
		_, err = readVolTar(dst, bytes.NewReader(b))
		return err
	}
	if err := extract(buf.Bytes()); err != nil {
		t.Fatalf("intact: %v", err)
	}
	// one byte of a file changed in transit
	bad := bytes.Clone(buf.Bytes())
	i := bytes.Index(bad, []byte("minecraft-region-"))
	bad[i+5] ^= 1
	if err := extract(bad); !errors.Is(err, errTarMismatch) {
		t.Fatalf("damaged: %v", err)
	}
	// cut before the trailer
	j := bytes.Index(buf.Bytes(), []byte(tarTrailer))
	if err := extract(buf.Bytes()[:j-200]); err == nil {
		t.Fatal("a truncated copy must fail")
	}
	// paths out of the volume, and devices
	for _, h := range []*tar.Header{
		{Name: "../evil", Typeflag: tar.TypeReg},
		{Name: "/etc/evil", Typeflag: tar.TypeReg},
		{Name: "a/../../evil", Typeflag: tar.TypeReg},
		{Name: "dev", Typeflag: tar.TypeChar},
	} {
		var b bytes.Buffer
		tw := tar.NewWriter(&b)
		_ = tw.WriteHeader(h)
		_ = tw.Close()
		if err := extract(b.Bytes()); err == nil {
			t.Errorf("%q accepted", h.Name)
		}
	}
	// a link can't be used to write outside: the next entry goes through it
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	_ = tw.WriteHeader(&tar.Header{Name: "escape", Typeflag: tar.TypeSymlink, Linkname: "/tmp"})
	_ = tw.WriteHeader(&tar.Header{Name: "escape/x", Typeflag: tar.TypeReg, Size: 1})
	_, _ = tw.Write([]byte("x"))
	_ = tw.Close()
	if err := extract(b.Bytes()); err == nil {
		t.Fatal("writing through a link must fail")
	}
}

func TestCopyVolumeThroughAgents(t *testing.T) {
	rootA, rootB := tempVolDir(t), tempVolDir(t)
	addrs := map[string]string{"node-a": startAgent(t, rootA), "node-b": startAgent(t, rootB)}
	pool, err := newNodePool(nil, "", "", staticToken(testNodeToken))
	if err != nil {
		t.Fatal(err)
	}
	pool.resolve = func(_ context.Context, node string) (string, types.UID, error) {
		return addrs[node], types.UID("agent-" + node), nil
	}
	ctx := context.Background()
	src := filepath.Join(rootA, "srv-abc123-data")
	makeVolume(t, src)
	cases := []struct {
		name     string
		from, to volEnd
		dir      string
	}{
		{"remote to remote", volEnd{Node: "node-a", Dir: "srv-abc123-data"}, volEnd{Node: "node-b", Dir: "srv-abc123x1-data"}, filepath.Join(rootB, "srv-abc123x1-data")},
		{"remote to local", volEnd{Node: "node-a", Dir: "srv-abc123-data"}, volEnd{Path: filepath.Join(rootB, "srv-abc123x2-data")}, filepath.Join(rootB, "srv-abc123x2-data")},
		{"local to remote", volEnd{Path: src}, volEnd{Node: "node-b", Dir: "srv-abc123x3-data"}, filepath.Join(rootB, "srv-abc123x3-data")},
	}
	for _, c := range cases {
		if err := os.Mkdir(c.dir, 0o755); err != nil {
			t.Fatal(err)
		}
		st, err := copyVolume(ctx, pool, c.from, c.to, 0, nil)
		if err != nil || st.Files != 6 {
			t.Fatalf("%s: %+v %v", c.name, st, err)
		}
		sameTree(t, src, c.dir)
	}
	// a speed limit holds through the agents: the stream (a few MB) takes as long as the limit says
	paced := filepath.Join(rootB, "srv-abc123x4-data")
	if err := os.Mkdir(paced, 0o755); err != nil {
		t.Fatal(err)
	}
	const rate = 16 << 20
	start := time.Now()
	var streamed int64
	st, err := copyVolume(ctx, pool, volEnd{Node: "node-a", Dir: "srv-abc123-data"}, volEnd{Node: "node-b", Dir: "srv-abc123x4-data"}, rate, func(n int64) { streamed += n })
	if err != nil || st.Files != 6 {
		t.Fatalf("paced: %+v %v", st, err)
	}
	if min := time.Duration(float64(streamed-pacedChunk) / rate * float64(time.Second)); time.Since(start) < min {
		t.Fatalf("paced: %d bytes in %s, under %s", streamed, time.Since(start), min)
	}
	sameTree(t, src, paced)
	// the agent refuses a volume that isn't a server's, and a destination that isn't empty
	if _, err := copyVolume(ctx, pool, volEnd{Node: "node-a", Dir: "srv-abc123-data"}, volEnd{Node: "node-b", Dir: "../etc"}, 0, nil); err == nil {
		t.Fatal("invalid volume accepted")
	}
	_, err = copyVolume(ctx, pool, volEnd{Node: "node-a", Dir: "srv-abc123-data"}, volEnd{Node: "node-b", Dir: "srv-abc123x1-data"}, 0, nil)
	if err == nil || !strings.Contains(err.Error(), "isn't empty") {
		t.Fatalf("non-empty: %v", err)
	}
	// without agents, only the panel's own node
	if _, err := copyVolume(ctx, nil, volEnd{Node: "node-a", Dir: "srv-abc123-data"}, volEnd{Path: tempVolDir(t)}, 0, nil); !errors.Is(err, errNoAgent) {
		t.Fatalf("no agents: %v", err)
	}
}

func TestPacedReader(t *testing.T) {
	data := bytes.Repeat([]byte("x"), 320<<10)
	// no limit: as fast as it goes
	start := time.Now()
	if n, _ := io.Copy(io.Discard, &pacedReader{ctx: context.Background(), r: bytes.NewReader(data)}); n != int64(len(data)) || time.Since(start) > 100*time.Millisecond {
		t.Fatalf("unlimited: %d bytes in %s", n, time.Since(start))
	}
	// 1 MB/s: the first chunk at once, the other 256 KB over a quarter of a second, never more than 64 KB a read
	start = time.Now()
	p := &pacedReader{ctx: context.Background(), r: bytes.NewReader(data), rate: 1 << 20}
	buf := make([]byte, 1<<20)
	var got int
	for {
		n, err := p.Read(buf)
		if n > pacedChunk {
			t.Fatalf("a read of %d bytes", n)
		}
		got += n
		if err == io.EOF {
			break
		}
	}
	if took := time.Since(start); got != len(data) || took < 230*time.Millisecond || took > 600*time.Millisecond {
		t.Fatalf("1 MB/s: %d bytes in %s", got, took)
	}
	// it stops with its context
	ctx, cancel := context.WithCancel(context.Background())
	p = &pacedReader{ctx: ctx, r: bytes.NewReader(data), rate: 1024}
	_, _ = p.Read(buf)
	cancel()
	if _, err := p.Read(buf); !errors.Is(err, context.Canceled) {
		t.Fatalf("after cancel: %v", err)
	}
}
