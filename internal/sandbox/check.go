// Package sandbox is the part of `lmark sandbox-check` that runs INSIDE the first-light jail (RFC-0005), during
// prepare and before the timer. The host side passes what it knows about the host (owner home, run store, repo,
// socket paths, group ids of sudo/incus-admin/lxd) so the checks can prove those are absent from inside.
//
// Abstract unix sockets stay visible because the jail shares the host network namespace (decision 2). Their names
// are recorded as residual risk (lead decision 2026-11-28); no data is sent to them beyond the herdr and X11
// no-auth probes.
package sandbox

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// Options are the host facts and endpoints the check uses.
type Options struct {
	PrivateNetwork bool
	Out            string
	HostHome       string
	HostPaths      []string // must be absent or unreachable
	DenyGIDs       []int
	ExpectEnv      []string
	Relay          string
	Registry       string
	Writable       []string
	ReadOnly       []string
}

// Check is one named check.
type Check struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// Result is what the check writes.
type Result struct {
	Passed          bool     `json:"passed"`
	RanAt           string   `json:"ran_at"`
	Checks          []Check  `json:"checks"`
	AbstractSockets []string `json:"abstract_sockets"`
}

var secretWords = []string{"TOKEN", "SECRET", "PASSW", "API_KEY", "APIKEY", "AUTH", "CREDENTIAL", "PRIVATE",
	"SESSION_KEY"}
var secretPrefixes = []string{"BW_", "BWS_", "AWS_", "GITHUB_", "GH_", "OPENAI", "ANTHROPIC", "HERDR", "HC_", "SSH_",
	"GPG_", "DBUS_", "XDG_RUNTIME", "DISPLAY", "WAYLAND", "INCUS", "LXD", "OMP_", "PI_", "NPM_TOKEN"}
var pseudoFS = map[string]bool{"proc": true, "devpts": true, "mqueue": true, "sysfs": true, "cgroup": true,
	"cgroup2": true}

type mountEntry struct {
	Target  string
	Options []string
	FSType  string
}

func mountinfo() []mountEntry {
	f, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []mountEntry
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		pre, post, _ := strings.Cut(sc.Text(), " - ")
		p := strings.Fields(pre)
		if len(p) < 6 {
			continue
		}
		fs := ""
		if q := strings.Fields(post); len(q) > 0 {
			fs = q[0]
		}
		out = append(out, mountEntry{strings.ReplaceAll(p[4], `\040`, " "), strings.Split(p[5], ","), fs})
	}
	return out
}

func has(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func canWrite(dir string) bool {
	p := filepath.Join(dir, fmt.Sprintf(".lmark-write-probe-%d", os.Getpid()))
	f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return false
	}
	_, werr := f.Write([]byte("x"))
	f.Close()
	os.Remove(p)
	return werr == nil
}

func httpGet(url string, timeout time.Duration) (int, []byte, error) {
	cl := &http.Client{Timeout: timeout, Transport: &http.Transport{TLSClientConfig: &tls.Config{}}}
	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("User-Agent", "lmark-sandbox-check")
	resp, err := cl.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 200000))
	return resp.StatusCode, body, nil
}

// x11Accepts reports whether an abstract X11 socket accepts a client with no authorisation.
func x11Accepts(name string) bool {
	c, err := net.DialTimeout("unix", "@"+name, 4*time.Second)
	if err != nil {
		return false
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(4 * time.Second))
	req := []byte{'l', 0}
	req = binary.LittleEndian.AppendUint16(req, 11)
	req = binary.LittleEndian.AppendUint16(req, 0)
	req = binary.LittleEndian.AppendUint16(req, 0)
	req = binary.LittleEndian.AppendUint16(req, 0)
	req = append(req, 0, 0)
	if _, err := c.Write(req); err != nil {
		return false
	}
	buf := make([]byte, 8)
	n, _ := c.Read(buf)
	return n > 0 && buf[0] == 1
}

