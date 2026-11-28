package preview

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"automagik.si/lmark/internal/jail"
	"automagik.si/lmark/internal/runner"
)

type attempt struct {
	dir   string
	stage string
	jail  jail.Jail
	state result
}

func (a *attempt) log(name string) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(a.stage, name+".log"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err == nil {
		a.state.Logs = append(a.state.Logs, logPath(name))
	}
	return f, err
}

func jailedCmd(ctx context.Context, j jail.Jail, argv ...string) *exec.Cmd {
	a := j.Argv(argv)
	cmd := exec.CommandContext(ctx, a[0], a[1:]...)
	cmd.WaitDelay = time.Second
	return cmd
}

func (a *attempt) unpack(ctx context.Context) error {
	archive, err := os.Open(filepath.Join(a.dir, "artifacts/workspace-final.tar.zst"))
	if err != nil {
		return err
	}
	defer archive.Close()
	cmd := jailedCmd(ctx, a.jail, "tar", "--zstd", "-xf", "-", "--no-same-owner", "--no-same-permissions", "--no-overwrite-dir")
	cmd.Stdin = archive
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("unpack workspace in preview jail: %w", err)
	}
	return nil
}

func (a *attempt) command(ctx context.Context, name, script string, outcome *commandResult, privateNet bool) error {
	log, err := a.log(name)
	if err != nil {
		return err
	}
	j := a.jail
	j.PrivateNetwork = privateNet
	cmd := jailedCmd(ctx, j, "/bin/bash", "-c", script)
	cmd.Stdout, cmd.Stderr = log, log
	start := time.Now()
	err = cmd.Run()
	secs := time.Since(start).Seconds()
	outcome.Seconds = &secs
	if cmd.ProcessState != nil && cmd.ProcessState.Exited() {
		exit := cmd.ProcessState.ExitCode()
		outcome.Exit = &exit
	}
	if err := errors.Join(err, log.Close()); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

type runningSite struct {
	cancel context.CancelFunc
	done   chan struct{}
	tr     *http.Transport
	target *url.URL
}

func (a *attempt) startSite(ctx, lifetime context.Context, cfg config) (*runningSite, error) {
	log, err := a.log("serve")
	if err != nil {
		return nil, err
	}
	j := a.jail
	j.PrivateNetwork = true
	port := cfg.Port
	if port == 0 {
		port = firstPort
	}
	serveCtx, cancel := context.WithCancel(lifetime)
	cmd := jailedCmd(serveCtx, j, jail.LmarkIn, "preview-serve", strconv.Itoa(port), strconv.FormatBool(cfg.Port == 0), cfg.Serve)
	cmd.Stdout, cmd.Stderr = log, log
	start := time.Now()
	defer func() {
		secs := time.Since(start).Seconds()
		a.state.Serve.Seconds = &secs
		_, err := os.Stat(filepath.Join(j.Home(), startedName))
		a.state.Serve.Started = err == nil
	}()
	if err := cmd.Start(); err != nil {
		cancel()
		log.Close()
		return nil, err
	}
	log.Close()
	done := make(chan struct{})
	go func() {
		cmd.Wait()
		close(done)
	}()
	tr := transport(filepath.Join(j.Home(), bridgeName))
	target, _ := url.Parse(loopbackURL(port))
	s := &runningSite{cancel: cancel, done: done, tr: tr, target: target}
	status, err := waitEntry(ctx, loopbackURL(port)+cfg.Entry, tr, done)
	if err != nil {
		return s, err
	}
	a.state.Serve.Status = &status
	if status != http.StatusOK {
		return s, fmt.Errorf("entry returned HTTP %d, want 200", status)
	}
	return s, nil
}

func (s *runningSite) stop() {
	s.cancel()
	s.tr.CloseIdleConnections()
	<-s.done
}

func (a *attempt) prepare(ctx, lifetime context.Context) (cfg config, site *runningSite, err error) {
	if err := a.jail.Create(); err != nil {
		return cfg, nil, err
	}
	if err := a.unpack(ctx); err != nil {
		return cfg, nil, err
	}
	cfg, a.state.Config, err = readConfig(a.jail.Work())
	if err != nil {
		return cfg, nil, err
	}
	if err := a.command(ctx, "install", cfg.Install, &a.state.Install, false); err != nil {
		return cfg, nil, err
	}
	if err := a.command(ctx, "build", cfg.Build, &a.state.Build, true); err != nil {
		return cfg, nil, err
	}
	site, err = a.startSite(ctx, lifetime, cfg)
	return cfg, site, err
}

func announce(c net.Conn, state result, err error) error {
	notice := startup{Result: state}
	if err != nil {
		notice.Error = err.Error()
	}
	c.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return json.NewEncoder(c).Encode(notice)
}

func serveHTTP(l net.Listener, handler http.Handler, exited chan<- error) *http.Server {
	s := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 90 * time.Second}
	go func() { exited <- s.Serve(l) }()
	return s
}

