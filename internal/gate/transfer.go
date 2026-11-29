package gate

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"time"

	"automagik.si/lmark/internal/taskmanifest"
)

const transferWindow = 5 * time.Second
const transferEventLimit = 250_000

type transferEvent struct {
	kind, session, request string
	url, frame, loader     string
	resource               string
	at                     time.Time
	timestamp              float64
	bytes                  int64
	redirect, ignored      bool
}

type transferLedger struct {
	started time.Time
	main    string
	targets map[string]transferTarget
	events  []transferEvent
	loads   map[loadKey]transferEvent
	changed chan struct{}
	gaps    int
}

type transferTarget struct{ Kind, URL string }

type loadKey struct{ session, frame, loader string }
type requestKey struct{ session, id string }

func newTransferLedger() *transferLedger {
	return &transferLedger{targets: map[string]transferTarget{}, loads: map[loadKey]transferEvent{}, changed: make(chan struct{}, 1)}
}

func (l *transferLedger) event(m cdpMessage) {
	if m.Method == "Target.attachedToTarget" {
		var data struct {
			Session string `json:"sessionId"`
			Target  struct {
				Kind string `json:"type"`
				URL  string `json:"url"`
			} `json:"targetInfo"`
		}
		if json.Unmarshal(m.Params, &data) != nil || data.Session == "" {
			l.gaps++
			return
		}
		l.targets[data.Session] = transferTarget{data.Target.Kind, data.Target.URL}
		return
	}
	if l.started.IsZero() {
		return
	}
	switch m.Method {
	case "Network.requestWillBeSent", "Network.responseReceived", "Network.dataReceived", "Network.loadingFinished",
		"Network.loadingFailed", "Network.webSocketCreated", "Network.webTransportCreated", "Network.requestServedFromCache",
		"Target.detachedFromTarget", "Page.lifecycleEvent":
	default:
		return
	}
	if len(l.events) >= transferEventLimit || len(l.loads) >= transferEventLimit {
		l.gaps++
		return
	}
	var data struct {
		Timestamp float64 `json:"timestamp"`
		RequestID string  `json:"requestId"`
		Encoded   int64   `json:"encodedDataLength"`
		Session   string  `json:"sessionId"`
		Frame     string  `json:"frameId"`
		Loader    string  `json:"loaderId"`
		Name      string  `json:"name"`
		Type      string  `json:"type"`
		Request   struct {
			URL string `json:"url"`
		} `json:"request"`
		Response struct {
			URL          string `json:"url"`
			Encoded      int64  `json:"encodedDataLength"`
			FromCache    bool   `json:"fromDiskCache"`
			FromPrefetch bool   `json:"fromPrefetchCache"`
		} `json:"response"`
		Redirect *struct {
			Encoded int64 `json:"encodedDataLength"`
		} `json:"redirectResponse"`
	}
	if err := json.Unmarshal(m.Params, &data); err != nil {
		l.gaps++
		return
	}
	e := transferEvent{kind: m.Method, session: m.Session, request: data.RequestID, url: data.Request.URL,
		at: time.Now(), timestamp: data.Timestamp, bytes: data.Encoded, frame: data.Frame, loader: data.Loader, resource: data.Type}
	switch m.Method {
	case "Page.lifecycleEvent":
		if data.Name == "load" && e.timestamp > 0 {
			l.loads[loadKey{m.Session, e.frame, e.loader}] = e
			select {
			case l.changed <- struct{}{}:
			default:
			}
		}
		return
	case "Target.detachedFromTarget":
		e.session = data.Session
	case "Network.requestWillBeSent":
		if data.Redirect != nil {
			e.redirect, e.bytes = true, data.Redirect.Encoded
		}
		e.ignored = localResource(e.url)
	case "Network.responseReceived":
		e.bytes, e.url = data.Response.Encoded, data.Response.URL
		e.ignored = data.Response.FromCache || data.Response.FromPrefetch
	}
	l.events = append(l.events, e)
}

func localResource(url string) bool {
	scheme, _, _ := strings.Cut(url, ":")
	switch scheme {
	case "data", "blob", "about", "chrome", "chrome-untrusted", "chrome-search", "chrome-extension":
		return true
	}
	return false
}