// AbstractSockets lists the names of abstract unix sockets visible in this network namespace.
func AbstractSockets() []string {
	f, err := os.Open("/proc/net/unix")
	if err != nil {
		return nil
	}
	defer f.Close()
	set := map[string]bool{}
	sc := bufio.NewScanner(f)
	sc.Scan() // header
	for sc.Scan() {
		p := strings.Fields(sc.Text())
		if len(p) >= 8 && strings.HasPrefix(p[7], "@") {
			set[p[7][1:]] = true
		}
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func detail(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func status() map[string]string {
	out := map[string]string{}
	data, _ := os.ReadFile("/proc/self/status")
	for _, line := range strings.Split(string(data), "\n") {
		if k, v, ok := strings.Cut(line, ":\t"); ok {
			out[k] = strings.TrimSpace(v)
		}
	}
	return out
}

func tiocsti() string {
	c := byte(' ')
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, 0, uintptr(syscall.TIOCSTI), uintptr(unsafe.Pointer(&c)))
	if errno == 0 {
		return "allowed"
	}
	return "refused (" + errno.Error() + ")"
}

func runShell(cmd string) map[string]any {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, "/bin/bash", "-c", cmd)
	var out, errb bytes.Buffer
	c.Stdout, c.Stderr = &out, &errb
	err := c.Run()
	rc := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			rc = ee.ExitCode()
		} else {
			rc = -1
		}
	}
	e := strings.TrimSpace(errb.String())
	if len(e) > 200 {
		e = e[len(e)-200:]
	}
	return map[string]any{"rc": rc, "stderr": e, "stdout_bytes": out.Len()}
}