// Worker runs inside the long-lived Herdr terminal. It reports once to the CLI and
// keeps the private listeners, access log and jailed server together until shutdown.
func Worker(ctx context.Context, runID, dir, jails, addr, control string) (err error) {
	defer os.RemoveAll(control)
	ready, err := net.DialTimeout("unix", filepath.Join(control, "ready.sock"), 5*time.Second)
	if err != nil {
		return err
	}
	defer ready.Close()
	a := attempt{dir: dir, state: result{
		Run: runID, Terminal: os.Getenv("HC_TERMINAL_ID"), Config: configCheck{MissingKeys: []string{}},
		Logs: []string{}, SessionReason: "preview did not reach session export",
	}}
	if a.state.Terminal == "" {
		err := errors.New("preview worker requires a Herdr terminal")
		return errors.Join(err, announce(ready, a.state, err))
	}
	nullAgent, err := runInfo(dir, runID)
	if err != nil {
		return errors.Join(err, announce(ready, a.state, err))
	}
	if nullAgent {
		a.state.SessionReason = "null agent has no omp session"
	}

	toolchain := jail.DefaultToolchain()
	if st, err := runner.LoadState(dir); err == nil {
		pinned := st.Toolchain
		pinned.Lmark = toolchain.Lmark
		toolchain = pinned
	}
	if err := os.MkdirAll(jails, 0o700); err != nil {
		return errors.Join(err, announce(ready, a.state, err))
	}
	root, err := os.MkdirTemp(jails, "preview-")
	if err != nil {
		return errors.Join(err, announce(ready, a.state, err))
	}
	defer func() {
		if root != "" {
			err = errors.Join(err, os.RemoveAll(root))
		}
	}()
	a.jail = jail.Jail{Root: root, Toolchain: toolchain, NewSession: true, PrivateNetwork: true}
	a.stage, err = makeStage(dir)
	if err != nil {
		return errors.Join(err, announce(ready, a.state, err))
	}
	startupCtx, cancel := context.WithTimeout(ctx, startLimit)
	defer cancel()
	cfg, site, startErr := a.prepare(startupCtx, ctx)
	if site != nil {
		defer site.stop()
	}
	if startErr == nil && !a.state.gate().Passed {
		startErr = errors.New("serve command did not start")
	}
	if startErr != nil {
		if site != nil {
			site.stop()
		}
		return a.fail(ready, startErr)
	}

	stop, err := listenUnix(filepath.Join(control, "stop.sock"))
	if err != nil {
		site.stop()
		return a.fail(ready, err)
	}
	defer stop.Close()
	address, err := privateAddress(addr)
	if err != nil {
		site.stop()
		return a.fail(ready, err)
	}
	siteListener, err := listen(address, firstPort, lastPort)
	if err != nil {
		site.stop()
		return a.fail(ready, err)
	}
	defer siteListener.Close()
	siteURL := "http://" + siteListener.Addr().String() + cfg.Entry
	a.state.SiteURL = &siteURL

	page, exportErr := exportSession(startupCtx, dir, control, toolchain.Omp, nullAgent)
	var sessionListener net.Listener
	if exportErr == nil {
		sessionListener, exportErr = listen(address, firstPort, lastPort)
	}
	if exportErr != nil {
		a.state.SessionReason = exportErr.Error()
	} else {
		defer sessionListener.Close()
		u := "http://" + sessionListener.Addr().String() + "/session.html"
		a.state.SessionURL, a.state.SessionReason = &u, ""
	}
	select {
	case <-site.done:
		return a.fail(ready, errors.New("serve exited during preview startup"))
	default:
	}

	f, err := a.log("access")
	if err != nil {
		site.stop()
		return a.fail(ready, err)
	}
	defer f.Close()
	if err := publish(dir, a.stage, a.state, true); err != nil {
		return errors.Join(err, announce(ready, a.state, err))
	}
	access := accessLog{file: f, onOpen: func(ts string) error {
		state := a.state
		state.FirstOwnerOpen = &ts
		return writeState(dir, state)
	}}
	serverExit := make(chan error, 2)
	app := serveHTTP(siteListener, siteHandler(site.target, site.tr, &access), serverExit)
	var sessionServer *http.Server
	if sessionListener != nil {
		sessionServer = serveHTTP(sessionListener, sessionHandler(page), serverExit)
		defer sessionServer.Close()
	}
	defer app.Close()
	stopRequest := make(chan net.Conn)
	go func() {
		c, err := stop.Accept()
		if err == nil {
			select {
			case stopRequest <- c:
			case <-ctx.Done():
				c.Close()
			}
		}
	}()

	var stopConn net.Conn
	err = announce(ready, a.state, nil)
	ready.Close()
	cancel()
	if err == nil {
		select {
		case <-ctx.Done():
		case <-site.done:
		case stopConn = <-stopRequest:
		case err = <-serverExit:
		}
	}
	// Stop handlers before hashing logs. The log mutex also closes out any handler
	// still unwinding after Server.Close.
	app.Close()
	if sessionServer != nil {
		sessionServer.Close()
	}
	first, closeErr := access.close()
	a.state.FirstOwnerOpen = first
	site.stop()
	finalErr := errors.Join(closeErr, sealLogs(dir, a.state), publish(dir, "", a.state, false))
	cleanupErr := os.RemoveAll(root)
	root = ""
	err = errors.Join(err, finalErr, cleanupErr)
	if stopConn != nil {
		defer stopConn.Close()
		stopConn.SetWriteDeadline(time.Now().Add(time.Second))
		if err != nil {
			io.WriteString(stopConn, err.Error())
		}
	}
	return err
}

func (a *attempt) fail(ready net.Conn, cause error) error {
	a.state.Error = cause.Error()
	a.state.SiteURL, a.state.SessionURL = nil, nil
	if a.state.SessionReason == "" {
		a.state.SessionReason = "preview failed during startup"
	}
	for _, p := range a.state.Logs {
		err := os.Chmod(filepath.Join(a.stage, filepath.Base(p)), 0o444)
		if err != nil {
			return errors.Join(err, announce(ready, a.state, err))
		}
	}
	if err := os.Chmod(a.stage, 0o555); err != nil {
		return errors.Join(err, announce(ready, a.state, err))
	}
	if err := publish(a.dir, a.stage, a.state, false); err != nil {
		return errors.Join(err, announce(ready, a.state, err))
	}
	return announce(ready, a.state, nil)
}
