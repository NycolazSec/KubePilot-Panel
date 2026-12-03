package main

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
	"sync"
	"syscall"
	"time"
)

// A whole volume as a tar stream, to move a server to another node (transfer.go). The stream ends with a trailer
// saying what was sent — counts and a SHA-256 of every path, owner, mode, link and byte — and the receiving side
// recomputes it: a copy that differs in anything fails, and the server keeps its old volume.
//
// The same code runs in the panel (volumes of its own node) and in the node agents (the others).

const tarTrailer = ".kubepilot-transfer"

type tarStats struct {
	Files   int    `json:"files"`
	Dirs    int    `json:"dirs"`
	Links   int    `json:"links"`
	Bytes   int64  `json:"bytes"`
	Skipped int    `json:"skipped"` // sockets, FIFOs, devices: not data, not copied
	Digest  string `json:"digest"`
}

type tarSum struct {
	h  hash.Hash
	st tarStats
}

func newTarSum() *tarSum { return &tarSum{h: sha256.New()} }

func (s *tarSum) entry(h *tar.Header) {
	fmt.Fprintf(s.h, "%c\x00%s\x00%s\x00%d\x00%o\x00%d\x00%d\n", h.Typeflag, strings.TrimSuffix(h.Name, "/"), h.Linkname, h.Size, h.Mode, h.Uid, h.Gid)
	switch h.Typeflag {
	case tar.TypeDir:
		s.st.Dirs++
	case tar.TypeSymlink:
		s.st.Links++
	case tar.TypeReg:
		s.st.Files++
		s.st.Bytes += h.Size
	}
}

func (s *tarSum) stats() tarStats {
	st := s.st
	st.Digest = hex.EncodeToString(s.h.Sum(nil))
	return st
}

// modeBits keeps the permission bits with setuid, setgid and sticky.
func modeBits(m fs.FileMode) int64 {
	b := int64(m.Perm())
	if m&fs.ModeSetuid != 0 {
		b |= 0o4000
	}
	if m&fs.ModeSetgid != 0 {
		b |= 0o2000
	}
	if m&fs.ModeSticky != 0 {
		b |= 0o1000
	}
	return b
}

func fileMode(b int64) fs.FileMode {
	m := fs.FileMode(b & 0o777)
	if b&0o4000 != 0 {
		m |= fs.ModeSetuid
	}
	if b&0o2000 != 0 {
		m |= fs.ModeSetgid
	}
	if b&0o1000 != 0 {
		m |= fs.ModeSticky
	}
	return m
}

// writeVolTar writes every directory, regular file and symbolic link of the volume, then the trailer. Any read
// error stops it: a copy is complete or it doesn't count. The server is stopped while it runs.
func writeVolTar(root *os.Root, w io.Writer) (tarStats, error) {
	tw := tar.NewWriter(w)
	sum := newTarSum()
	err := fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == "." {
			return nil
		}
		if p == tarTrailer {
			return fmt.Errorf("the volume holds a file named %s", tarTrailer)
		}
		info, err := root.Lstat(p)
		if err != nil {
			return err
		}
		h := &tar.Header{Name: p, Mode: modeBits(info.Mode()), ModTime: info.ModTime().Truncate(time.Second), Format: tar.FormatPAX}
		if st, ok := info.Sys().(*syscall.Stat_t); ok {
			h.Uid, h.Gid = int(st.Uid), int(st.Gid)
		}
		switch t := info.Mode().Type(); {
		case t == fs.ModeDir:
			h.Typeflag, h.Name = tar.TypeDir, p+"/"
		case t == fs.ModeSymlink:
			if h.Linkname, err = root.Readlink(p); err != nil {
				return err
			}
			h.Typeflag = tar.TypeSymlink
		case t.IsRegular():
			h.Typeflag, h.Size = tar.TypeReg, info.Size()
		default:
			sum.st.Skipped++
			return nil
		}
		sum.entry(h)
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg {
			return nil
		}
		f, err := root.OpenFile(p, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
		if err != nil {
			return err
		}
		defer f.Close()
		n, err := io.Copy(io.MultiWriter(tw, sum.h), io.LimitReader(f, h.Size))
		if err == nil && n != h.Size {
			err = fmt.Errorf("%s changed while it was copied", p)
		}
		return err
	})
	if err != nil {
		return tarStats{}, err
	}
	st := sum.stats()
	trailer, _ := json.Marshal(st)
	if err := tw.WriteHeader(&tar.Header{Name: tarTrailer, Typeflag: tar.TypeReg, Size: int64(len(trailer)), Mode: 0o600, Format: tar.FormatPAX}); err != nil {
		return tarStats{}, err
	}
	if _, err := tw.Write(trailer); err != nil {
		return tarStats{}, err
	}
	return st, tw.Close()
}

