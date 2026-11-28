package preview

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"automagik.si/lmark/internal/hc"
	"automagik.si/lmark/internal/runner"
	"automagik.si/lmark/internal/validate"
)

const startLimit = 120 * time.Second

type activePreview struct {
	Run      string `json:"run"`
	Terminal string `json:"terminal"`
	Name     string `json:"name"`
	Control  string `json:"control"`
}

type startup struct {
	Result result `json:"preview"`
	Error  string `json:"error"`
}

func bindAddress(value string) (netip.Addr, error) {
	if value != "" {
		return privateAddress(value)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "tailscale", "ip", "-4").Output(); err == nil {
		if a, err := netip.ParseAddr(strings.TrimSpace(string(out))); err == nil && tailnetRange.Contains(a) {
			return a, nil
		}
	}
	return netip.MustParseAddr("127.0.0.1"), nil
}

func systemLock(runID string) (string, *os.File, error) {
	system, err := runSystem(runID)
	if err != nil {
		return "", nil, err
	}
	dir := filepath.Join(runner.Store(), ".preview", system)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", nil, err
	}
	lock, err := validate.LockDir(dir, true)
	return filepath.Join(dir, "active.json"), lock, err
}

func runInfo(dir, runID string) (nullAgent bool, err error) {
	record, err := readJSON[struct {
		Run struct {
			ID string `json:"id"`
		} `json:"run"`
		Environment struct {
			Isolation string `json:"isolation"`
		} `json:"environment"`
		Harness struct {
			Name string `json:"name"`
		} `json:"harness"`
	}](filepath.Join(dir, "measurements.json"))
	if err != nil {
		return false, err
	}
	if record.Run.ID != runID {
		return false, errors.New("measurements.json belongs to a different run")
	}
	if record.Environment.Isolation != "bubblewrap" {
		return false, fmt.Errorf("preview does not support isolation %q", record.Environment.Isolation)
	}
	return record.Harness.Name == "lmark-null-agent", nil
}

// Start launches an independent Herdr terminal and waits for its startup verdict.
func Start(runID, address string) error {
	addr, err := bindAddress(address)
	if err != nil {
		return err
	}
	registry, lock, err := systemLock(runID)
	if err != nil {
		return err
	}
	defer lock.Close()

	dir, err := filepath.Abs(runner.RunDir(runID))
	if err != nil {
		return err
	}
	if !validate.Dir(dir).OK() {
		return errors.New("preview requires a valid recorded run (see lmark validate)")
	}
	if _, err := runInfo(dir, runID); err != nil {
		return err
	}
	if err := stopRegistered(registry, ""); err != nil {
		return err
	}

	jails, err := filepath.Abs(runner.JailRoot())
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	control, err := os.MkdirTemp("", "lmark-preview-")
	if err != nil {
		return err
	}
	listener, err := listenUnix(filepath.Join(control, "ready.sock"))
	if err != nil {
		os.RemoveAll(control)
		return err
	}
	defer listener.Close()
	name := "lmp-" + strings.TrimPrefix(filepath.Base(control), "lmark-preview-")
	answer, err := hc.RunBG(name, "lmark-preview="+runID, dir, []string{
		exe, "preview-worker", runID, dir, jails, addr.String(), control,
	})
	if err != nil {
		os.RemoveAll(control)
		return err
	}
	active := activePreview{Run: runID, Terminal: answer.Str("address"), Name: name, Control: control}
	if err := writeJSON(registry, active, 0o600); err != nil {
		return err
	}

	if err := listener.SetDeadline(time.Now().Add(startLimit + 15*time.Second)); err != nil {
		return err
	}
	c, err := listener.AcceptUnix()
	if err != nil {
		return fmt.Errorf("waiting for preview terminal %s: %w", active.Terminal, err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(startLimit + 10*time.Second))
	var notice startup
	if err := json.NewDecoder(c).Decode(&notice); err != nil {
		return fmt.Errorf("preview terminal %s: %w", active.Terminal, err)
	}
	if notice.Error != "" {
		return errors.New(notice.Error)
	}
	if notice.Result.Terminal != active.Terminal {
		return fmt.Errorf("preview reported terminal %q, expected %q", notice.Result.Terminal, active.Terminal)
	}
	if notice.Result.SiteURL != nil {
		fmt.Println("Site:", *notice.Result.SiteURL)
	}
	if notice.Result.SessionURL != nil {
		fmt.Println("Session:", *notice.Result.SessionURL)
	} else {
		fmt.Println("Session:", notice.Result.SessionReason)
	}
	if notice.Result.Error != "" {
		_, _ = hc.WaitQuiet(active.Terminal, 5)
		if !notice.Result.gate().Passed {
			return fmt.Errorf("preview gate failed: %s", notice.Result.Error)
		}
		return fmt.Errorf("preview startup failed: %s", notice.Result.Error)
	}
	return nil
}

// Stop gracefully ends the preview for a run and waits for the worker to seal its logs.
func Stop(runID string) error {
	registry, lock, err := systemLock(runID)
	if err != nil {
		return err
	}
	defer lock.Close()
	return stopRegistered(registry, runID)
}

func stopRegistered(registry, runID string) error {
	active, err := readJSON[activePreview](registry)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if runID != "" && active.Run != runID {
		return nil
	}
	c, err := net.DialTimeout("unix", filepath.Join(active.Control, "stop.sock"), time.Second)
	if err != nil {
		terminal, getErr := hc.Get(active.Terminal)
		if getErr != nil {
			// A removed terminal is absent from the live list. An unavailable Herdr core
			// cannot establish that the previous preview has stopped.
			live, listErr := hc.Ls()
			if listErr != nil {
				return errors.Join(err, getErr, listErr)
			}
			for _, t := range live {
				if t.Str("address") == active.Terminal && t.Str("name") == active.Name && t.Live() {
					return fmt.Errorf("preview %s is live but its stop socket is unavailable: %w", active.Terminal, err)
				}
			}
		} else if terminal.Live() && terminal.Str("name") == active.Name {
			return fmt.Errorf("preview %s is live but its stop socket is unavailable: %w", active.Terminal, err)
		}
		return os.Remove(registry)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(30 * time.Second))
	data, err := io.ReadAll(io.LimitReader(c, 4096))
	if err != nil {
		return fmt.Errorf("stop preview %s: %w", active.Terminal, err)
	}
	if _, err := hc.WaitQuiet(active.Terminal, 5); err != nil {
		return err
	}
	terminal, err := hc.Get(active.Terminal)
	if err != nil {
		return err
	}
	if terminal.Live() {
		return fmt.Errorf("preview %s did not exit", active.Terminal)
	}
	if len(data) != 0 {
		return fmt.Errorf("stop preview %s: %s", active.Terminal, data)
	}
	if code, ok := terminal.Int("exit_code"); !ok || code != 0 {
		return fmt.Errorf("preview %s exited without a clean shutdown", active.Terminal)
	}
	return os.Remove(registry)
}

func listenUnix(path string) (*net.UnixListener, error) {
	return net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
}
