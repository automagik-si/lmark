package audit

import (
	"regexp"
	"strconv"
	"strings"
)

type SocketPolicy struct {
	TCP     []int
	Unix    []string
	Browser bool
}

var traceCall = regexp.MustCompile(`^([a-z0-9_]+)\(`)
var socketAddr = regexp.MustCompile(`sa_family=(AF_[A-Z0-9_]+)([^}]*)(?:}|$)`)
var inetPort = regexp.MustCompile(`sin6?_port=htons\(([0-9]+)\)`)
var unixPath = regexp.MustCompile(`sun_path="([^"]*)"`)

func (p SocketPolicy) destination(family, details string) (string, bool) {
	switch family {
	case "AF_UNSPEC", "AF_NETLINK":
		return "kernel-local", true
	case "AF_UNIX":
		m := unixPath.FindStringSubmatch(details)
		if len(m) > 1 {
			for _, path := range p.Unix {
				if m[1] == path {
					return "unix-bridge", true
				}
			}
		}
		return "unix", false
	case "AF_INET", "AF_INET6":
		m := inetPort.FindStringSubmatch(details)
		if len(m) < 2 {
			return "unparsed", false
		}
		local := strings.Contains(details, `"127.0.0.1"`) || strings.Contains(details, `"::1"`) ||
			strings.Contains(details, `"::ffff:127.0.0.1"`)
		if local {
			for _, port := range p.TCP {
				if m[1] == strconv.Itoa(port) {
					return "permitted-loopback", true
				}
			}
			return "other-loopback", false
		}
		return "non-loopback", false
	default:
		return "other-family", false
	}
}

func InspectNetworkLine(line string, policy SocketPolicy, emit func(string, string, bool)) {
	call := traceCall.FindStringSubmatch(line)
	if len(call) == 0 {
		return
	}
	switch call[1] {
	case "io_uring_setup":
		// libuv probes io_uring even for filesystem operations. A denied
		// setup creates no ring and cannot submit or hide a network attempt.
		if !strings.Contains(line, " = -1 EPERM") && !strings.Contains(line, " = -1 ENOSYS") {
			emit(call[1], "unparsed", false)
		}
	case "socket", "socketpair":
		allowed := false
		for _, family := range []string{"AF_UNIX", "AF_INET", "AF_INET6", "AF_NETLINK"} {
			if strings.HasPrefix(line, call[1]+"("+family+",") {
				allowed = true
				break
			}
		}
		if !allowed {
			emit(call[1], "other-family", false)
		}
	case "connect", "sendto", "sendmsg", "sendmmsg":
		destinations := socketAddr.FindAllStringSubmatch(line, -1)
		if len(destinations) == 0 && (strings.Contains(line, ", NULL,") || strings.Contains(line, "msg_name=NULL") ||
			strings.Contains(line, "ENOTSOCK")) {
			return
		}
		if len(destinations) == 0 {
			emit(call[1], "unparsed", false)
		}
		for _, dest := range destinations {
			class, allowed := policy.destination(dest[1], dest[2])
			// The trusted browser's libc probes its own unavailable local name
			// service socket before consulting hosts. No service is mounted there.
			if policy.Browser && dest[1] == "AF_UNIX" && strings.Contains(dest[2], `sun_path="/var/run/nscd/socket"`) &&
				strings.Contains(line, " = -1 ENOENT") {
				class, allowed = "browser-local-name-service", true
			}
			emit(call[1], class, allowed)
		}
	}
}
