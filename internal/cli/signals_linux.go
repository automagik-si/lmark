//go:build linux

package cli

import (
	"os"
	"syscall"
)

func shutdownSignals() []os.Signal {
	// Handle interactive (SIGINT), container/orchestrator (SIGTERM),
	// LXC/Incus SysVinit (SIGPWR), BusyBox/Alpine (SIGUSR1, SIGUSR2),
	// and systemd (SIGRTMIN+3 = 37) shutdown signals.
	return []os.Signal{
		os.Interrupt,
		syscall.SIGTERM,
		syscall.SIGPWR,
		syscall.SIGUSR1,
		syscall.SIGUSR2,
		syscall.Signal(37),
	}
}
