package gate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"

	"automagik.si/lmark/internal/audit"
)

const startLimit = 120 * time.Second
const observation = 60 * time.Second

type viewport struct{ w, h int }

var viewports = []viewport{{1440, 900}, {390, 844}}

type attachment struct {
	Session string `json:"sessionId"`
	Target  struct {
		ID   string `json:"targetId"`
		Kind string `json:"type"`
	} `json:"targetInfo"`
	Waiting bool `json:"waitingForDebugger"`
}

type navigation struct {
	Frame  string `json:"frameId"`
	Loader string `json:"loaderId"`
	Error  string `json:"errorText"`
}

type browserObserver struct {
	audit                                 bool
	activeTypes                           map[string]int
	origin                                string
	phase                                 string
	log                                   io.Writer
	mu                                    sync.Mutex
	attached                              chan attachment
	ready                                 chan attachment
	changed                               chan struct{}
	pending                               int
	cdpErr                                error
	network                               networkSummary
	errors, warnings, exceptions, crashes int
	main                                  string
	detached                              map[string]bool
	responses                             map[navigation]int
	responseID                            map[navigation]string
	commits                               map[navigation]time.Time
	transfer                              *transferLedger
	resources                             map[requestKey]struct{}
	resourceFailures                      int
}

func newObserver(origin, phase string, log io.Writer) *browserObserver {
	return &browserObserver{origin: origin, phase: phase, log: log, activeTypes: map[string]int{}, attached: make(chan attachment, 256),
		ready: make(chan attachment, 256), changed: make(chan struct{}, 1), detached: map[string]bool{},
		responses: map[navigation]int{}, responseID: map[navigation]string{}, commits: map[navigation]time.Time{}}
}

func (o *browserObserver) notify() {
	select {
	case o.changed <- struct{}{}:
	default:
	}
}

func (o *browserObserver) event(m cdpMessage) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.transfer != nil {
		o.transfer.event(m)
	}
	switch m.Method {
	case "Runtime.bindingCalled", "Page.navigatedWithinDocument", "Page.loadEventFired":
		o.notify()
	case "Target.attachedToTarget":
		var a attachment
		if json.Unmarshal(m.Params, &a) != nil || a.Session == "" {
			o.network.Gap++
			return
		}
		o.pending++
		select {
		case o.attached <- a:
		default:
			o.network.Gap++
		}
	case "Target.detachedFromTarget":
		var a attachment
		if json.Unmarshal(m.Params, &a) == nil {
			o.detached[a.Session] = true
		}
		o.notify()
	case "Network.requestWillBeSent":
		var data struct {
			ID      string `json:"requestId"`
			Request struct {
				URL string `json:"url"`
			} `json:"request"`
			Redirect struct {
				URL string `json:"url"`
			} `json:"redirectResponse"`
		}
		if json.Unmarshal(m.Params, &data) != nil {
			o.network.Gap++
			return
		}
		if data.Redirect.URL != "" {
			o.request("redirect", data.Redirect.URL, m.Session)
		}
		o.request("request", data.Request.URL, m.Session)
		if o.resources != nil && strings.HasPrefix(data.Request.URL, o.origin+"/") && data.ID != "" {
			o.resources[requestKey{m.Session, data.ID}] = struct{}{}
			o.notify()
		}
	case "Network.webSocketCreated", "Network.webTransportCreated", "Network.directTCPSocketCreated", "Network.directUDPSocketCreated":
		var data struct {
			URL string `json:"url"`
		}
		if json.Unmarshal(m.Params, &data) != nil {
			o.network.Gap++
			return
		}
		if data.URL == "" {
			o.request("direct-socket", "invalid:", m.Session)
		} else {
			o.request("connection", data.URL, m.Session)
		}
	case "Network.responseReceived":
		var data struct {
			navigation
			Type      string `json:"type"`
			RequestID string `json:"requestId"`
			Response  struct {
				Status int `json:"status"`
			} `json:"response"`
		}
		if json.Unmarshal(m.Params, &data) != nil {
			return
		}
		key := requestKey{m.Session, data.RequestID}
		if _, ok := o.resources[key]; ok {
			delete(o.resources, key)
			if data.Response.Status >= 400 {
				o.resourceFailures++
			}
			o.notify()
		}
		if (o.main == "" || m.Session == o.main) && data.Type == "Document" && len(o.responses) < 1024 {
			o.responses[data.navigation] = data.Response.Status
			o.responseID[data.navigation] = data.RequestID
			o.notify()
		}
	case "Network.loadingFailed", "Network.loadingFinished":
		if o.resources == nil {
			return
		}
		var data struct {
			ID       string `json:"requestId"`
			Canceled bool   `json:"canceled"`
		}
		if json.Unmarshal(m.Params, &data) == nil {
			key := requestKey{m.Session, data.ID}
			if _, ok := o.resources[key]; ok {
				delete(o.resources, key)
				if m.Method == "Network.loadingFailed" && !data.Canceled {
					o.resourceFailures++
				}
				o.notify()
			}
		}
	case "Page.frameNavigated":
		if o.main != "" && m.Session != o.main {
			return
		}
		var data struct {
			Frame struct {
				ID     string `json:"id"`
				Loader string `json:"loaderId"`
				Parent string `json:"parentId"`
			} `json:"frame"`
		}
		if json.Unmarshal(m.Params, &data) == nil && data.Frame.Parent == "" && len(o.commits) < 1024 {
			o.commits[navigation{Frame: data.Frame.ID, Loader: data.Frame.Loader}] = time.Now()
			o.notify()
		}
	case "Runtime.exceptionThrown":
		o.exceptions++
	case "Runtime.consoleAPICalled", "Log.entryAdded":
		var data struct {
			Type  string `json:"type"`
			Entry struct {
				Level string `json:"level"`
			} `json:"entry"`
		}
		if json.Unmarshal(m.Params, &data) != nil {
			o.network.Gap++
			return
		}
		switch data.Type + data.Entry.Level {
		case "error", "assert":
			o.errors++
		case "warning":
			o.warnings++
		}
	case "Inspector.targetCrashed", "Target.targetCrashed":
		o.crashes++
		o.notify()
	}
}

