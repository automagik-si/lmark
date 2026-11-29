package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

// epoch is host epoch seconds. It marshals with 4 decimals; the zero value marshals as null (not measured).
type epoch float64

func epochOf(t time.Time) epoch { return epoch(float64(t.UnixNano()) / 1e9) }

func (e epoch) MarshalJSON() ([]byte, error) {
	if e == 0 {
		return []byte("null"), nil
	}
	return strconv.AppendFloat(nil, float64(e), 'f', 4, 64), nil
}

// secs3 is a duration in seconds, marshalled with 3 decimals.
type secs3 float64

func (s secs3) MarshalJSON() ([]byte, error) {
	return strconv.AppendFloat(nil, float64(s), 'f', 3, 64), nil
}

// eventLog appends one JSON line per event to the log file. emit only encodes the line and queues it; a single
// writer goroutine writes each line (or the lines already queued behind it) with one write call, so the byte path
// never waits on the disk, and waits at most one write call when the queue is full.
//
// The log can be moved aside while the relay runs: at most every recheck the writer checks that path still
// names the file it holds open, and reopens path when it does not, so the next lines start a new file there.
type eventLog struct {
	path    string
	f       *os.File
	observe func(line []byte) // tests: called with each line after it was written
	warn    io.Writer
	recheck time.Duration
	checked time.Time // writer goroutine only

	ch   chan []byte
	done chan struct{}

	mu     sync.RWMutex // guards closed and sends on ch
	closed bool

	warned bool // writer goroutine only
}

const logQueue = 4096

// logRecheck is how often the writer checks whether the log file was moved or removed.
var logRecheck = time.Second

// openEventLog opens path for appending (creating its directory). An empty path disables the file; with neither a
// file nor an observer the log is nil, and every method on a nil log is a no-op.
func openEventLog(path string, observe func([]byte), warn io.Writer) (*eventLog, error) {
	var f *os.File
	if path != "" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, err
		}
		var err error
		f, err = os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
		if err != nil {
			return nil, err
		}
	}
	if f == nil && observe == nil {
		return nil, nil
	}
	if warn == nil {
		warn = io.Discard
	}
	l := &eventLog{path: path, f: f, observe: observe, warn: warn, recheck: logRecheck, checked: time.Now(),
		ch: make(chan []byte, logQueue), done: make(chan struct{})}
	go l.run()
	return l, nil
}

// emit queues {"ev":ev,"t":now,<fields...>}. fields is a struct (its JSON fields follow "t" in order) or nil.
func (l *eventLog) emit(ev string, fields any) {
	if l == nil {
		return
	}
	line := encodeEvent(ev, time.Now(), fields)
	l.mu.RLock()
	defer l.mu.RUnlock()
	if l.closed {
		return
	}
	l.ch <- line
}

func encodeEvent(ev string, t time.Time, fields any) []byte {
	var b bytes.Buffer
	b.WriteString(`{"ev":"`)
	b.WriteString(ev)
	b.WriteString(`","t":`)
	ts, _ := epochOf(t).MarshalJSON()
	b.Write(ts)
	if fields != nil {
		var inner bytes.Buffer
		enc := json.NewEncoder(&inner)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(fields); err == nil {
			s := bytes.TrimSpace(inner.Bytes())
			if len(s) > 2 && s[0] == '{' {
				b.WriteByte(',')
				b.Write(s[1:])
				b.WriteByte('\n')
				return b.Bytes()
			}
		}
	}
	b.WriteString("}\n")
	return b.Bytes()
}

func (l *eventLog) run() {
	defer close(l.done)
	var batch []byte
	var lines [][]byte
	for line := range l.ch {
		batch = append(batch[:0], line...)
		lines = append(lines[:0], line)
	drain:
		for len(batch) < 64<<10 {
			select {
			case more, ok := <-l.ch:
				if !ok {
					break drain
				}
				batch = append(batch, more...)
				lines = append(lines, more)
			default:
				break drain
			}
		}
		if l.f != nil {
			l.reopenIfMoved()
			if _, err := l.f.Write(batch); err != nil && !l.warned {
				l.warned = true
				fmt.Fprintf(l.warn, "lmark-relay: log write failed (further failures not reported): %v\n", err)
			}
		}
		if l.observe != nil {
			for _, ln := range lines {
				l.observe(ln)
			}
		}
	}
}

// reopenIfMoved reopens path when it no longer names the open file (moved aside or removed). When that cannot be
// told, or the reopen fails, writing goes on to the file already open.
func (l *eventLog) reopenIfMoved() {
	if time.Since(l.checked) < l.recheck {
		return
	}
	l.checked = time.Now()
	cur, err := os.Stat(l.path)
	if err == nil {
		if open, err := l.f.Stat(); err != nil || os.SameFile(cur, open) {
			return
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err := os.MkdirAll(filepath.Dir(l.path), 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(l.path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return
	}
	_ = l.f.Close()
	l.f = f
}

// Close writes what is queued and closes the file. Events emitted after Close are dropped.
func (l *eventLog) Close() {
	if l == nil {
		return
	}
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return
	}
	l.closed = true
	close(l.ch)
	l.mu.Unlock()
	<-l.done
	if l.f != nil {
		_ = l.f.Close()
	}
}

// Event payloads. Field order is the order in the log line, after "ev" and "t".

type startEv struct {
	PID         int       `json:"pid"`
	Version     string    `json:"version"`
	Listen      int       `json:"listen"`
	Target      string    `json:"target"`
	AuditModels bool      `json:"audit_models,omitempty"`
	Prev        *prevInfo `json:"prev"`
}

type prevInfo struct {
	PID         uint64 `json:"pid"`
	Alive       bool   `json:"alive"`
	ConnsActive uint64 `json:"conns_active"`
	DropsTotal  uint64 `json:"drops_total"`
	ReqsTotal   uint64 `json:"reqs_total"`
	LastDownMS  uint64 `json:"last_down_ms"`
}

type openEv struct {
	C      int `json:"c"`
	Peer   int `json:"peer"`
	Active int `json:"active"`
}

type reqEv struct {
	C int `json:"c"`
	reqRecord
}

type closeEv struct {
	C           int      `json:"c"`
	How         string   `json:"how"`
	Side        string   `json:"side"`
	MidResponse bool     `json:"mid_response"`
	Reqs        int      `json:"reqs"`
	Up          int64    `json:"up"`
	Down        int64    `json:"down"`
	DurS        secs3    `json:"dur_s"`
	PumpRC      *int     `json:"pump_rc"`
	Active      int      `json:"active"`
	Unparsed    []string `json:"unparsed"`
}

type dropEv struct {
	C      int        `json:"c"`
	Side   string     `json:"side"`
	How    string     `json:"how"`
	PumpRC *int       `json:"pump_rc"`
	Req    *reqRecord `json:"req"`
}

type unparsedEv struct {
	C   int    `json:"c"`
	Dir string `json:"dir"`
	Why string `json:"why"`
}

type pumpErrorEv struct {
	C   int    `json:"c"`
	Err string `json:"err"`
}

type activeEv struct {
	Active int `json:"active"`
}
