package gate

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"automagik.si/lmark/internal/app"
	"automagik.si/lmark/internal/jail"
)

func (v *verification) view(ctx context.Context, site, copy string, port int, entry string, size viewport, want, forbid []string) {
	name := fmt.Sprintf("%s.%d", copy, size.w)
	failSetup := func(reason string) {
		v.check(name+".http", "unverified", nil, 200, reason, "metadata.json")
		v.mergeNetwork(networkSummary{Gap: 1})
	}
	j, err := v.newJail(name, true)
	if err != nil {
		failSetup("could not prepare fresh browser sandbox")
		return
	}
	defer os.RemoveAll(j.Root)
	openedSite, err := unixSocket(site)
	if err != nil {
		failSetup("serve-only bridge unavailable")
		return
	}
	defer openedSite.Close()
	log, err := v.log(name + ".cdp.network.log")
	if err != nil {
		failSetup("browser network log unavailable")
		return
	}
	defer log.Close()
	var output io.Writer = io.Discard
	if copy == "public" {
		diagnostics, err := v.log(name + ".browser.log")
		if err != nil {
			failSetup("browser diagnostics unavailable")
			return
		}
		defer diagnostics.Close()
		output = diagnostics
	}
	socket := filepath.Join(v.root, name+".sock")
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: socket, Net: "unix"})
	if err != nil {
		failSetup("could not open private CDP pipe bridge")
		return
	}
	defer l.Close()

	boot, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	p, err := v.start(boot, j, name+".browser", output, []string{jail.LmarkIn, "gate-worker", "browser", v.chrome, strconv.Itoa(port)},
		[]string{"--ro-bind-fd", "5", browserSite, "--ro-bind", socket, browserCDP}, openedSite)
	if err != nil {
		failSetup("offline browser sandbox could not start")
		return
	}
	defer func() {
		p.stop()
		v.tracePhase(p, name+".browser", socketPolicy{tcp: []int{port}, unix: []string{browserSite, browserCDP}, browser: true})
	}()

	deadline, _ := boot.Deadline()
	l.SetDeadline(deadline)
	conn, err := acceptBrowser(l, p.done)
	if err != nil {
		failSetup("Chromium did not open the isolated CDP bridge")
		return
	}
	defer conn.Close()

	o := newObserver(app.LoopbackURL(port), name, log)
	o.audit = v.Audit
	if v.inspection != nil && v.inspection.offline {
		o.resources = map[requestKey]struct{}{}
	}
	if v.transfer != nil {
		o.transfer = newTransferLedger()
	}
	c := openCDP(conn, o.event)
	worker, stop := context.WithCancel(ctx)
	defer stop()
	go o.configure(worker, c)
	complete, detachedDuringProbe := false, false
	defer func() {
		final, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		select {
		case <-c.closed:
			o.mu.Lock()
			o.network.Gap++
			o.mu.Unlock()
		default:
		}
		c.call(final, "", "Browser.close", nil, nil)
		conn.Close()
		<-c.closed
		if complete {
			o.mu.Lock()
			shutdownDetach := o.detached[o.main]
			if shutdownDetach && !detachedDuringProbe {
				delete(o.detached, o.main)
			}
			o.mu.Unlock()
			v.console(name, o, true)
		}
		o.mu.Lock()
		defer o.mu.Unlock()
		if o.cdpErr != nil {
			v.metadata(name+"_observer_error", o.cdpErr.Error())
		}
		if o.cdpErr != nil || o.pending != 0 {
			o.network.Gap++
		}
		v.mergeNetwork(o.network)
		v.metadata(name+"_chromium_network", o.network)
		v.metadata(name+"_observed_target_types", maps.Clone(o.activeTypes))
	}()
	var target struct {
		ID string `json:"targetId"`
	}
	if err := c.call(boot, "", "Target.setAutoAttach", autoAttach(false), nil); err != nil {
		failSetup(err.Error())
		return
	}
	if err := c.call(boot, "", "Target.createTarget", map[string]string{"url": "about:blank"}, &target); err != nil {
		failSetup(err.Error())
		return
	}
	session, err := o.awaitTarget(boot, c, target.ID)
	if err != nil {
		failSetup(err.Error())
		return
	}
	o.mu.Lock()
	o.main = session
	o.mu.Unlock()
	if v.inspection != nil {
		if err := initializeBrowserInspection(boot, c, session); err != nil {
			failSetup("could not enable isolated browser measurements")
			return
		}
	}
	if err := c.call(boot, session, "Emulation.setDeviceMetricsOverride", map[string]any{
		"width": size.w, "height": size.h, "deviceScaleFactor": 1, "mobile": false,
	}, nil); err != nil {
		failSetup(err.Error())
		return
	}

	started := time.Now()
	if o.transfer != nil {
		o.mu.Lock()
		o.transfer.started = started
		o.transfer.main = session
		o.mu.Unlock()
	}
	load, endLoad := context.WithTimeout(ctx, startLimit)
	defer endLoad()
	var nav navigation
	err = c.call(load, session, "Page.navigate", map[string]string{"url": o.origin + entry}, &nav)
	if err != nil || nav.Error != "" || nav.Loader == "" {
		if err != nil {
			failSetup(err.Error())
		} else {
			v.check(name+".http", "fail", nil, 200, "Chromium did not navigate to the entry document", "metadata.json")
		}
		v.console(name, o, false)
		return
	}
	at, code, err := o.entry(load, c, nav)
	if err != nil {
		status := "fail"
		if !strings.Contains(err.Error(), "within 120 seconds") {
			status = "unverified"
		}
		v.check(name+".http", status, code, 200, err.Error(), "metadata.json")
		v.console(name, o, false)
		return
	}
	v.metadata(name+"_navigation", map[string]any{"started_utc": started.UTC(), "committed_utc": at.UTC(),
		"commit_seconds": at.Sub(started).Seconds(), "status": code})
	v.result(name+".http", code == 200, code, 200, "Chromium entry document status", "metadata.json")
	if v.transfer != nil {
		v.transfer.HTTPStatus = code
	}
	if code != 200 {
		v.console(name, o, false)
		return
	}
	if v.transfer != nil {
		v.measureTransfer(ctx, c, o, nav, name, size, want)
		return
	}
	if v.inspection != nil {
		browser := &Browser{Origin: o.origin, Entry: o.origin + entry, c: c, o: o, session: session, output: v.Output, name: name, site: site, target: target.ID, view: size}
		result := v.inspection.inspect(ctx, browser)
		v.inspection.result = &result
		o.mu.Lock()
		if o.detached[browser.session] || o.crashes != 0 {
			o.network.Gap++
		}
		o.mu.Unlock()
		return
	}
	if err := o.observe(ctx, c, at); err != nil {
		v.console(name, o, false)
		return
	}
	probe, endProbe := context.WithTimeout(ctx, 30*time.Second)
	defer endProbe()
	v.screenshot(probe, c, session, name, size)
	v.data(probe, c, session, name, want, forbid)
	if v.Audit {
		o.mu.Lock()
		request := o.responseID[nav]
		o.mu.Unlock()
		v.contentEvidence(probe, c, session, nav.Frame, request, copy, name, entry)
	}
	o.mu.Lock()
	detachedDuringProbe = o.detached[o.main]
	o.mu.Unlock()
	complete = true
}