func (o *browserObserver) request(kind, raw, session string) {
	u, err := url.Parse(raw)
	class, disposition := "external-origin", "denied"
	if raw == "" {
		o.network.Gap++
		return
	}
	if err == nil {
		origin := u.Scheme + "://" + u.Host
		switch {
		case u.Scheme == "blob" || u.Scheme == "data" || u.Scheme == "about" || u.Scheme == "chrome" || u.Scheme == "chrome-untrusted" || u.Scheme == "chrome-search":
			class, disposition = "browser-local", "allowed"
		case u.User == nil && (origin == o.origin || u.Scheme == "ws" && "http://"+u.Host == o.origin):
			class, disposition = "served-origin", "allowed"
		}
	}
	if disposition == "allowed" {
		o.network.Allowed++
	} else {
		o.network.Denied++
	}
	if o.audit && session != "" {
		kind += " target:" + audit.TextSHA256(session)
	}
	if _, err := fmt.Fprintf(o.log, "%s chromium %s %s %s\n", o.phase, kind, class, disposition); err != nil {
		o.network.Gap++
	}
}

func autoAttach(nested bool) map[string]any {
	filter := []map[string]any{{"type": "browser", "exclude": true}, {"type": "tab", "exclude": true}}
	if nested {
		// The browser-level session already owns service workers. Attaching to the
		// same paused worker from its page creates a second debugger pause.
		filter = append(filter, map[string]any{"type": "service_worker", "exclude": true})
	}
	filter = append(filter, map[string]any{})
	return map[string]any{"autoAttach": true, "waitForDebuggerOnStart": true, "flatten": true, "filter": filter}
}

func (o *browserObserver) configure(ctx context.Context, c *cdp) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-c.closed:
			return
		case a := <-o.attached:
			err := o.enable(ctx, c, a)
			o.mu.Lock()
			o.pending--
			if err == nil {
				o.activeTypes[a.Target.Kind]++
			}
			if err != nil && !o.detached[a.Session] {
				o.cdpErr = errors.Join(o.cdpErr, fmt.Errorf("%s observer: %w", a.Target.Kind, err))
			} else if err != nil && !a.Waiting {
				o.network.Gap++
			}
			o.mu.Unlock()
			if a.Target.Kind == "page" {
				select {
				case o.ready <- a:
				case <-ctx.Done():
					return
				}
			}
		}
	}
}

func (o *browserObserver) enable(ctx context.Context, c *cdp, a attachment) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	type initCommand struct {
		method string
		params any
	}
	empty := map[string]any{}
	commands := []initCommand{{"Network.enable", empty}, {"Runtime.enable", empty}}
	if o.transfer != nil {
		commands = append(commands, initCommand{"Network.setCacheDisabled", map[string]bool{"cacheDisabled": true}})
	}
	switch a.Target.Kind {
	case "page", "iframe", "webview", "background_page":
		if o.transfer != nil {
			commands = append(commands, initCommand{"Page.setLifecycleEventsEnabled", map[string]bool{"enabled": true}})
		}
		commands = append(commands, initCommand{"Page.enable", empty}, initCommand{"Log.enable", empty},
			initCommand{"Inspector.enable", empty}, initCommand{"Target.setAutoAttach", autoAttach(true)})
	case "worker":
		commands = append(commands, initCommand{"Target.setAutoAttach", autoAttach(true)})
	}
	commands = append(commands, initCommand{"Runtime.runIfWaitingForDebugger", empty})
	// Set up the observers before sending the resume command. Chromium may only
	// acknowledge commands on a newly started worker once its thread resumes.
	replies := make([]reply, 0, len(commands))
	defer func() {
		for _, r := range replies {
			c.forget(r.id)
		}
	}()
	for _, cmd := range commands {
		r, err := c.send(ctx, a.Session, cmd.method, cmd.params)
		if err != nil {
			return err
		}
		replies = append(replies, r)
	}
	for _, r := range replies {
		if err := c.receive(ctx, r, nil); err != nil {
			return err
		}
	}
	return nil
}

