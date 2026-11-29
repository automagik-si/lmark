package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"syscall"
	"time"

	"automagik.si/lmark/internal/record"
	"automagik.si/lmark/internal/telemetry"
)

const (
	relayVersion  = "go-1"
	bufSize       = 64 << 10
	pumpGrace     = 3 * time.Second // a pump still running this long after its stdin closed is killed
	shutdownGrace = 3 * time.Second // time open connections get to log their close on shutdown
	dialTimeout   = 10 * time.Second
)

// pumpScript runs inside the container: connect to the server, copy stdin -> socket and socket -> stdout,
// unbuffered. It is the PUMP string of gpu-workbench/inkling-relay.py, byte for byte; %d is the target port.
const pumpScript = `
import os, socket, sys, threading
s = socket.create_connection(("127.0.0.1", %d))
s.setsockopt(socket.IPPROTO_TCP, socket.TCP_NODELAY, 1)
def up():
    try:
        while True:
            b = os.read(0, 65536)
            if not b:
                break
            s.sendall(b)
    except OSError:
        pass
    try:
        s.shutdown(socket.SHUT_WR)
    except OSError:
        pass
t = threading.Thread(target=up, daemon=True)
t.start()
try:
    while True:
        b = s.recv(65536)
        if not b:
            break
        os.write(1, b)
except OSError:
    pass
os._exit(0)
`

func incusArgv(target, project string, port int) []string {
	return []string{"incus", "exec", "-T", target, "--project", project, "--",
		"python3", "-u", "-c", fmt.Sprintf(pumpScript, port)}
}

// How a connection ended first -> the side that ended it. A connection that closes with a response in flight is a
// drop when the server side, the pump or the relay ended it, and an abort when the client did.
var sideOf = map[string]string{
	"up-eof": "client", "client-error": "client",
	"down-eof": "server", "server-error": "server", "pump-failed": "server",
	"relay-shutdown": "relay",
}

// Relay accepts connections on 127.0.0.1 and pumps each one through its own upstream (an incus exec pump, or a
// TCP connection with --upstream-tcp).
type Relay struct {
	capture        *capture
	captureSession string
	cfg            config
	ln             *net.TCPListener
	port           int
	log            *eventLog
	stats          *telemetry.RelayStatsWriter
	pid            int
	pumpArgv       []string
	target         string // as logged in relay_start

	mu     sync.Mutex
	active map[int]*conn
	total  int

	wg       sync.WaitGroup // one per accepted connection; Add only from the accept loop
	stopOnce sync.Once
	stopCh   chan struct{}
}