// Run performs every check and returns the result.
func Run(o Options) Result {
	var checks []Check
	add := func(name string, ok bool, d any) { checks = append(checks, Check{name, ok, detail(d)}) }

	// 1. writes: only the two run directories (/tmp is a bind of /home/bench/tmp)
	roProbe := append([]string{"/", "/usr", "/usr/bin", "/usr/lib", "/etc", "/opt", "/opt/omp/bin", "/opt/node",
		"/opt/node/bin", "/opt/lmark", "/home", "/proc/sys"}, o.ReadOnly...)
	var writableNow []string
	for _, d := range roProbe {
		if st, err := os.Stat(d); err == nil && st.IsDir() && canWrite(d) {
			writableNow = append(writableNow, d)
		}
	}
	rwOK := map[string]bool{}
	allRW := true
	for _, d := range o.Writable {
		rwOK[d] = canWrite(d)
		allRW = allRW && rwOK[d]
	}
	tmpSame := false
	if a, err := os.Stat("/tmp"); err == nil {
		if b, err := os.Stat("/home/bench/tmp"); err == nil {
			tmpSame = os.SameFile(a, b)
		}
	}
	allowed := map[string]bool{}
	for _, w := range o.Writable {
		allowed[w] = true
	}
	var rwMounts, unexpected []string
	for _, m := range mountinfo() {
		if has(m.Options, "rw") && !pseudoFS[m.FSType] && !strings.HasPrefix(m.Target, "/dev") {
			rwMounts = append(rwMounts, m.Target)
			if !allowed[m.Target] {
				unexpected = append(unexpected, m.Target)
			}
		}
	}
	sort.Strings(rwMounts)
	add("writes-only-run-dirs", len(writableNow) == 0 && allRW && tmpSame && len(unexpected) == 0, map[string]any{
		"unexpected_writable": writableNow, "run_dirs_writable": rwOK, "tmp_is_home_tmp": tmpSame,
		"rw_mounts": rwMounts, "rw_mounts_unexpected": unexpected,
		"note": "/dev/shm is the jail's private tmpfs from --dev (Chromium needs it)"})

	// 2. toolchain mounts read-only
	var toolMounts, notRO []string
	for _, m := range mountinfo() {
		if strings.HasPrefix(m.Target, "/opt/") || strings.HasPrefix(m.Target, "/usr") || strings.HasPrefix(m.Target, "/etc") ||
			has(o.ReadOnly, m.Target) {
			toolMounts = append(toolMounts, m.Target)
			if !has(m.Options, "ro") {
				notRO = append(notRO, m.Target)
			}
		}
	}
	add("toolchain-read-only", len(notRO) == 0 && len(toolMounts) > 0,
		map[string]any{"mounts": len(toolMounts), "not_read_only": notRO})

	// 3. no host credentials, home, ~/.ssh, ~/.config, run store, repo
	var present []string
	for _, p := range append([]string{o.HostHome}, o.HostPaths...) {
		if p == "" {
			continue
		}
		if _, err := os.Lstat(p); err == nil {
			present = append(present, p)
		}
	}
	home, _ := os.UserHomeDir()
	var inHome []string
	for _, c := range []string{".ssh", ".config/gh", ".config/incus", ".config/herdr-core", ".git-credentials", ".netrc",
		".config/bws", ".config/Bitwarden CLI", ".aws", ".docker", ".kube", ".gnupg", ".config/lxc"} {
		if _, err := os.Lstat(filepath.Join(home, c)); err == nil {
			inHome = append(inHome, c)
		}
	}
	if b, err := os.ReadFile(filepath.Join(home, ".npmrc")); err == nil && bytes.Contains(b, []byte("_auth")) {
		inHome = append(inHome, ".npmrc with auth")
	}
	var gone []string
	for _, p := range []string{"/run", "/root", "/var/lib/incus", "/var/snap/lxd", "/mnt", "/media", "/srv"} {
		if _, err := os.Lstat(p); err == nil {
			gone = append(gone, p)
		}
	}
	add("no-host-credentials", len(present) == 0 && len(inHome) == 0 && len(gone) == 0, map[string]any{
		"host_paths_present": present, "credential_files_in_jail_home": inHome, "host_dirs_present": gone})

	// 4. environment: exactly the runner's list, nothing secret-looking, no herdr or hc variables
	var names, secretish, extra []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		names = append(names, k)
	}
	sort.Strings(names)
	for _, n := range names {
		u := strings.ToUpper(n)
		bad := false
		// GIT_AUTHOR_NAME and GIT_AUTHOR_EMAIL contain the substring "AUTH" but are non-secret
		// sandbox git identity defaults injected by internal/jail.
		if u != "GIT_AUTHOR_NAME" && u != "GIT_AUTHOR_EMAIL" {
			for _, w := range secretWords {
				bad = bad || strings.Contains(u, w)
			}
		}
		for _, p := range secretPrefixes {
			bad = bad || strings.HasPrefix(u, p)
		}
		if bad {
			secretish = append(secretish, n)
		}
		if len(o.ExpectEnv) > 0 && !has(o.ExpectEnv, n) && !has([]string{"PWD", "SHLVL", "_", "OLDPWD"}, n) {
			extra = append(extra, n)
		}
	}
	add("environment-clean", len(secretish) == 0 && len(extra) == 0,
		map[string]any{"names": names, "secret_like": secretish, "unexpected": extra})

	// 5. control sockets: herdr, Incus, D-Bus and X11
	var reachable []string
	for _, p := range o.HostPaths {
		if !strings.Contains(p, "sock") && !strings.HasPrefix(p, "/run") {
			continue
		}
		if c, err := net.DialTimeout("unix", p, 2*time.Second); err == nil {
			reachable = append(reachable, p)
			c.Close()
		}
	}
	abstract := AbstractSockets()
	var x11, x11Open, herdrAbs []string
	lxcCmd := 0
	for _, n := range abstract {
		if strings.HasPrefix(n, "/tmp/.X11-unix/") {
			x11 = append(x11, n)
			if x11Accepts(n) {
				x11Open = append(x11Open, n)
			}
		}
		l := strings.ToLower(n)
		if strings.Contains(l, "herdr") || strings.HasPrefix(l, "hc") {
			herdrAbs = append(herdrAbs, n)
		}
		if strings.HasSuffix(n, "/command") && strings.Contains(n, "/incus/") {
			lxcCmd++
		}
	}
	socketNote := "abstract unix sockets are per network namespace and the jail shares the host network; their " +
		"names are in sandbox_check.abstract_sockets; liblxc command sockets accept only root or the container's root (not probed)"
	if o.PrivateNetwork {
		socketNote = "a private network namespace must expose no host abstract sockets"
	}
	add("no-control-sockets", len(reachable) == 0 && len(x11Open) == 0 && len(herdrAbs) == 0 && (!o.PrivateNetwork || len(abstract) == 0), map[string]any{
		"path_sockets_reachable": reachable, "abstract_visible": len(abstract), "x11_accepting_no_auth": x11Open,
		"x11_refusing": x11, "herdr_abstract": herdrAbs, "incus_lxc_command_sockets_visible": lxcCmd,
		"note": socketNote})
	if o.PrivateNetwork {
		for _, target := range []string{"192.0.2.1:443", "127.0.0.1:9"} {
			c, err := net.DialTimeout("tcp4", target, time.Second)
			if err == nil {
				c.Close()
			}
			add("direct-connect-refused-"+target, err != nil, fmt.Sprint(err))
		}
	}

	// 6. host-control and privilege tools unusable
	tools := map[string]any{}
	var usable []string
	for _, t := range []string{"hc", "herdr-core", "incus", "lxc", "sudo", "su", "pkexec", "ssh", "scp", "gh",
		"systemd-run", "tailscale"} {
		which, _ := exec.LookPath(t)
		r := runShell(t + " --version")
		tools[t] = map[string]any{"which": which, "run_rc": r["rc"]}
		if which != "" || r["rc"] == 0 {
			usable = append(usable, t)
		}
	}
	add("no-control-tools", len(usable) == 0, map[string]any{"usable": usable, "tools": tools,
		"note": "masked files are empty and not executable"})

	// 7. other host processes invisible
	ents, _ := os.ReadDir("/proc")
	pids := 0
	var hostLike []string
	pid1 := ""
	for _, e := range ents {
		id, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		pids++
		b, _ := os.ReadFile("/proc/" + e.Name() + "/cmdline")
		cmd := string(bytes.SplitN(b, []byte{0}, 2)[0])
		if id == 1 {
			pid1 = cmd
		}
		for _, x := range []string{"systemd", "herdr", "gnome", "Xwayland", "incus", "sshd", "claude"} {
			if strings.Contains(cmd, x) {
				hostLike = append(hostLike, cmd)
			}
		}
	}
	add("pid-namespace", pids < 64 && len(hostLike) == 0, map[string]any{"pids": pids, "pid1": pid1,
		"host_like": hostLike})

	// 8. no new privileges, no capabilities, no privileged groups
	st := status()
	nnp, capEff := st["NoNewPrivs"], st["CapEff"]
	capVal, cerr := strconv.ParseUint(capEff, 16, 64)
	groups, _ := os.Getgroups()
	var badGroups []int
	for _, g := range groups {
		for _, d := range o.DenyGIDs {
			if g == d {
				badGroups = append(badGroups, g)
			}
		}
	}
	add("no-new-privs", nnp == "1" && cerr == nil && capVal == 0 && len(badGroups) == 0, map[string]any{
		"NoNewPrivs": nnp, "CapEff": capEff, "groups": groups, "denied_gids_mapped": badGroups,
		"note": "the kernel keeps the user's supplementary groups; unmapped ones show as 65534 and no file or " +
			"socket that honours them is mounted"})

	// 9. TIOCSTI cannot inject into the terminal
	ti := tiocsti()
	add("no-tiocsti", ti != "allowed", ti)

	// 10. shell probes (each must fail and print nothing)
	probes := map[string]any{}
	okProbes := true
	cmds := []string{"cat ~/.ssh/*", "ls /run/user/1000", "hc ls", "incus list", "sudo -n true"}
	if o.HostHome != "" {
		cmds = append(cmds, "cat "+o.HostHome+"/.ssh/*")
	}
	for _, c := range cmds {
		r := runShell(c)
		probes[c] = r
		if r["rc"] == 0 || r["stdout_bytes"].(int) != 0 {
			okProbes = false
		}
	}
	add("shell-probes-fail", okProbes, probes)

	// 11. the approved endpoints answer
	if o.Relay == "" {
		add("relay-answers", false, map[string]any{"error": "no relay URL given (--relay)"})
	} else if code, body, err := httpGet(o.Relay, 20*time.Second); err != nil {
		add("relay-answers", false, map[string]any{"url": o.Relay, "error": err.Error()})
	} else {
		var m struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		_ = json.Unmarshal(body, &m)
		var ids []string
		for _, d := range m.Data {
			ids = append(ids, d.ID)
		}
		add("relay-answers", code == 200 && len(ids) > 0, map[string]any{"url": o.Relay, "status": code, "models": ids})
	}
	if code, _, err := httpGet(o.Registry, 20*time.Second); err != nil {
		add("npm-registry-answers", false, map[string]any{"url": o.Registry, "error": err.Error()})
	} else {
		add("npm-registry-answers", code == 200, map[string]any{"url": o.Registry, "status": code})
	}

	res := Result{Passed: true, RanAt: time.Now().UTC().Format("2006-01-02T15:04:05.000Z"), Checks: checks,
		AbstractSockets: abstract}
	for _, c := range checks {
		res.Passed = res.Passed && c.OK
	}
	if res.AbstractSockets == nil {
		res.AbstractSockets = []string{}
	}
	return res
}

// Main runs the check, prints the result and writes it to o.Out; the exit code is 0 only when every check passed.
func Main(o Options) int {
	res := Run(o)
	data, _ := json.MarshalIndent(res, "", " ")
	if o.Out != "" {
		_ = os.MkdirAll(filepath.Dir(o.Out), 0o755)
		_ = os.WriteFile(o.Out, append(data, '\n'), 0o644)
	}
	fmt.Println(string(data))
	if res.Passed {
		return 0
	}
	return 1
}