func (o *browserObserver) entry(ctx context.Context, c *cdp, nav navigation) (time.Time, int, error) {
	for {
		o.mu.Lock()
		at, status, crashed, detached := o.commits[nav], o.responses[nav], o.crashes != 0, o.detached[o.main]
		o.mu.Unlock()
		if !at.IsZero() && status != 0 {
			return at, status, nil
		}
		if crashed || detached {
			return time.Time{}, status, errors.New("Chromium page closed before entry committed")
		}
		select {
		case <-o.changed:
		case <-ctx.Done():
			return time.Time{}, status, errors.New("entry did not commit with an HTTP response within 120 seconds")
		case <-c.closed:
			return time.Time{}, status, errors.New("Chromium CDP closed before entry committed")
		}
	}
}

func (o *browserObserver) observe(ctx context.Context, c *cdp, committed time.Time) error {
	t := time.NewTimer(time.Until(committed.Add(observation)))
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-c.closed:
			return errors.New("Chromium CDP closed during observation")
		case <-o.changed:
			o.mu.Lock()
			stopped := o.crashes != 0 || o.detached[o.main]
			o.mu.Unlock()
			if stopped {
				return errors.New("Chromium page closed during observation")
			}
		case <-t.C:
			return nil
		}
	}
}

type axNode struct {
	Ignored bool `json:"ignored"`
	Name    struct {
		Value string `json:"value"`
	} `json:"name"`
}

type frameTree struct {
	Frame struct {
		ID     string `json:"id"`
		Loader string `json:"loaderId"`
	} `json:"frame"`
	Children []frameTree `json:"childFrames"`
}

func renderedText(ctx context.Context, c *cdp, session string) ([]string, error) {
	var frames struct {
		Tree frameTree `json:"frameTree"`
	}
	if err := c.call(ctx, session, "Page.getFrameTree", nil, &frames); err != nil {
		return nil, err
	}
	var texts []string
	var visit func(frameTree) error
	visit = func(tree frameTree) error {
		var world struct {
			ID int `json:"executionContextId"`
		}
		err := c.call(ctx, session, "Page.createIsolatedWorld", map[string]any{"frameId": tree.Frame.ID, "worldName": "lmark gate"}, &world)
		if err != nil {
			return err
		}
		var text struct {
			Result struct {
				Value string `json:"value"`
			} `json:"result"`
			Exception json.RawMessage `json:"exceptionDetails"`
		}
		script := `document.body?.checkVisibility() ? document.body.innerText : ""`
		if err := c.call(ctx, session, "Runtime.evaluate", map[string]any{
			"contextId": world.ID, "expression": script, "returnByValue": true,
		}, &text); err != nil {
			return err
		}
		if len(text.Exception) != 0 {
			return errors.New("could not read rendered DOM text")
		}
		texts = append(texts, text.Result.Value)
		var ax struct {
			Nodes []axNode `json:"nodes"`
		}
		if err := c.call(ctx, session, "Accessibility.getFullAXTree", map[string]any{"frameId": tree.Frame.ID}, &ax); err != nil {
			return err
		}
		for _, node := range ax.Nodes {
			if !node.Ignored && node.Name.Value != "" {
				texts = append(texts, node.Name.Value)
			}
		}
		for _, child := range tree.Children {
			if err := visit(child); err != nil {
				return err
			}
		}
		return nil
	}
	err := visit(frames.Tree)
	return texts, err
}

type pixelCount struct {
	Width       int     `json:"width"`
	Height      int     `json:"height"`
	Total       int     `json:"total"`
	NonDominant int     `json:"non_dominant"`
	Fraction    float64 `json:"fraction"`
}

func countPixels(data []byte, v viewport) (pixelCount, error) {
	dims, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || dims.Width != v.w || dims.Height != v.h {
		return pixelCount{}, errors.New("screenshot dimensions do not match viewport")
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return pixelCount{}, err
	}
	var buckets [4096]int
	dominant := 0
	for y := 0; y < v.h; y++ {
		for x := 0; x < v.w; x++ {
			r, g, b, _ := img.At(x, y).RGBA()
			i := (r>>12)<<8 | (g>>12)<<4 | b>>12
			buckets[i]++
			dominant = max(dominant, buckets[i])
		}
	}
	total := v.w * v.h
	return pixelCount{v.w, v.h, total, total - dominant, float64(total-dominant) / float64(total)}, nil
}

func normalizeText(s string) string { return strings.Join(strings.FieldsFunc(s, unicode.IsSpace), " ") }

// A visual comparison in integer arithmetic keeps exactly 1% eligible.
func (p pixelCount) passes() bool { return p.NonDominant*100 >= p.Total }
