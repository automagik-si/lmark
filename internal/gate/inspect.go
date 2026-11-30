package gate

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
)

const inspectionWorld = "lmark-measurement"

// Browser exposes the isolated observation and ordinary input operations used
// by probes. Its CDP session and the offline serve bridge stay in the gate.
type Browser struct {
	Origin, Entry         string
	c                     *cdp
	o                     *browserObserver
	session, output, name string
	site                  string
	target, storage       string
	view                  viewport
	screenshots           int
}

func (b *Browser) ResourceDigest(ctx context.Context, raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Scheme+"://"+u.Host != b.Origin || u.Path == "" {
		return "", errors.New("media link does not resolve to the served origin")
	}
	transport := safeTransport(b.site)
	defer transport.CloseIdleConnections()
	client := http.Client{Transport: transport, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.User != nil || req.URL.Scheme+"://"+req.URL.Host != b.Origin || len(via) > 5 {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	r, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return "", errors.New("local media link did not return HTTP 200")
	}
	const limit = 256 << 20
	hash := sha256.New()
	size, err := io.Copy(hash, io.LimitReader(r.Body, limit+1))
	if err != nil || size > limit {
		return "", errors.New("local media evidence could not be read")
	}
	return fmt.Sprintf("sha256:%x", hash.Sum(nil)), nil
}

type BrowserResult struct {
	Outcome           string `json:"outcome"`
	Reason            string `json:"reason"`
	NavigationReached bool   `json:"navigation_reached,omitempty"`
	Evidence          any    `json:"evidence,omitempty"`
}

type browserInspection struct {
	offline bool
	view    Viewport
	inspect func(context.Context, *Browser) BrowserResult
	result  *BrowserResult
}

func initializeBrowserInspection(ctx context.Context, c *cdp, session string) error {
	if err := c.call(ctx, session, "Runtime.addBinding", map[string]string{
		"name": "lmarkObservationChanged", "executionContextName": inspectionWorld,
	}, nil); err != nil {
		return err
	}
	return c.call(ctx, session, "Page.addScriptToEvaluateOnNewDocument", map[string]string{
		"worldName": inspectionWorld,
		"source": `(() => {
			const changed = () => globalThis.lmarkObservationChanged?.("");
			new MutationObserver(changed).observe(document, {subtree:true, childList:true, attributes:true, characterData:true});
			for (const name of ["load", "error", "canplay", "playing", "timeupdate", "input", "change", "focusin", "scroll", "popstate"])
				addEventListener(name, changed, true);
		})()`,
	}, nil)
}

func (b *Browser) Changes() <-chan struct{} { return b.o.changed }
func (b *Browser) Closed() <-chan struct{}  { return b.c.closed }

func (b *Browser) Fresh(ctx context.Context) error {
	var storage struct {
		ID string `json:"browserContextId"`
	}
	if err := b.c.call(ctx, "", "Target.createBrowserContext", nil, &storage); err != nil {
		return err
	}
	var target struct {
		ID string `json:"targetId"`
	}
	if err := b.c.call(ctx, "", "Target.createTarget", map[string]string{"url": "about:blank", "browserContextId": storage.ID}, &target); err != nil {
		return err
	}
	session, err := b.o.awaitTarget(ctx, b.c, target.ID)
	if err != nil {
		return err
	}
	if err := initializeBrowserInspection(ctx, b.c, session); err != nil {
		return err
	}
	if err := b.c.call(ctx, session, "Emulation.setDeviceMetricsOverride", map[string]any{
		"width": b.view.w, "height": b.view.h, "deviceScaleFactor": 1, "mobile": false,
	}, nil); err != nil {
		return err
	}
	if b.storage != "" {
		err = b.c.call(ctx, "", "Target.disposeBrowserContext", map[string]string{"browserContextId": b.storage}, nil)
	} else {
		err = b.c.call(ctx, "", "Target.closeTarget", map[string]string{"targetId": b.target}, nil)
	}
	if err != nil {
		return err
	}
	b.session, b.target, b.storage = session, target.ID, storage.ID
	b.o.mu.Lock()
	b.o.main = session
	b.o.mu.Unlock()
	if err := b.c.call(ctx, session, "Page.bringToFront", nil, nil); err != nil {
		return err
	}
	var nav navigation
	if err := b.c.call(ctx, session, "Page.navigate", map[string]string{"url": b.Entry}, &nav); err != nil {
		return err
	}
	if nav.Error != "" || nav.Loader == "" {
		return errors.New("browser did not navigate to the cold entry")
	}
	_, status, err := b.o.entry(ctx, b.c, nav)
	if err != nil {
		return err
	}
	if status != 200 {
		return errors.New("cold entry did not return HTTP 200")
	}
	return nil
}

func (b *Browser) Healthy(ctx context.Context) bool {
	b.o.mu.Lock()
	ok := !b.o.detached[b.session] && b.o.crashes == 0 && b.o.cdpErr == nil
	b.o.mu.Unlock()
	return ok && b.c.call(ctx, "", "Browser.getVersion", nil, nil) == nil
}

func (b *Browser) Evaluate(ctx context.Context, expression string, value any) error {
	frame, err := b.frame(ctx)
	if err != nil {
		return err
	}
	var world struct {
		ID int `json:"executionContextId"`
	}
	if err := b.c.call(ctx, b.session, "Page.createIsolatedWorld", map[string]string{
		"frameId": frame.Frame.ID, "worldName": inspectionWorld,
	}, &world); err != nil {
		return err
	}
	var result struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		Exception json.RawMessage `json:"exceptionDetails"`
	}
	if err := b.c.call(ctx, b.session, "Runtime.evaluate", map[string]any{
		"contextId": world.ID, "expression": expression, "returnByValue": true, "awaitPromise": true,
	}, &result); err != nil {
		return err
	}
	if len(result.Exception) != 0 || len(result.Result.Value) == 0 {
		return errors.New("isolated browser measurement did not return evidence")
	}
	return json.Unmarshal(result.Result.Value, value)
}