// newRelay binds the listener first, so a second instance on a busy port fails before it touches the stats
// file, then opens the log and stats and logs relay_start.
func newRelay(cfg config, warn io.Writer) (*Relay, error) {
	if warn == nil {
		warn = io.Discard
	}
	ln, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: cfg.listenPort})
	if err != nil {
		return nil, err
	}
	r := &Relay{cfg: cfg, ln: ln, port: ln.Addr().(*net.TCPAddr).Port, pid: os.Getpid(),
		active: map[int]*conn{}, stopCh: make(chan struct{})}
	if cfg.recordRoot != "" {
		if err := record.Init(cfg.recordRoot); err != nil {
			ln.Close()
			return nil, err
		}
		producer, err := record.StartProducer(cfg.recordRoot, "relay", time.Now())
		if err != nil {
			ln.Close()
			return nil, err
		}
		r.capture = &capture{root: cfg.recordRoot, id: cfg.recordRun, events: producer}
		r.captureSession = producer.ID()
	}
	r.pumpArgv = cfg.pumpArgv
	if r.pumpArgv == nil {
		r.pumpArgv = incusArgv(cfg.incusTarget, cfg.incusProject, cfg.targetPort)
	}
	r.target = cfg.upstreamTCP
	if cfg.nullAgent {
		r.target = "local null-agent health response"
	} else if r.target == "" {
		r.target = fmt.Sprintf("incus:%s:%d", cfg.incusTarget, cfg.targetPort)
	}
	r.log, err = openEventLog(cfg.logPath, cfg.observe, warn)
	if err != nil {
		fmt.Fprintf(warn, "lmark-relay: log %s disabled: %v\n", cfg.logPath, err)
		r.log = nil
	}
	if cfg.statsPath != "" {
		err := os.MkdirAll(filepath.Dir(cfg.statsPath), 0o755)
		if err == nil {
			r.stats, err = telemetry.OpenRelayStats(cfg.statsPath, r.pid, uint64(time.Now().UnixMilli()))
		}
		if err != nil {
			fmt.Fprintf(warn, "lmark-relay: stats %s disabled: %v\n", cfg.statsPath, err)
			r.stats = nil
		}
	}
	var prev *prevInfo
	if p := r.stats.Previous(); p != nil && p.PID != 0 && p.PID != uint64(r.pid) {
		_, statErr := os.Stat("/proc/" + strconv.FormatUint(p.PID, 10))
		prev = &prevInfo{PID: p.PID, Alive: statErr == nil, ConnsActive: p.ConnsActive, DropsTotal: p.DropsTotal,
			ReqsTotal: p.ReqsTotal, LastDownMS: p.LastDownMS}
	}
	r.stats.Set(telemetry.StatUpdatedMS, uint64(time.Now().UnixMilli()))
	r.log.emit("relay_start", startEv{PID: r.pid, Version: relayVersion, Listen: r.port, Target: r.target, AuditModels: cfg.auditModels,
		Prev: prev})
	return r, nil
}

// Stop asks Run to shut down. Safe to call more than once and from any goroutine.
func (r *Relay) Stop() { r.stopOnce.Do(func() { close(r.stopCh) }) }

// Run serves until Stop, then shuts down: log relay_stopping, stop accepting, end every open connection (a
// response in flight is logged as a relay-side drop), give them shutdownGrace to log their close, log relay_stop.
func (r *Relay) Run() {
	acceptDone := make(chan struct{})
	go func() {
		defer close(acceptDone)
		r.acceptLoop()
	}()
	<-r.stopCh

	r.mu.Lock()
	n := len(r.active)
	r.mu.Unlock()
	r.log.emit("relay_stopping", activeEv{Active: n})
	_ = r.ln.Close()
	<-acceptDone // no wg.Add after this

	r.mu.Lock()
	conns := make([]*conn, 0, len(r.active))
	for _, c := range r.active {
		conns = append(conns, c)
	}
	r.mu.Unlock()
	for _, c := range conns {
		c.kill()
	}
	drained := make(chan struct{})
	go func() {
		r.wg.Wait()
		close(drained)
	}()
	timer := time.NewTimer(shutdownGrace)
	allDone := false
	select {
	case <-drained:
		allDone = true
	case <-timer.C:
	}
	timer.Stop()

	r.mu.Lock()
	n = len(r.active)
	r.mu.Unlock()
	r.log.emit("relay_stop", activeEv{Active: n})
	if r.capture != nil {
		if err := r.capture.events.Close(time.Now(), n); err != nil {
			fmt.Fprintln(os.Stderr, "lmark-relay: capture close could not be persisted")
		}
	}
	r.log.Close() // later events from stragglers are dropped
	if allDone {
		_ = r.stats.Close() // with a straggler still running the mapping stays; the process is about to exit
	}
}

func (r *Relay) acceptLoop() {
	var backoff time.Duration
	for {
		nc, err := r.ln.AcceptTCP()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			// Out of file descriptors and the like: wait a little and keep serving.
			backoff = min(max(2*backoff, 5*time.Millisecond), time.Second)
			select {
			case <-time.After(backoff):
			case <-r.stopCh:
				return
			}
			continue
		}
		backoff = 0
		peer := 0
		if a, ok := nc.RemoteAddr().(*net.TCPAddr); ok {
			peer = a.Port
		}
		r.mu.Lock()
		r.total++
		c := &conn{r: r, id: r.total, peer: peer, opened: time.Now(), client: nc}
		c.track = newTracker(c.id, r.log, r.stats)
		c.track.auditModels = r.cfg.auditModels
		c.track.capture, c.track.captureSession = r.capture, r.captureSession
		r.active[c.id] = c
		active := len(r.active)
		r.stats.Add(telemetry.StatConnsTotal, 1)
		r.stats.Set(telemetry.StatConnsActive, uint64(active))
		r.wg.Add(1)
		r.mu.Unlock()
		r.log.emit("open", openEv{C: c.id, Peer: peer, Active: active})
		go c.serve()
	}
}