var errTarMismatch = errors.New("the copy doesn't match the original")

// readVolTar extracts a stream of writeVolTar into an empty volume and checks it against the trailer. Paths stay
// inside the volume (os.Root); owners, modes and times are kept; links are recreated as they were.
func readVolTar(root *os.Root, r io.Reader) (tarStats, error) {
	if entries, err := fs.ReadDir(root.FS(), "."); err != nil {
		return tarStats{}, err
	} else if len(entries) > 0 {
		return tarStats{}, errors.New("the new volume isn't empty")
	}
	tr := tar.NewReader(r)
	sum := newTarSum()
	var sent *tarStats
	type dirMeta struct {
		name string
		mode int64
		t    time.Time
	}
	var dirs []dirMeta
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return tarStats{}, err
		}
		if sent != nil {
			return tarStats{}, errors.New("data after the end of the copy")
		}
		if h.Name == tarTrailer && h.Typeflag == tar.TypeReg {
			var st tarStats
			if err := json.NewDecoder(io.LimitReader(tr, 64<<10)).Decode(&st); err != nil {
				return tarStats{}, err
			}
			sent = &st
			continue
		}
		name := strings.TrimSuffix(h.Name, "/")
		if !fs.ValidPath(name) || name == "." || path.Clean(name) != name {
			return tarStats{}, fmt.Errorf("invalid path in the copy: %q", h.Name)
		}
		sum.entry(h)
		switch h.Typeflag {
		case tar.TypeDir:
			if err := root.Mkdir(name, 0o700); err != nil {
				return tarStats{}, err
			}
			if err := root.Lchown(name, h.Uid, h.Gid); err != nil {
				return tarStats{}, err
			}
			dirs = append(dirs, dirMeta{name, h.Mode, h.ModTime})
		case tar.TypeReg:
			f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600)
			if err != nil {
				return tarStats{}, err
			}
			n, err := io.Copy(io.MultiWriter(f, sum.h), tr)
			if cerr := f.Close(); err == nil {
				err = cerr
			}
			if err == nil && n != h.Size {
				err = io.ErrUnexpectedEOF
			}
			if err == nil {
				err = root.Lchown(name, h.Uid, h.Gid)
			}
			if err == nil {
				err = root.Chmod(name, fileMode(h.Mode))
			}
			if err == nil {
				err = root.Chtimes(name, h.ModTime, h.ModTime)
			}
			if err != nil {
				return tarStats{}, err
			}
		case tar.TypeSymlink:
			if err := root.Symlink(h.Linkname, name); err != nil {
				return tarStats{}, err
			}
			if err := root.Lchown(name, h.Uid, h.Gid); err != nil {
				return tarStats{}, err
			}
		default:
			return tarStats{}, fmt.Errorf("unexpected entry in the copy: %q", h.Name)
		}
	}
	if sent == nil {
		return tarStats{}, errors.New("the copy ended early")
	}
	got := sum.stats()
	got.Skipped = sent.Skipped
	if got != *sent {
		return got, errTarMismatch
	}
	for i := len(dirs) - 1; i >= 0; i-- { // last: a read-only folder would have refused its content
		d := dirs[i]
		if err := root.Chmod(d.name, fileMode(d.mode)); err != nil {
			return got, err
		}
		if err := root.Chtimes(d.name, d.t, d.t); err != nil {
			return got, err
		}
	}
	return got, nil
}

// ---------- Between two volumes, wherever they are

// volEnd: one side of a copy — a folder of the panel's node, or a volume folder of another node (its agent).
type volEnd struct {
	Path string // local: the folder
	Node string // remote: the node,
	Dir  string // and the volume's folder below its storage root
}

func (e volEnd) local() bool { return e.Path != "" }

