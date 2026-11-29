// Package record captures and verifies private record/1 evidence.
package record

import (
	"bufio"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

const Directory = "artifacts/record"
const Chain = Directory + "/chain.jsonl"
const Policy = "record/1;http-entity;shadow-600s-copy-check"

// Ref identifies stored bytes relative to the run root.
type Ref struct {
	Path   string `json:"path"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

type Event struct {
	Kind    string          `json:"kind"`
	Ordinal int             `json:"ordinal"`
	At      time.Time       `json:"at"`
	Payload json.RawMessage `json:"payload"`
}

type ProducerEnd struct {
	Events int `json:"events"`
	Losses int `json:"losses"`
}

// Producer is a durable outbox. The sole chain writer consumes these journals
// after the producers stop. A relay restart gets its own journal.
type Producer struct {
	mu              sync.Mutex
	file            *os.File
	ordinal, losses int
}

func StartProducer(root, source string, at time.Time) (*Producer, error) {
	f, err := os.CreateTemp(filepath.Join(root, Directory), source+"-*.jsonl")
	if err != nil {
		return nil, err
	}
	p := &Producer{file: f}
	if err := p.emit("producer_start", at, struct{}{}); err != nil {
		f.Close()
		return nil, err
	}
	return p, nil
}

func (p *Producer) emit(kind string, at time.Time, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	p.ordinal++
	line, err := json.Marshal(Event{Kind: kind, Ordinal: p.ordinal, At: at.UTC(), Payload: raw})
	if err != nil {
		return err
	}
	if _, err := p.file.Write(append(line, '\n')); err != nil {
		return err
	}
	return p.file.Sync()
}

func (p *Producer) Emit(kind string, at time.Time, payload any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.file != nil && p.emit(kind, at, payload) != nil {
		p.losses++
	}
}

func (p *Producer) Close(at time.Time, losses int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.file == nil {
		return nil
	}
	err := errors.Join(p.emit("producer_stop", at, ProducerEnd{Events: p.ordinal, Losses: p.losses + losses}), p.file.Close())
	p.file = nil
	return err
}

func Init(root string) error {
	path := filepath.Join(root, Directory)
	if err := os.MkdirAll(path, 0o700); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
		return errors.New("record spool must be a private directory")
	}
	for _, name := range []string{"bodies", "snapshots"} {
		if err := os.MkdirAll(filepath.Join(path, name), 0o700); err != nil {
			return err
		}
	}
	return nil
}

type Blob struct {
	root  string
	file  *os.File
	hash  hash.Hash
	bytes int64
	err   error
}

// NewBody creates a private streaming sink. A sink error never changes relay
// forwarding. The caller records the failed sink as a coverage gap.
func NewBody(root string) *Blob {
	f, err := os.CreateTemp(filepath.Join(root, Directory), ".entity-*.tmp")
	return &Blob{root: root, file: f, hash: sha256.New(), err: err}
}

func (b *Blob) Write(data []byte) {
	if b.err != nil {
		return
	}
	var n int
	n, b.err = b.file.Write(data)
	b.hash.Write(data[:n])
	b.bytes += int64(n)
}

func (b *Blob) Open() (*os.File, error) {
	if b.err != nil {
		return nil, b.err
	}
	return os.Open(b.file.Name())
}

func (b *Blob) Finish() (*Ref, error) {
	if b.file != nil {
		defer os.Remove(b.file.Name())
		b.err = errors.Join(b.err, b.file.Sync(), b.file.Close())
	}
	if b.err != nil {
		return nil, b.err
	}
	return publishBlob(b.root, b.file.Name(), "bodies", "", fmt.Sprintf("%x", b.hash.Sum(nil)), b.bytes)
}

func publishBlob(root, stage, group, suffix, digest string, size int64) (*Ref, error) {
	path := blobPath(group, suffix, digest)
	dest := filepath.Join(root, path)
	if err := os.Link(stage, dest); err != nil {
		if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		h, n, err := hashFile(dest)
		if err != nil || h != digest || n != size {
			return nil, errors.New("existing record blob differs")
		}
	} else if err := syncDir(filepath.Dir(dest)); err != nil {
		return nil, err
	}
	return &Ref{Path: path, Bytes: size, SHA256: digest}, nil
}

func blobPath(group, suffix, digest string) string {
	return Directory + "/" + group + "/" + digest + suffix
}

func hashReader(r io.Reader) (string, int64, error) {
	h := sha256.New()
	n, err := io.Copy(h, r)
	return fmt.Sprintf("%x", h.Sum(nil)), n, err
}

func hashFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	return hashReader(f)
}

func syncDir(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

func scanLines(r io.Reader, handle func([]byte) error) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 32<<10), 1<<20)
	sc.Split(func(data []byte, eof bool) (int, []byte, error) {
		for i, b := range data {
			if b == '\n' {
				return i + 1, data[:i], nil
			}
		}
		if eof && len(data) > 0 {
			return 0, nil, io.ErrUnexpectedEOF
		}
		return 0, nil, nil
	})
	for sc.Scan() {
		if err := handle(sc.Bytes()); err != nil {
			return err
		}
	}
	return sc.Err()
}

func flock(f *os.File) error { return syscall.Flock(int(f.Fd()), syscall.LOCK_EX) }

// ID distinguishes producer restarts, including reused connection ordinals.
func (p *Producer) ID() string {
	return filepath.Base(p.file.Name())
}