func (r *Relay) openUpstream() (upstream, error) {
	if r.cfg.upstreamTCP != "" {
		nc, err := net.DialTimeout("tcp", r.cfg.upstreamTCP, dialTimeout)
		if err != nil {
			return nil, err
		}
		tc := nc.(*net.TCPConn)
		_ = tc.SetNoDelay(true)
		return &tcpUpstream{c: tc}, nil
	}
	return startPump(r.pumpArgv)
}

// count records n bytes relayed in direction d (dirReq = client -> engine).
func (r *Relay) count(d dir, n int, now time.Time) {
	ms := uint64(now.UnixMilli())
	if d == dirReq {
		r.stats.Add(telemetry.StatBytesUp, uint64(n))
		r.stats.Set(telemetry.StatLastUpMS, ms)
	} else {
		r.stats.Add(telemetry.StatBytesDown, uint64(n))
		r.stats.Set(telemetry.StatLastDownMS, ms)
	}
	r.stats.Set(telemetry.StatUpdatedMS, ms)
}

// finish logs the close of c and, when a response was still in flight, its drop or abort.
func (r *Relay) finish(c *conn, rc *int) {
	r.mu.Lock()
	delete(r.active, c.id)
	active := len(r.active)
	r.stats.Set(telemetry.StatConnsActive, uint64(active))
	r.mu.Unlock()

	c.mu.Lock()
	how := c.firstEnd
	if c.track.capture != nil {
		if how == "" {
			how = "unknown"
		}
		attempts := make([]int, 0, len(c.track.captured))
		for attempt := range c.track.captured {
			attempts = append(attempts, attempt)
		}
		sort.Ints(attempts)
		for _, attempt := range attempts {
			c.track.captureTerminal(c.track.captured[attempt], epochOf(time.Now()), how)
		}
	}
	var rec *reqRecord
	if p := c.track.inFlight(); p != nil {
		x := p.record()
		rec = &x
	}
	var unparsed []string
	if len(c.track.unparsed) > 0 {
		unparsed = append(unparsed, c.track.unparsed...)
	}
	reqs := c.track.reqs
	c.mu.Unlock()

	if how == "" {
		how = "unknown"
	}
	side, ok := sideOf[how]
	if !ok {
		side = "relay"
	}
	now := time.Now()
	r.log.emit("close", closeEv{C: c.id, How: how, Side: side, MidResponse: rec != nil, Reqs: reqs, Up: c.upBytes,
		Down: c.downBytes, DurS: secs3(now.Sub(c.opened).Seconds()), PumpRC: rc, Active: active,
		Unparsed: unparsed})
	if rec != nil {
		ev, slot := "drop", telemetry.StatDropsTotal
		if side == "client" {
			ev, slot = "abort", telemetry.StatAbortsTotal
		}
		r.stats.Add(slot, 1)
		r.log.emit(ev, dropEv{C: c.id, Side: side, How: how, PumpRC: rc, Req: rec})
	}
	r.stats.Set(telemetry.StatUpdatedMS, uint64(now.UnixMilli()))
}

// conn is one client connection. Goroutines: serve (opens the upstream, runs the down pump, tears down) and the
// up pump. Both pumps feed the tracker under mu; each counts its own bytes.
type conn struct {
	r      *Relay
	id     int
	peer   int
	opened time.Time
	client *net.TCPConn

	mu       sync.Mutex
	track    *tracker
	firstEnd string   // the first thing that ended the connection
	killed   bool     // the relay is shutting this connection down
	up       upstream // set once the upstream is open

	upBytes   int64 // up pump only; read after it ended
	downBytes int64 // serve goroutine only
}

