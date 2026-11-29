package gate

import (
	"errors"
	"net"
	"os"
	"path/filepath"

	"automagik.si/lmark/internal/app"
	"automagik.si/lmark/internal/audit"
	"automagik.si/lmark/internal/taskmanifest"
)

// StartAgentRegistry exposes the same constrained npm proxy to the timed
// bubblewrap jail. The controller owns the log and the listener.
func StartAgentRegistry(dir string) (int, func() error, error) {
	for port := 18550; port <= 18599; port++ {
		l, err := net.Listen("tcp4", app.LoopbackAddr(port))
		if err != nil {
			continue
		}
		log, err := os.OpenFile(filepath.Join(dir, filepath.Base(audit.AgentRegistryLog)), os.O_CREATE|os.O_EXCL|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			l.Close()
			return 0, nil, err
		}
		proxy := serveRegistry(l, log)
		return port, func() error {
			counts, _, err := proxy.close()
			if err != nil {
				counts.Gap++
			}
			return errors.Join(err, taskmanifest.WriteJSON(filepath.Join(dir, filepath.Base(audit.AgentRegistrySummary)), counts))
		}, nil
	}
	return 0, nil, errors.New("no timed registry proxy port available")
}