// countingReader reports the bytes going through.
// pacedReader reads at most rate bytes a second (0 = no limit), in small chunks, so the stream has no bursts.
type pacedReader struct {
	ctx   context.Context
	r     io.Reader
	rate  int64
	start time.Time
	n     int64
}

const pacedChunk = 64 << 10

func (p *pacedReader) Read(b []byte) (int, error) {
	if p.rate <= 0 {
		return p.r.Read(b)
	}
	if p.start.IsZero() {
		p.start = time.Now()
	}
	if len(b) > pacedChunk {
		b = b[:pacedChunk]
	}
	// the bytes already read are due at start + n/rate: wait for that
	if d := time.Until(p.start.Add(time.Duration(float64(p.n) / float64(p.rate) * float64(time.Second)))); d > 0 {
		t := time.NewTimer(d)
		select {
		case <-p.ctx.Done():
			t.Stop()
			return 0, p.ctx.Err()
		case <-t.C:
		}
	}
	n, err := p.r.Read(b)
	p.n += int64(n)
	return n, err
}

type countingReader struct {
	r  io.Reader
	fn func(int64)
}

func (c countingReader) Read(b []byte) (int, error) {
	n, err := c.r.Read(b)
	if n > 0 && c.fn != nil {
		c.fn(int64(n))
	}
	return n, err
}

// copyVolume copies src into the empty dst and returns what was copied, verified end to end.
// rate caps the stream in bytes a second (0 = as fast as it goes): some hosts' anti-DDoS cuts the link between two
// machines when one sends to the other at full speed.
func copyVolume(ctx context.Context, pool *nodePool, src, dst volEnd, rate int64, progress func(int64)) (tarStats, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if (!src.local() || !dst.local()) && pool == nil {
		return tarStats{}, errNoAgent
	}

	// the source writes a stream…
	var stream io.Reader
	var srcDone func() error
	if src.local() {
		root, err := os.OpenRoot(src.Path)
		if err != nil {
			return tarStats{}, err
		}
		pr, pw := io.Pipe()
		errc := make(chan error, 1)
		go func() {
			_, err := writeVolTar(root, pw)
			root.Close()
			pw.CloseWithError(err)
			errc <- err
		}()
		context.AfterFunc(ctx, func() { pr.CloseWithError(context.Canceled) })
		stream, srcDone = pr, func() error { return <-errc }
	} else {
		s, in, out, stderr, err := pool.session(ctx, src.Node, agentOp{Op: "tarout", Vol: src.Dir})
		if err != nil {
			return tarStats{}, err
		}
		defer s.Close()
		in.Close()
		context.AfterFunc(ctx, func() { s.Close() })
		stream, srcDone = out, func() error { return agentWait(s, stderr) }
	}
	stream = &pacedReader{ctx: ctx, r: countingReader{stream, progress}, rate: rate}

	// …that the destination reads
	var st tarStats
	var err error
	if dst.local() {
		var root *os.Root
		if root, err = os.OpenRoot(dst.Path); err == nil {
			st, err = readVolTar(root, stream)
			root.Close()
		}
	} else {
		st, err = remoteTarIn(ctx, pool, dst, stream)
	}
	if err != nil {
		cancel() // stops the source
		_ = srcDone()
		return st, err
	}
	_, _ = io.Copy(io.Discard, stream) // the source's end of the tar stream
	if err := srcDone(); err != nil {
		return st, err
	}
	return st, nil
}

func remoteTarIn(ctx context.Context, pool *nodePool, dst volEnd, r io.Reader) (tarStats, error) {
	s, in, out, stderr, err := pool.session(ctx, dst.Node, agentOp{Op: "tarin", Vol: dst.Dir})
	if err != nil {
		return tarStats{}, err
	}
	defer s.Close()
	context.AfterFunc(ctx, func() { s.Close() })
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _ = io.Copy(in, r)
		in.Close()
	}()
	var st tarStats
	decErr := json.NewDecoder(io.LimitReader(out, 64<<10)).Decode(&st)
	err = agentWait(s, stderr)
	if err == nil && decErr != nil {
		err = decErr
	}
	if err != nil {
		s.Close()
	}
	wg.Wait()
	return st, err
}

// agentWait waits for an agent operation and turns its failure into the agent's message.
func agentWait(s interface{ Wait() error }, stderr interface{ String() string }) error {
	if err := s.Wait(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return agentError(msg)
		}
		return err
	}
	return nil
}
