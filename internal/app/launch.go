package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"automagik.si/lmark/internal/jail"
)

func SocketTransport(socket string) *http.Transport {
	dialer := net.Dialer{Timeout: time.Second}
	return &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", socket)
		},
	}
}

func WaitEntry(ctx context.Context, entry string, tr *http.Transport, done <-chan struct{}) (int, error) {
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

const BridgeName = "preview.sock"
const StartedName = ".preview-serve-started"

func LoopbackURL(port int) string { return "http://" + LoopbackAddr(port) }

func LoopbackAddr(port int) string {
	return net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
}

// ServeJailed runs inside the preview network namespace. The Unix listener forwards bytes
// to its loopback. The host HTTP proxy and its readiness client both use this connection.
func ServeJailed(port int, setPort bool, script string) error {
	l, err := net.Listen("unix", filepath.Join(jail.HomeIn, BridgeName))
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
	if err := os.WriteFile(filepath.Join(jail.HomeIn, StartedName), nil, 0o600); err != nil {
		cmd.Process.Kill()
		cmd.Wait()
		return err
	}

	go Relay(l, func() (net.Conn, error) {
		return net.DialTimeout("tcp4", LoopbackAddr(port), time.Second)
	})
	return cmd.Wait()
}

// Relay forwards each accepted stream to a fixed endpoint.
func Relay(l net.Listener, dial func() (net.Conn, error)) error {
	for {
		c, err := l.Accept()
		if err != nil {
			return err
		}
		go func() {
			defer c.Close()
			upstream, err := dial()
			if err != nil {
				return
			}
			defer upstream.Close()
			sent := make(chan struct{})
			go func() {
				defer close(sent)
				io.Copy(upstream, c)
				if s, ok := upstream.(interface{ CloseWrite() error }); ok {
					s.CloseWrite()
				}
			}()
			io.Copy(c, upstream)
			if s, ok := c.(interface{ CloseWrite() error }); ok {
				s.CloseWrite()
			}
			<-sent
		}()
	}
}

// Unpack extracts an archive inside the caller's fresh jail.
func Unpack(ctx context.Context, j jail.Jail, archive io.Reader) error {
	cmd := Command(ctx, j, "tar", "--zstd", "-xf", "-", "--no-same-owner", "--no-same-permissions", "--no-overwrite-dir")
	cmd.Stdin = archive
	return cmd.Run()
}

func Command(ctx context.Context, j jail.Jail, argv ...string) *exec.Cmd {
	a := j.Argv(argv)
	cmd := exec.CommandContext(ctx, a[0], a[1:]...)
	cmd.WaitDelay = time.Second
	return cmd
}
