package gate

import (
	"context"
	"errors"
	"io"
	"os/exec"
	"path/filepath"
	"regexp"
	"time"

	"automagik.si/lmark/internal/audit"
	"automagik.si/lmark/internal/jail"
)

var probePhase = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)

type ProbeAudit struct {
	RunID     string
	Phase     string
	TraceDir  string
	BundleDir string
	Jail      jail.Jail
	Setup     []string
	Argv      []string
	Output    io.Writer
	Network   audit.SocketPolicy
}

// RunProbe traces an offline contestant command in an existing private jail.
// The caller seals the derived bundle with audit.ChecksumBundle after all
// phases have stopped. Both directories belong to the host supervisor.
func RunProbe(ctx context.Context, o ProbeAudit) (int, error) {
	if !probePhase.MatchString(o.Phase) || len(o.Argv) == 0 || !o.Jail.PrivateNetwork ||
		!filepath.IsAbs(o.TraceDir) || !filepath.IsAbs(o.BundleDir) {
		return -1, errors.New("expected offline jail, probe phase, command and absolute evidence directories")
	}
	if err := audit.OutsideMounts(o.TraceDir, o.Jail, o.Setup); err != nil {
		return -1, err
	}
	if err := audit.OutsideMounts(o.BundleDir, o.Jail, o.Setup); err != nil {
		return -1, err
	}
	name := "probe." + o.Phase
	policy := audit.ForJail(o.Jail, o.RunID, name, "contestant", o.Argv[0], o.Network, o.Setup)
	base := filepath.Join(o.TraceDir, name)
	collect := func() error {
		return audit.Collect(base, filepath.Join(o.BundleDir, name+".audit.jsonl"), policy)
	}
	p, err := startProcess(o.Jail, o.TraceDir, name, o.Output, o.Argv, o.Setup, &policy)
	if err != nil {
		return -1, errors.Join(err, collect())
	}
	ready, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := p.ready(ready); err != nil {
		p.stop()
		return -1, errors.Join(err, collect())
	}
	select {
	case <-ctx.Done():
		p.stop()
		return -1, errors.Join(ctx.Err(), collect())
	case <-p.done:
		p.stop()
		var status *exec.ExitError
		if errors.As(p.err, &status) {
			return status.ExitCode(), collect()
		}
		return 0, errors.Join(p.err, collect())
	}
}
