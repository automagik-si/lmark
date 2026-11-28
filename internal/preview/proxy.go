package preview

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"automagik.si/lmark/internal/jail"
	"automagik.si/lmark/internal/runner"
)

const firstPort, lastPort = 18100, 18199

// listen keeps the bound socket so another process cannot take the selected port.
func listen(addr netip.Addr, first, last int) (net.Listener, error) {
	for port := first; port <= last; port++ {
		l, err := net.Listen("tcp", net.JoinHostPort(addr.String(), strconv.Itoa(port)))
		if err == nil {
			return l, nil
		}
		if !errors.Is(err, syscall.EADDRINUSE) {
			return nil, err
		}
	}
	return nil, fmt.Errorf("no free ports in %d–%d on %s", first, last, addr)
}

func transport(socket string) *http.Transport {
	dialer := net.Dialer{Timeout: time.Second}
	return &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", socket)
		},
	}
}

func waitEntry(ctx context.Context, entry string, tr *http.Transport, done <-chan struct{}) (int, error) {
	client := http.Client{
		Transport: tr,
		Timeout:   time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return 0, fmt.Errorf("entry readiness: %w", ctx.Err())
		case <-done:
			return 0, errors.New("serve exited before entry answered")
		case <-timer.C:
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, entry, nil)
			if err != nil {
				return 0, err
			}
			resp, err := client.Do(req)
			if err == nil {
				resp.Body.Close()
				return resp.StatusCode, nil
			}
			timer.Reset(150 * time.Millisecond)
		}
	}
}

const bridgeName = "preview.sock"
const startedName = ".preview-serve-started"

func loopbackURL(port int) string { return "http://" + loopbackAddr(port) }

func loopbackAddr(port int) string {
	return net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
}

// ServeJailed runs inside the preview network namespace. The Unix listener forwards bytes
// to its loopback. The host HTTP proxy and its readiness client both use this connection.
func ServeJailed(port int, setPort bool, script string) error {
	l, err := net.Listen("unix", filepath.Join(jail.HomeIn, bridgeName))
	if err != nil {
		return err
	}
	defer l.Close()

	cmd := exec.Command("/bin/bash", "-c", script)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if setPort {
		cmd.Env = append(os.Environ(), "PORT="+strconv.Itoa(port))
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(jail.HomeIn, startedName), nil, 0o600); err != nil {
		cmd.Process.Kill()
		cmd.Wait()
		return err
	}

	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go forward(c.(*net.UnixConn), loopbackAddr(port))
		}
	}()
	return cmd.Wait()
}

func forward(client *net.UnixConn, addr string) {
	defer client.Close()
	upstream, err := net.DialTimeout("tcp4", addr, time.Second)
	if err != nil {
		return
	}
	defer upstream.Close()
	tcp := upstream.(*net.TCPConn)
	sent := make(chan struct{})
	go func() {
		defer close(sent)
		io.Copy(tcp, client)
		tcp.CloseWrite()
	}()
	io.Copy(client, tcp)
	client.CloseWrite()
	client.CloseRead()
	<-sent
}

type accessEvent struct {
	Time   string `json:"time"`
	Source string `json:"source"`
	Method string `json:"method"`
	Path   string `json:"path"`
	Status int    `json:"status"`
}

type accessLog struct {
	mu     sync.Mutex
	file   *os.File
	first  *string
	saved  bool
	onOpen func(string) error
}

func (a *accessLog) log(event accessEvent) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.file == nil {
		return nil
	}
	if err := json.NewEncoder(a.file).Encode(event); err != nil {
		return err
	}
	if a.first == nil {
		a.first = &event.Time
	}
	if !a.saved {
		err := a.onOpen(*a.first)
		a.saved = err == nil
		return err
	}
	return nil
}

func (a *accessLog) close() (*string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	err := a.file.Close()
	a.file = nil
	return a.first, err
}

type accessResponse struct {
	http.ResponseWriter
	event accessEvent
	log   *accessLog
}

func (w *accessResponse) record(status int) {
	if w.event.Status != 0 {
		return
	}
	w.event.Status = status
	if err := w.log.log(w.event); err != nil {
		fmt.Fprintln(os.Stderr, "preview access log:", err)
	}
}

func (w *accessResponse) WriteHeader(status int) {
	if status >= 200 || status == http.StatusSwitchingProtocols {
		w.record(status)
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *accessResponse) Write(p []byte) (int, error) {
	w.record(http.StatusOK)
	return w.ResponseWriter.Write(p)
}

func (w *accessResponse) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *accessResponse) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	c, b, err := http.NewResponseController(w.ResponseWriter).Hijack()
	if err == nil {
		w.record(http.StatusSwitchingProtocols)
	}
	return c, b, err
}

func siteHandler(target *url.URL, tr *http.Transport, log *accessLog) http.Handler {
	p := &httputil.ReverseProxy{
		Rewrite: func(req *httputil.ProxyRequest) {
			req.SetURL(target)
			req.SetXForwarded()
		},
		Transport: tr,
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		res := &accessResponse{ResponseWriter: w, log: log, event: accessEvent{
			Time: runner.ISO(time.Now()), Source: r.RemoteAddr, Method: r.Method, Path: r.URL.EscapedPath(),
		}}
		p.ServeHTTP(res, r)
		res.record(http.StatusOK)
	})
}

func sessionHandler(page []byte) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /session.html", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Write(page)
	})
	return mux
}