type transferLeg struct {
	bytes     int64
	ignored   bool
	responded bool
	url       string
}

func (l *transferLedger) total(load transferEvent) (total int64, legs, open int, gaps map[string]int) {
	active := make(map[requestKey]transferLeg)
	gaps = map[string]int{}
	if l.gaps > 0 {
		gaps["decode or capacity"] = l.gaps
	}
	cutoff := load.timestamp + transferWindow.Seconds()
	background := map[string]bool{}
	for s, target := range l.targets {
		if s != l.main && (target.Kind == "background_page" || strings.HasPrefix(target.URL, "chrome:")) {
			background[s] = true
		}
	}
	for _, e := range l.events {
		if background[e.session] {
			continue
		}
		// Prefer CDP's monotonic timestamp. Detach/cache events lack one.
		if e.timestamp > cutoff || e.timestamp == 0 && e.at.After(load.at.Add(transferWindow)) {
			continue
		}
		key := requestKey{e.session, e.request}
		leg, found := active[key]
		switch e.kind {
		case "Network.requestWillBeSent":
			if e.request == "" || e.url == "" || found != e.redirect {
				gaps["duplicate or incomplete request start"]++
			}
			if found && e.redirect && !leg.ignored {
				total += e.bytes
				legs++
				if e.bytes < 0 {
					gaps["invalid encoded length"]++
				}
			}
			active[key] = transferLeg{ignored: e.ignored, url: e.url}
		case "Network.responseReceived", "Network.dataReceived":
			if e.kind == "Network.responseReceived" && localResource(e.url) {
				// Browser-local URLs do not have encoded network bytes.
				leg.ignored = true
				active[key] = leg
				continue
			}
			if !found && e.kind == "Network.responseReceived" && e.resource == "Script" {
				leg, found = l.workerScript(active, key, e.url)
			}
			if !found {
				gaps[e.kind+" without request"]++
				continue
			}
			if leg.ignored {
				continue
			}
			if e.bytes < 0 {
				gaps[e.kind+" without valid length"]++
				continue
			}
			if e.kind == "Network.responseReceived" {
				if e.ignored && !leg.ignored {
					gaps["cached response"]++
				}
				if leg.responded {
					gaps["duplicate response"]++
				}
				leg.responded = true
			}
			leg.bytes += e.bytes
			active[key] = leg
		case "Network.loadingFinished", "Network.loadingFailed":
			if !found {
				gaps[e.kind+" without request"]++
				continue
			}
			delete(active, key)
			if !leg.ignored {
				if e.kind == "Network.loadingFinished" {
					leg.bytes = e.bytes
					if e.bytes < 0 {
						gaps["invalid encoded length"]++
					}
				}
				if leg.responded || leg.bytes > 0 {
					total += leg.bytes
					legs++
				}
			}
		case "Target.detachedFromTarget":
			for key, leg := range active {
				if key.session == e.session && !leg.ignored {
					gaps["target detached with open response"]++
				}
			}
		case "Network.requestServedFromCache":
			if !found || !leg.ignored {
				gaps["served from cache"]++
			}
		case "Network.webSocketCreated", "Network.webTransportCreated":
			gaps["channel without encoded totals"]++
		}
	}
	for _, leg := range active {
		if !leg.ignored {
			total += leg.bytes
			legs++
			open++
		}
	}
	return
}

// Chromium can move a worker's main script from its creator's CDP session
// to the worker's session at response time. Match both Chromium's request
// ID and the exact worker script URL before moving the leg.
func (l *transferLedger) workerScript(active map[requestKey]transferLeg, key requestKey, url string) (transferLeg, bool) {
	target := l.targets[key.session]
	switch target.Kind {
	case "worker", "shared_worker", "service_worker":
	default:
		return transferLeg{}, false
	}
	if url == "" || url != target.URL {
		return transferLeg{}, false
	}
	var start requestKey
	for k, leg := range active {
		if k.id != key.id || leg.url != url || leg.responded || leg.ignored {
			continue
		}
		if start.id != "" {
			return transferLeg{}, false
		}
		start = k
	}
	if start.id != "" {
		leg := active[start]
		delete(active, start)
		return leg, true
	}
	// Chromium starts the service worker's initial script fetch before its
	// CDP target exists. The Update algorithm disallows redirects for this
	// script, so a response and its own completion account for the only leg.
	if target.Kind == "service_worker" {
		return transferLeg{url: url}, true
	}
	return transferLeg{}, false
}