func (c *conn) markEnd(how string) {
	c.mu.Lock()
	if c.firstEnd == "" {
		c.firstEnd = how
	}
	c.mu.Unlock()
}

func (c *conn) feed(d dir, b []byte, now time.Time) {
	c.mu.Lock()
	c.track.feed(d, b, epochOf(now))
	c.mu.Unlock()
}

// eof passes a clean end of stream to the framer. Not after a kill: an EOF the relay caused does not complete a
// body framed by the connection closing.
func (c *conn) eof(d dir, now time.Time) {
	c.mu.Lock()
	if !c.killed {
		c.track.eof(d, epochOf(now))
	}
	c.mu.Unlock()
}

// kill ends the connection for shutdown.
func (c *conn) kill() {
	c.mu.Lock()
	if c.firstEnd == "" {
		c.firstEnd = "relay-shutdown"
	}
	c.killed = true
	up := c.up
	c.mu.Unlock()
	_ = c.client.Close()
	if up != nil {
		up.Abort()
	}
}

func (c *conn) serve() {
	defer c.r.wg.Done()
	_ = c.client.SetNoDelay(true)
	if c.r.cfg.nullAgent {
		c.serveNull()
		c.r.finish(c, nil)
		return
	}
	up, err := c.r.openUpstream()
	if err != nil {
		c.markEnd("pump-failed")
		c.track.gap("upstream_connect_failed", time.Now())
		msg := err.Error()
		if len(msg) > 200 {
			msg = msg[:200]
		}
		c.r.log.emit("pump_error", pumpErrorEv{C: c.id, Err: msg})
		_ = c.client.Close()
		c.r.finish(c, nil)
		return
	}
	c.mu.Lock()
	c.up = up
	killed := c.killed
	c.mu.Unlock()
	if killed {
		up.Abort()
	}
	upDone := make(chan struct{})
	go func() {
		defer close(upDone)
		c.pumpUp(up)
	}()
	// The response side ending (server or pump closed) ends the connection. The client closing its side ends
	// only the request stream: the response may still be flowing, so the down direction is what we wait for.
	c.pumpDown(up)
	_ = c.client.Close() // ends the up pump if the client is still sending
	rc := up.Finish()
	<-upDone
	c.r.finish(c, rc)
}

func (c *conn) serveNull() {
	defer c.client.Close()
	_ = c.client.SetDeadline(time.Now().Add(dialTimeout))
	var input io.Reader = io.LimitReader(c.client, 8192)
	if c.track.capture != nil {
		input = io.TeeReader(input, captureReader{c})
	}
	req, err := http.ReadRequest(bufio.NewReader(input))
	if err != nil {
		return
	}
	status, body := "404 Not Found", ""
	if req.Method == http.MethodGet && req.URL.Path == "/v1/models" {
		status, body = "200 OK", `{"data":[{"id":"null"}]}`
	}
	response := fmt.Sprintf("HTTP/1.1 %s\r\nContent-Type: application/json\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", status, len(body), body)
	if c.track.capture != nil {
		if _, err := io.Copy(io.Discard, req.Body); err != nil {
			c.track.gap("request_body_unparsed", time.Now())
		}
		c.feed(dirResp, []byte(response), time.Now())
	}
	_, _ = io.WriteString(c.client, response)
	c.markEnd("null-health")
}

type captureReader struct{ c *conn }

func (r captureReader) Write(data []byte) (int, error) {
	r.c.feed(dirReq, data, time.Now())
	return len(data), nil
}

// pumpUp copies client -> upstream, chunk by chunk, then half-closes the upstream.
func (c *conn) pumpUp(up upstream) {
	buf := make([]byte, bufSize)
	for {
		n, err := c.client.Read(buf)
		now := time.Now()
		if n > 0 {
			c.upBytes += int64(n)
			c.r.count(dirReq, n, now)
			c.feed(dirReq, buf[:n], now)
			if _, werr := up.Write(buf[:n]); werr != nil {
				c.markEnd("server-error")
				break
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				c.markEnd("up-eof")
				c.eof(dirReq, now)
			} else {
				c.markEnd("client-error")
			}
			break
		}
	}
	up.CloseWrite()
}

