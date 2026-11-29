package gate

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"automagik.si/lmark/internal/app"
	"automagik.si/lmark/internal/audit"
	"automagik.si/lmark/internal/jail"
	"automagik.si/lmark/internal/sandbox"
	"automagik.si/lmark/internal/taskmanifest"
)

const AgentRegistryPort = 18550
const AgentRegistryEvidence = audit.AgentDirectory + "/registry"
const NetworkReceipt = "network.json"

const (
	agentModelSocket    = "/lmark-model.sock"
	agentRegistrySocket = "/lmark-registry.sock"
	agentReceiptSocket  = "/lmark-network-receipt.sock"
)

var AgentSockets = []string{agentModelSocket, agentRegistrySocket, agentReceiptSocket}

type networkReceipt struct {
	Policy string          `json:"policy"`
	Phase  string          `json:"phase"`
	Kernel sandbox.Network `json:"kernel"`
	Ports  map[string]int  `json:"loopback_forwarders"`
	Valid  bool            `json:"valid"`
}

// StartAgentRoutes pins the only two application paths through the private
// namespace. Socket paths and all evidence stay in controller-owned storage.
func StartAgentRoutes(runDir, runID, phase string, j jail.Jail, modelPort int) (setup []string, wrap func([]string) []string, finish func(time.Time) error, err error) {
	dir := filepath.Join(runDir, AgentRegistryEvidence)
	logDir := filepath.Join(runDir, audit.AgentDirectory)
	logName := filepath.Base(audit.AgentRegistryLog)
	sumName := filepath.Base(audit.AgentRegistrySummary)
	if phase != "agent" {
		dir = filepath.Join(dir, phase)
		logDir, logName, sumName = dir, "legacy.network.log", "legacy.observer.json"
	}
	if err := audit.OutsideMounts(dir, j, nil); err != nil {
		return nil, nil, nil, err
	}
	if err := os.MkdirAll(logDir, 0o700); err != nil {
		return nil, nil, nil, err
	}
	// Keep the pathname short enough for sockaddr_un even when the run
	// store is nested. The directory is mode 0700 and outside all mounts.
	sockets, err := os.MkdirTemp("/tmp", "lmark-routes-")
	if err != nil {
		return nil, nil, nil, err
	}
	var listeners []*net.UnixListener
	defer func() {
		if err != nil {
			for _, l := range listeners {
				l.Close()
			}
			os.Remove(sockets)
		}
	}()
	for i, target := range AgentSockets {
		path := filepath.Join(sockets, strconv.Itoa(i))
		l, listenErr := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
		if listenErr != nil {
			return nil, nil, nil, listenErr
		}
		listeners = append(listeners, l)
		setup = append(setup, "--ro-bind", path, target)
	}
	log, err := os.OpenFile(filepath.Join(logDir, logName), os.O_CREATE|os.O_EXCL|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, nil, nil, err
	}
	evidence, err := openRegistryEvidence(dir, runID, phase, phase != "agent")
	if err != nil {
		log.Close()
		return nil, nil, nil, err
	}
	model, registry, receipt := listeners[0], listeners[1], listeners[2]
	go app.Relay(model, func() (net.Conn, error) {
		return net.DialTimeout("tcp4", app.LoopbackAddr(modelPort), time.Second)
	})
	proxy := serveRegistryWith(registry, log, evidence, nil)
	receiptDone := make(chan error, 1)
	go func() {
		receiptDone <- receiveNetworkReceipt(receipt, dir, phase, modelPort, j.RegistryPort)
	}()
	wrap = func(inner []string) []string {
		return append([]string{jail.LmarkIn, "gate-worker", "agent-network", strconv.Itoa(modelPort), strconv.Itoa(j.RegistryPort)}, inner...)
	}
	finish = func(t0 time.Time) error {
		receipt.Close()
		model.Close()
		receiptErr := <-receiptDone
		stopErr := proxy.stopAccepting()
		var findingErr error
		if phase == "agent" {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second*30)
			findingErr = proxy.writeSupplyFindings(ctx, packageLock{}, nil, t0)
			cancel()
		}
		counts, _, proxyErr := proxy.close()
		if proxyErr != nil {
			counts.Gap++
		}
		return errors.Join(receiptErr, stopErr, proxyErr, findingErr, os.Remove(sockets),
			taskmanifest.WriteJSON(filepath.Join(logDir, sumName), counts))
	}
	return setup, wrap, finish, nil
}

func receiveNetworkReceipt(l *net.UnixListener, dir, phase string, model, registry int) error {
	defer l.Close()
	_ = l.SetDeadline(time.Now().Add(time.Minute))
	c, err := l.AcceptUnix()
	if err != nil {
		return fmt.Errorf("sandbox network receipt: %w", err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	raw, err := c.SyscallConn()
	if err != nil {
		return err
	}
	var cred *syscall.Ucred
	var credErr error
	err = raw.Control(func(fd uintptr) {
		cred, credErr = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	})
	if err := errors.Join(err, credErr); err != nil {
		return err
	}
	observed, err := sandbox.ObserveNetwork(int(cred.Pid))
	if err != nil {
		return err
	}
	if err := observed.VerifyLoopback(); err != nil {
		return err
	}
	receipt := networkReceipt{Policy: sandbox.AgentNetworkPolicy, Phase: phase, Kernel: observed,
		Ports: map[string]int{"model": model, "registry": registry}, Valid: true}
	if err := taskmanifest.WriteJSON(filepath.Join(dir, NetworkReceipt), receipt); err != nil {
		return err
	}
	_, err = c.Write([]byte{1})
	return err
}