func (v *verification) measureTransfer(ctx context.Context, c *cdp, o *browserObserver, nav navigation, name string, size viewport, labels []string) {
	window, cancel := context.WithTimeout(ctx, startLimit)
	defer cancel()
	var load transferEvent
	for load.timestamp == 0 {
		o.mu.Lock()
		load = o.transfer.loads[loadKey{o.main, nav.Frame, nav.Loader}]
		closed := o.crashes != 0 || o.detached[o.main] || o.cdpErr != nil || o.network.Gap > 0
		o.mu.Unlock()
		if closed {
			return
		}
		if load.timestamp == 0 {
			select {
			case <-window.Done():
				return
			case <-c.closed:
				return
			case <-o.transfer.changed:
			case <-o.changed:
			}
		}
	}
	timer := time.NewTimer(time.Until(load.at.Add(transferWindow)))
	defer timer.Stop()
	select {
	case <-window.Done():
		return
	case <-c.closed:
		return
	case <-timer.C:
	}

	// Flush and validate the live session before closing the window's ledger.
	read, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	text, err := renderedText(read, c, o.main)
	if err != nil {
		return
	}
	o.mu.Lock()
	bytes, legs, open, gaps := o.transfer.total(load)
	events := o.transfer.audit(load)
	healthy := o.cdpErr == nil && o.pending == 0 && o.crashes == 0 && o.network.Gap == 0 && !o.detached[o.main]
	o.mu.Unlock()

	for i := range text {
		text[i] = normalizeText(text[i])
	}
	v.screenshot(read, c, o.main, name, size)
	v.transfer.Leaderboard = len(matchingLabels(text, labels)) > 0 && v.status(name+".pixels") == "pass"
	v.transfer.Bytes, v.transfer.Legs, v.transfer.OpenLegs = bytes, legs, open
	v.transfer.measured = len(gaps) == 0 && healthy && v.status(name+".pixels") != "unverified"
	if err := taskmanifest.WriteJSON(filepath.Join(v.Output, name+".transfer-ledger.json"), events); err != nil {
		v.transfer.measured = false
	}
	v.metadata(name+"_transfer", v.transfer)
	if !v.transfer.measured {
		v.metadata(name+"_transfer_gap", map[string]any{"ledger": gaps, "observer_healthy": healthy})
	}
}

// The replay evidence retains identity and encoded totals without recording URLs.
func (l *transferLedger) audit(load transferEvent) any {
	type entry struct {
		Method   string  `json:"event"`
		Session  string  `json:"session"`
		Request  string  `json:"request"`
		Scheme   string  `json:"scheme,omitempty"`
		Seconds  float64 `json:"seconds_from_load"`
		Bytes    int64   `json:"encoded_bytes"`
		Redirect bool    `json:"redirect"`
	}
	events := make([]entry, 0, len(l.events))
	for _, e := range l.events {
		seconds := e.timestamp - load.timestamp
		if e.timestamp == 0 {
			seconds = e.at.Sub(load.at).Seconds()
		}
		if seconds <= transferWindow.Seconds() {
			scheme, _, _ := strings.Cut(e.url, ":")
			events = append(events, entry{e.kind, e.session, e.request, scheme, seconds, e.bytes, e.redirect})
		}
	}
	return struct {
		Main    string            `json:"main_session"`
		Targets map[string]string `json:"target_types"`
		Events  []entry           `json:"events"`
	}{l.main, targetTypes(l.targets), events}
}

func targetTypes(targets map[string]transferTarget) map[string]string {
	result := make(map[string]string, len(targets))
	for session, target := range targets {
		result[session] = target.Kind
	}
	return result
}