func acceptBrowser(l *net.UnixListener, done <-chan struct{}) (net.Conn, error) {
	cancel := make(chan struct{})
	defer close(cancel)
	go func() {
		select {
		case <-done:
			l.SetDeadline(time.Now())
		case <-cancel:
		}
	}()
	return l.AcceptUnix()
}

func (o *browserObserver) awaitTarget(ctx context.Context, c *cdp, id string) (string, error) {
	for {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-c.closed:
			return "", errors.New("Chromium closed before page observers were ready")
		case a := <-o.ready:
			if a.Target.ID != id {
				continue
			}
			o.mu.Lock()
			err := o.cdpErr
			o.mu.Unlock()
			return a.Session, err
		}
	}
}

func (v *verification) screenshot(ctx context.Context, c *cdp, session, name string, size viewport) {
	var shot struct {
		Data []byte `json:"data"`
	}
	err := c.call(ctx, session, "Page.captureScreenshot", map[string]any{"format": "png", "fromSurface": true, "captureBeyondViewport": false}, &shot)
	if err != nil {
		v.check(name+".pixels", "unverified", nil, 0.01, err.Error(), "metadata.json")
		return
	}
	counts, err := countPixels(shot.Data, size)
	if err != nil {
		v.check(name+".pixels", "unverified", nil, 0.01, err.Error(), "metadata.json")
		return
	}
	path := name + ".png"
	if err := os.WriteFile(filepath.Join(v.Output, path), shot.Data, 0o600); err != nil {
		v.check(name+".pixels", "unverified", nil, 0.01, "screenshot evidence could not be saved", "metadata.json")
		return
	}
	v.metadata(name+"_pixels", counts)
	v.result(name+".pixels", counts.passes(), counts.Fraction, 0.01, "fraction outside the most frequent 4-bit RGB bucket", path)
}

func (v *verification) data(ctx context.Context, c *cdp, session, name string, want, forbid []string) {
	texts, err := renderedText(ctx, c, session)
	if err != nil {
		v.check(name+".data", "unverified", nil, "one loaded-set label and zero other-set labels", err.Error(), "metadata.json")
		return
	}
	for i, text := range texts {
		texts[i] = normalizeText(text)
	}
	present := matchingLabels(texts, want)
	other := matchingLabels(texts, forbid)
	v.metadata(name+"_data", map[string]any{"loaded_set_match_sha256": labelDigests(present), "other_set_match_sha256": labelDigests(other)})
	v.result(name+".data", len(present) > 0 && len(other) == 0,
		fmt.Sprintf("%d loaded-set and %d other-set labels", len(present), len(other)),
		"at least one loaded-set label and zero other-set labels", "rendered entry DOM text and accessible names", "metadata.json")
}

func matchingLabels(text, labels []string) []string {
	var matched []string
	for _, label := range labels {
		for _, s := range text {
			if strings.Contains(s, label) {
				matched = append(matched, label)
				break
			}
		}
	}
	return matched
}

func (v *verification) console(name string, o *browserObserver, complete bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	errors := o.errors + o.exceptions + o.crashes
	v.metadata(name+"_console", map[string]int{"errors": o.errors, "exceptions": o.exceptions, "crashes": o.crashes, "warnings": o.warnings})
	switch {
	case errors > 0:
		v.result(name+".console", false, errors, 0, "Chromium logged an error, uncaught exception or crash", "metadata.json")
	case !complete || o.cdpErr != nil || o.pending != 0 || o.detached[o.main]:
		v.check(name+".console", "unverified", errors, 0, "Chromium observers did not cover the full window", "metadata.json")
	default:
		v.result(name+".console", true, errors, 0, "Chromium observers covered navigation, 60 seconds and data checks", "metadata.json")
	}
}
