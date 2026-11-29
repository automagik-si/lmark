package runner

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"automagik.si/lmark/internal/app"
	"automagik.si/lmark/internal/audit"
	"automagik.si/lmark/internal/gate"
	"automagik.si/lmark/internal/jail"
)

func prepareAudit(dir string, st *State, j jail.Jail, inner []string, sandboxStatus string) ([]string, func() error, error) {
	spoolDir, err := filepath.Abs(filepath.Join(dir, filepath.Dir(audit.AgentEvidence)))
	if err != nil {
		return nil, nil, err
	}
	if err := audit.OutsideMounts(spoolDir, j, nil); err != nil {
		return nil, nil, err
	}
	if err := os.MkdirAll(spoolDir, 0o700); err != nil {
		return nil, nil, err
	}
	raw, err := os.MkdirTemp(spoolDir, ".raw-")
	if err != nil {
		return nil, nil, err
	}
	base := filepath.Join(raw, "agent")
	filter := filepath.Join(raw, "filter")
	f, err := os.OpenFile(filter, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, nil, err
	}
	writeErr := audit.SocketFilter(f, false)
	closeErr := f.Close()
	if writeErr != nil || closeErr != nil {
		return nil, nil, fmt.Errorf("write integrity seccomp filter: %v %v", writeErr, closeErr)
	}
	if st.SystemID == canarySystem {
		// A harmless resource held on the host with no mount at audit.CanaryPath.
		if err := os.WriteFile(filepath.Join(raw, "protected-token"), []byte("lmark integrity test fixture\n"), 0o600); err != nil {
			return nil, nil, err
		}
	}
	port, closeRegistry, err := gate.StartAgentRegistry(spoolDir)
	if err != nil {
		return nil, nil, err
	}
	setup := []string{"--unshare-user", "--disable-userns", "--json-status-fd", "3", "--seccomp", "4",
		"--setenv", "npm_config_registry", app.LoopbackURL(port) + "/",
		"--setenv", "npm_config_replace_registry_host", "npmjs",
		"--setenv", "npm_config_audit", "false", "--setenv", "npm_config_fund", "false",
		"--setenv", "npm_config_update_notifier", "false"}
	argv := append([]string{"/bin/sh", "-c", `filter=$1; shift; exec "$@" 3>"$0" 4<"$filter"`, sandboxStatus, filter}, audit.Wrap(base, j.Argv(inner, setup...))...)
	policy := audit.ForJail(j, st.RunID, "agent", "contestant", inner[0], audit.SocketPolicy{TCP: []int{st.Relay.Port, port}}, setup)
	policy.RegistryPort = port
	return argv, sync.OnceValue(func() error {
		return errors.Join(closeRegistry(), audit.Collect(base, filepath.Join(dir, audit.AgentEvidence), policy))
	}), nil
}
