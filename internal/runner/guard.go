package runner

import (
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"automagik.si/lmark/internal/endstate"
	"automagik.si/lmark/internal/hc"
)

// DefaultGuards are the owner's terminals on the shared engine (lead, 2026-11-28).
const DefaultGuards = "seat-235ed3,seat-0e3257"

// GuardWaitLimit bounds the wait for the guards before the baseline and before t0.
var GuardWaitLimit = 6 * time.Hour

// Guards parses a comma list (flag --guard, else LMARK_GUARD_TERMINALS, else DefaultGuards); "none" is empty.
func Guards(flag string) []string {
	v := flag
	if v == "" {
		v = os.Getenv("LMARK_GUARD_TERMINALS")
	}
	if v == "" {
		v = DefaultGuards
	}
	if v == "none" {
		return nil
	}
	var out []string
	for _, t := range strings.Split(v, ",") {
		if t = strings.TrimSpace(t); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// GuardState is a guard terminal's state: its hc status, or "finished" or "absent".
func GuardState(t string) string {
	g, err := hc.Get(t)
	if err != nil {
		return "absent"
	}
	if !g.Live() {
		return "finished"
	}
	if s := endstate.TerminalState(g); s != "" {
		return s
	}
	return "unknown"
}

// GuardFree reports whether a guard state lets a run go on: idle, done (turn ended), blocked, finished or absent.
func GuardFree(state string) bool { return state != "working" }

// WaitGuards waits until no guard is working, with `hc wait <guard>` (it returns at the end of the guard's turn):
// never a poll, and nothing is sent to the guard. It returns the waits it made.
func WaitGuards(guards []string, log *Logger) ([]string, error) {
	deadline := time.Now().Add(GuardWaitLimit)
	var waits []string
	for {
		busy := ""
		for _, t := range guards {
			if s := GuardState(t); !GuardFree(s) {
				busy = t
				break
			}
		}
		if busy == "" {
			return waits, nil
		}
		left := time.Until(deadline)
		if left <= 0 {
			return waits, fmt.Errorf("guard terminal %s still working after %s", busy, GuardWaitLimit)
		}
		secs := 1800
		if left < 1800*time.Second {
			secs = int(left.Seconds()) + 1
		}
		start := time.Now()
		log.Printf("guard %s is working: hc wait %s --timeout %d", busy, busy, secs)
		_, _ = hc.Wait(busy, secs)
		waits = append(waits, fmt.Sprintf("%s working, waited %.0f s from %s", busy, time.Since(start).Seconds(), ISO(start)))
	}
}

// noteGuards reads each guard's state once and records the first time each one is seen working.
func (r *Runner) noteGuards(st *State, guards []string) {
	for _, t := range guards {
		if s := GuardState(t); s == "working" {
			seen := false
			for _, b := range st.GuardBusy {
				seen = seen || strings.HasPrefix(b, t+"@")
			}
			if !seen {
				b := t + "@" + ISO(time.Now())
				st.GuardBusy = append(st.GuardBusy, b)
				r.Log.Printf("guard %s is working during the run: the run is not exclusive", t)
			}
		}
	}
}

// abortOnSignal ends the process on SIGINT, SIGTERM or SIGHUP before the run's wait loop (prepare, the guard waits):
// it stops the run relay and marks the run's state on disk with the phase and reason. The returned func undoes it.
func abortOnSignal(dir string, rr *RunRelay, phase, reason string) func() {
	c := make(chan os.Signal, 1)
	done := make(chan struct{})
	signal.Notify(c, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		select {
		case sig := <-c:
			rr.Stop()
			if st, err := LoadState(dir); err == nil {
				st.Phase = phase
				st.Errors = append(st.Errors, fmt.Sprintf("%s (%v); run relay stopped (%s)", reason, sig, rr.StopHow))
				st.Relay = rr
				_ = st.Save(dir)
			}
			fmt.Fprintf(os.Stderr, "%s: %v\n", reason, sig)
			os.Exit(130)
		case <-done:
		}
	}()
	return func() {
		signal.Stop(c)
		close(done)
	}
}
