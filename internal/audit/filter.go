package audit

import (
	"encoding/binary"
	"io"
	"syscall"
)

// SocketFilter prevents escapes through socket families that do not obey a network
// namespace, plus io_uring, whose network operations are invisible to syscall tracing.
func SocketFilter(w io.Writer, browser bool) error {
	const (
		loadWord     = 0x20
		equals       = 0x15
		bitsSet      = 0x45
		ret          = 0x06
		archAMD64    = 0xc000003e
		allow        = 0x7fff0000
		deny         = 0x00050001
		ioUringSetup = 425
	)
	filter := []syscall.SockFilter{
		{Code: loadWord, K: 4}, // seccomp_data.arch
		{Code: equals, Jf: 11, K: archAMD64},
		{Code: loadWord, K: 0},                // seccomp_data.nr
		{Code: bitsSet, Jt: 9, K: 0x40000000}, // x32 ABI
		{Code: equals, Jt: 8, K: ioUringSetup},
		{Code: equals, Jt: 1, K: syscall.SYS_SOCKET},
		{Code: equals, Jf: 5, K: syscall.SYS_SOCKETPAIR},
		{Code: loadWord, K: 16}, // seccomp_data.args[0]
		{Code: equals, Jt: 3, K: syscall.AF_UNIX},
		{Code: equals, Jt: 2, K: syscall.AF_INET},
		{Code: equals, Jt: 1, K: syscall.AF_INET6},
		{Code: equals, Jf: 1, K: syscall.AF_NETLINK},
		{Code: ret, K: allow},
		{Code: ret, K: deny},
	}
	if browser {
		// Chromium probes IPv6 reachability with UDP even when the gate uses
		// an IPv4 literal. Keep IPv6 datagrams unavailable to the browser.
		const and = 0x54
		ipv6Datagrams := []syscall.SockFilter{
			{Code: loadWord, K: 0},
			{Code: equals, Jf: 6, K: syscall.SYS_SOCKET},
			{Code: loadWord, K: 16},
			{Code: equals, Jf: 4, K: syscall.AF_INET6},
			{Code: loadWord, K: 24},
			{Code: and, K: 0xf},
			{Code: equals, Jf: 1, K: syscall.SOCK_DGRAM},
			{Code: ret, K: 0x00050000 | uint32(syscall.EAFNOSUPPORT)},
		}
		filter = append(ipv6Datagrams, filter...)
	}
	return binary.Write(w, binary.LittleEndian, filter)
}
