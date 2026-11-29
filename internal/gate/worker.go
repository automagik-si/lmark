package gate

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"time"

	"automagik.si/lmark/internal/app"
)

const browserSite = "/gate-site.sock"
const browserCDP = "/gate-cdp.sock"

func unixDial(path string) (net.Conn, error) {
	return net.DialTimeout("unix", path, time.Second)
}

// Worker runs only the small in-namespace forwarding and launch helpers.
func Worker(args []string) error {
	if len(args) >= 4 && args[0] == "agent-network" {
		return agentNetworkWorker(args[1:3], args[3:])
	}
	if len(args) == 3 && args[0] == "install" {
		port, err := strconv.Atoi(args[1])
		if err != nil || port < 1 || port > 65535 {
			return errors.New("invalid install proxy port")
		}
		l, err := net.Listen("tcp4", app.LoopbackAddr(port))
		if err != nil {
			return err
		}
		defer l.Close()
		go app.Relay(l, func() (net.Conn, error) { return unixDial(registrySocket) })
		cmd := exec.Command("/bin/bash", "-c", args[2])
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		return cmd.Run()
	}
	if len(args) == 3 && args[0] == "browser" {
		port, err := strconv.Atoi(args[2])
		if err != nil || port < 1 || port > 65535 {
			return errors.New("invalid browser serve port")
		}
		return browserWorker(args[1], port)
	}
	return errors.New("invalid gate worker arguments")
}

func browserWorker(chrome string, port int) error {
	l, err := net.Listen("tcp4", app.LoopbackAddr(port))
	if err != nil {
		return err
	}
	defer l.Close()
	go app.Relay(l, func() (net.Conn, error) { return unixDial(browserSite) })
	remote, err := unixDial(browserCDP)
	if err != nil {
		return err
	}
	defer remote.Close()

	readCommand, sendCommand, err := os.Pipe()
	if err != nil {
		return err
	}
	defer sendCommand.Close()
	readReply, sendReply, err := os.Pipe()
	if err != nil {
		readCommand.Close()
		return err
	}
	defer readReply.Close()
	cmd := exec.Command(chrome,
		"--headless=new", "--no-sandbox", "--disable-gpu", "--disable-dev-shm-usage",
		"--remote-debugging-pipe", "--user-data-dir=/home/bench/profile",
		"--no-startup-window", "--no-first-run", "--no-default-browser-check",
		"--disable-background-networking", "--disable-component-update", "--disable-sync",
		"--disable-async-dns", "--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1",
		"--disable-component-extensions-with-background-pages",
		"--disable-default-apps", "--disable-extensions", "--disable-domain-reliability",
		"--disable-client-side-phishing-detection", "--disable-breakpad", "--disable-crash-reporter",
		"--disable-features=MediaRouter,OptimizationHints,Translate,AutofillServerCommunication,DnsOverHttps,DnsOverHttpsUpgrade,UseDnsHttpsSvcb,UseDnsHttpsSvcbAlpn",
		"--no-proxy-server", "--force-device-scale-factor=1", "--mute-audio")
	cmd.ExtraFiles = []*os.File{readCommand, sendReply}
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.Env = append(os.Environ(), "DBUS_SESSION_BUS_ADDRESS=disabled:", "DBUS_SYSTEM_BUS_ADDRESS=disabled:")
	err = cmd.Start()
	readCommand.Close()
	sendReply.Close()
	if err != nil {
		return fmt.Errorf("launch Chromium: %w", err)
	}
	go func() { io.Copy(sendCommand, remote); sendCommand.Close() }()
	go io.Copy(remote, readReply)
	return cmd.Wait()
}

// agentNetworkWorker sets up the loopback endpoints before running the agent.
// The host reads the worker's kernel namespace using the receipt socket's peer credentials.
func agentNetworkWorker(ports, program []string) error {
	for i, path := range []string{agentModelSocket, agentRegistrySocket} {
		port, err := strconv.Atoi(ports[i])
		if err != nil || port < 1 || port > 65535 {
			return errors.New("invalid agent forwarder port")
		}
		l, err := net.Listen("tcp4", app.LoopbackAddr(port))
		if err != nil {
			return err
		}
		defer l.Close()
		go app.Relay(l, func() (net.Conn, error) { return unixDial(path) })
	}
	control, err := unixDial(agentReceiptSocket)
	if err != nil {
		return err
	}
	_ = control.SetReadDeadline(time.Now().Add(10 * time.Second))
	var ack [1]byte
	_, err = io.ReadFull(control, ack[:])
	control.Close()
	if err != nil || ack[0] != 1 {
		return errors.New("controller could not verify the agent network")
	}
	cmd := exec.Command(program[0], program[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}
