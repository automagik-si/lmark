package sandbox

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const AgentNetworkPolicy = "agent-loopback/1"

// Network is a controller read of the kernel view for a sandbox process.
type Network struct {
	Namespace string   `json:"namespace"`
	Devices   []string `json:"devices"`
	IPv4      []string `json:"ipv4_routes"`
	IPv6      []string `json:"ipv6_routes"`
	Abstract  []string `json:"abstract_sockets"`
}

func ObserveNetwork(pid int) (Network, error) {
	base := fmt.Sprintf("/proc/%d", pid)
	var n Network
	var err error
	n.Namespace, err = os.Readlink(filepath.Join(base, "ns/net"))
	if err != nil {
		return n, err
	}
	read := func(name string) ([]string, error) {
		data, err := os.ReadFile(filepath.Join(base, "net", name))
		if err != nil {
			return nil, err
		}
		return strings.Split(strings.TrimSpace(string(data)), "\n"), nil
	}
	dev, err := read("dev")
	if err != nil || len(dev) < 3 {
		return n, errors.New("network device readback unavailable")
	}
	for _, row := range dev[2:] {
		name, _, _ := strings.Cut(row, ":")
		n.Devices = append(n.Devices, strings.TrimSpace(name))
	}
	v4, err := read("route")
	if err != nil {
		return n, err
	}
	n.IPv4 = append([]string{}, v4[1:]...)
	v6, err := read("ipv6_route")
	if err != nil {
		return n, err
	}
	n.IPv6 = append([]string{}, v6...)
	unix, err := read("unix")
	if err != nil {
		return n, err
	}
	n.Abstract = []string{}
	for _, row := range unix[1:] {
		if fields := strings.Fields(row); len(fields) >= 8 && strings.HasPrefix(fields[7], "@") {
			n.Abstract = append(n.Abstract, fields[7])
		}
	}
	return n, nil
}

func (n Network) VerifyLoopback() error {
	host, err := os.Readlink("/proc/self/ns/net")
	if err != nil || n.Namespace == "" || n.Namespace == host {
		return errors.New("private network namespace could not be confirmed")
	}
	if len(n.Devices) != 1 || n.Devices[0] != "lo" || len(n.IPv4) != 0 {
		return errors.New("unexpected devices or IPv4 routes in the network namespace")
	}
	for _, row := range n.IPv6 {
		fields := strings.Fields(row)
		if len(fields) == 0 {
			continue
		}
		// ::1 is local. The kernel also lists an unreachable default
		// placeholder (RTF_REJECT) on lo in otherwise empty tables.
		if len(fields) != 10 || fields[9] != "lo" ||
			!(fields[0] == "00000000000000000000000000000001" && fields[1] == "80" ||
				fields[0] == strings.Repeat("0", 32) && fields[1] == "00" && fields[8] == "00200200") {
			return errors.New("unexpected IPv6 route in the network namespace")
		}
	}
	if len(n.Abstract) != 0 {
		return errors.New("unexpected abstract sockets at sandbox entry")
	}
	return nil
}