func (b *Browser) frame(ctx context.Context) (frameTree, error) {
	var result struct {
		Tree frameTree `json:"frameTree"`
	}
	err := b.c.call(ctx, b.session, "Page.getFrameTree", nil, &result)
	return result.Tree, err
}

func (b *Browser) Reload(ctx context.Context) error {
	before, err := b.frame(ctx)
	if err != nil {
		return err
	}
	if err := b.c.call(ctx, b.session, "Page.reload", map[string]bool{"ignoreCache": true}, nil); err != nil {
		return err
	}
	for {
		after, err := b.frame(ctx)
		if err != nil {
			return err
		}
		if before.Frame.Loader != "" && after.Frame.Loader != "" && after.Frame.Loader != before.Frame.Loader {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-b.c.closed:
			return errors.New("browser disconnected during reload")
		case <-b.Changes():
		}
	}
}

type ResourceStatus struct{ Pending, Failed int }

// Resources waits for a response to each observed local request. An open
// media stream has already responded, so its body need not finish.
func (b *Browser) Resources(ctx context.Context) (ResourceStatus, error) {
	for {
		b.o.mu.Lock()
		status := ResourceStatus{Pending: len(b.o.resources), Failed: b.o.resourceFailures}
		b.o.mu.Unlock()
		if status.Pending == 0 {
			return status, nil
		}
		select {
		case <-ctx.Done():
			return status, ctx.Err()
		case <-b.c.closed:
			return status, errors.New("browser disconnected during resource observation")
		case <-b.Changes():
		}
	}
}

func (b *Browser) Back(ctx context.Context) error {
	var history struct {
		Current int `json:"currentIndex"`
		Entries []struct {
			ID int `json:"id"`
		} `json:"entries"`
	}
	if err := b.c.call(ctx, b.session, "Page.getNavigationHistory", nil, &history); err != nil {
		return err
	}
	if history.Current < 1 || history.Current >= len(history.Entries) {
		return errors.New("no previous browser history entry")
	}
	return b.c.call(ctx, b.session, "Page.navigateToHistoryEntry", map[string]int{"entryId": history.Entries[history.Current-1].ID}, nil)
}

func (b *Browser) Click(ctx context.Context, x, y float64) error {
	for _, kind := range []string{"mousePressed", "mouseReleased"} {
		if err := b.c.call(ctx, b.session, "Input.dispatchMouseEvent", map[string]any{
			"type": kind, "x": x, "y": y, "button": "left", "clickCount": 1,
		}, nil); err != nil {
			return err
		}
	}
	return nil
}

func (b *Browser) Key(ctx context.Context, key, code string, virtual int, text string) error {
	down := map[string]any{"type": "rawKeyDown", "key": key, "code": code, "windowsVirtualKeyCode": virtual, "nativeVirtualKeyCode": virtual}
	if text != "" {
		down["type"], down["text"] = "keyDown", text
	}
	if err := b.c.call(ctx, b.session, "Input.dispatchKeyEvent", down, nil); err != nil {
		return err
	}
	return b.c.call(ctx, b.session, "Input.dispatchKeyEvent", map[string]any{
		"type": "keyUp", "key": key, "code": code, "windowsVirtualKeyCode": virtual, "nativeVirtualKeyCode": virtual,
	}, nil)
}

func (b *Browser) Screenshot(ctx context.Context) error {
	_, err := b.capture(ctx, nil)
	return err
}

// ContrastPixels captures a document-coordinate rectangle at the pinned
// browser's device scale of one.
func (b *Browser) ContrastPixels(ctx context.Context, x, y, width, height int) ([]byte, error) {
	if x < 0 || y < 0 || width < 1 || width > 1024 || height < 1 || height > 192 {
		return nil, errors.New("contrast screenshot rectangle outside measurement bounds")
	}
	return b.capture(ctx, map[string]int{"x": x, "y": y, "width": width, "height": height, "scale": 1})
}

func (b *Browser) capture(ctx context.Context, clip map[string]int) ([]byte, error) {
	var shot struct {
		Data []byte `json:"data"`
	}
	params := map[string]any{"format": "png", "fromSurface": true, "captureBeyondViewport": clip != nil}
	if clip != nil {
		params["clip"] = clip
	}
	if err := b.c.call(ctx, b.session, "Page.captureScreenshot", params, &shot); err != nil {
		return nil, err
	}
	b.screenshots++
	err := os.WriteFile(filepath.Join(b.output, fmt.Sprintf("%s.%02d.png", b.name, b.screenshots)), shot.Data, 0o600)
	return shot.Data, err
}