// pumpDown copies upstream -> client, chunk by chunk, then half-closes the client.
func (c *conn) pumpDown(up upstream) {
	buf := make([]byte, bufSize)
	for {
		n, err := up.Read(buf)
		now := time.Now()
		if n > 0 {
			c.downBytes += int64(n)
			c.r.count(dirResp, n, now)
			c.feed(dirResp, buf[:n], now)
			if _, werr := c.client.Write(buf[:n]); werr != nil {
				c.markEnd("client-error")
				break
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				c.markEnd("down-eof")
				c.eof(dirResp, now)
			} else {
				c.markEnd("server-error")
			}
			break
		}
	}
	_ = c.client.CloseWrite()
}

// upstream is the engine side of one connection.
type upstream interface {
	io.Reader     // engine -> relay
	io.Writer     // relay -> engine
	CloseWrite()  // the client finished sending
	Abort()       // shutdown: end it now
	Finish() *int // after the down direction ended: release everything; the pump's exit status, or nil
}

type tcpUpstream struct{ c *net.TCPConn }

func (u *tcpUpstream) Read(p []byte) (int, error)  { return u.c.Read(p) }
func (u *tcpUpstream) Write(p []byte) (int, error) { return u.c.Write(p) }
func (u *tcpUpstream) CloseWrite()                 { _ = u.c.CloseWrite() }
func (u *tcpUpstream) Abort()                      { _ = u.c.Close() }
func (u *tcpUpstream) Finish() *int                { _ = u.c.Close(); return nil }

// procUpstream is a pump process (incus exec ... python3 -c PUMP) talking through its stdin and stdout. The
// relay's pipe ends are pollable, so closing them unblocks a pump goroutine; the child's ends are blocking.
type procUpstream struct {
	cmd      *exec.Cmd
	stdin    *os.File // our write end of the child's stdin
	stdout   *os.File // our read end of the child's stdout
	waitDone chan struct{}
	inOnce   sync.Once
}

func startPump(argv []string) (*procUpstream, error) {
	inR, inW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		inR.Close()
		inW.Close()
		return nil, err
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdin = inR
	cmd.Stdout = outW
	cmd.Stderr = nil // /dev/null, as the Python relay
	if err := cmd.Start(); err != nil {
		inR.Close()
		inW.Close()
		outR.Close()
		outW.Close()
		return nil, err
	}
	inR.Close()
	outW.Close()
	p := &procUpstream{cmd: cmd, stdin: inW, stdout: outR, waitDone: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		close(p.waitDone)
	}()
	return p, nil
}

func (p *procUpstream) Read(b []byte) (int, error)  { return p.stdout.Read(b) }
func (p *procUpstream) Write(b []byte) (int, error) { return p.stdin.Write(b) }
func (p *procUpstream) CloseWrite()                 { p.inOnce.Do(func() { _ = p.stdin.Close() }) }
func (p *procUpstream) Abort()                      { _ = p.cmd.Process.Kill() }

func (p *procUpstream) Finish() *int {
	p.CloseWrite()
	_ = p.stdout.Close() // a pump still writing gets EPIPE and exits
	timer := time.NewTimer(pumpGrace)
	select {
	case <-p.waitDone:
	case <-timer.C:
		_ = p.cmd.Process.Kill()
		<-p.waitDone
	}
	timer.Stop()
	rc := exitStatus(p.cmd.ProcessState)
	return &rc
}

// exitStatus is the exit code, or minus the signal number for a process killed by a signal (as Python reports
// returncode).
func exitStatus(ps *os.ProcessState) int {
	if ps == nil {
		return -1
	}
	if ws, ok := ps.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return -int(ws.Signal())
	}
	return ps.ExitCode()
}
