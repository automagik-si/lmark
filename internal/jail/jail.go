// Package jail builds the first-light bubblewrap jail (RFC-0005 "First light on the build host").
//
// The jail starts from an empty tmpfs root, remounted read-only at the end, with read-only binds of only the parts of
// /usr and /etc the toolchain needs, the pinned omp binary, Node, the Playwright Chromium build and the lmark binary
// itself (the sandbox check and the null agent run from it). Two directories are writable: the run workspace
// (/work) and the per-run profile home (/home/bench, which also holds /tmp, caches and the npm cache). /work/brand
// is bound read-only over the workspace copy (RFC-0004 section 1). Everything else of the host stays out: the
// owner's home, ~/.config, ~/.ssh, /run (herdr, Incus, D-Bus and other sockets), the run store, the repo and other
// jails. The environment is cleared and rebuilt from a fixed list. bwrap always sets no_new_privs.
package jail

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Paths inside the jail.
const (
	HomeIn     = "/home/bench"
	WorkIn     = "/work"
	OmpIn      = "/opt/omp/bin/omp"
	NodeIn     = "/opt/node"
	PlaywIn    = "/opt/ms-playwright"
	LmarkIn    = "/opt/lmark/lmark"
	Hostname   = "lmark-jail"
	Term       = "xterm-256color"
	ProfileArg = "bench" // omp --profile takes a name; the profile lives at $HOME/.omp/profiles/<name>/agent
)

var usrDirs = []string{"bin", "sbin", "lib", "lib64", "libexec", "share", "include"}

var etcReadOnly = []string{
	"ssl", "ca-certificates", "alternatives", "ld.so.cache", "ld.so.conf", "ld.so.conf.d", "localtime", "timezone",
	"nsswitch.conf", "host.conf", "gai.conf", "protocols", "services", "mime.types", "os-release", "lsb-release",
	"fonts", "terminfo", "inputrc", "bash.bashrc", "profile", "gitconfig", "python3",
}

// Masked are privilege helpers and host-control clients. Their resolved files under /usr are covered with an
// empty, non-executable file (masking the symlink path fails: sudo is a symlink chain to sudo-rs).
var Masked = []string{
	"sudo", "sudo-rs", "sudo.ws", "sudoedit", "sudoedit-rs", "sudoreplay.ws", "su", "pkexec", "runuser", "newgrp", "sg",
	"passwd", "chsh", "chfn", "gpasswd", "mount", "umount", "fusermount", "fusermount3",
	"ssh", "scp", "sftp", "ssh-add", "ssh-agent", "ssh-copy-id", "ssh-keyscan", "sshfs", "slogin",
	"incus", "lxc", "lxd", "docker", "podman", "gh", "tailscale", "systemd-run", "busctl", "machinectl", "hc",
	"herdr-core", "herdr",
}

var maskedExtra = []string{"/usr/lib/openssh/ssh-keysign", "/usr/lib/dbus-1.0/dbus-daemon-launch-helper"}

// Toolchain is what the jail mounts read-only.
type Toolchain struct {
	Omp        string   `json:"omp"`        // resolved omp binary
	NodeDir    string   `json:"node_dir"`   // Node install directory (bin/node inside)
	Playwright []string `json:"playwright"` // Playwright browser builds
	Lmark      string   `json:"lmark"`      // the lmark binary
}

// DefaultToolchain resolves the toolchain on the build host (env LMARK_OMP, LMARK_NODE override).
func DefaultToolchain() Toolchain {
	home, _ := os.UserHomeDir()
	omp := os.Getenv("LMARK_OMP")
	if omp == "" {
		omp = filepath.Join(home, "local-lane/bun/bin/omp")
	}
	if r, err := filepath.EvalSymlinks(omp); err == nil {
		omp = r
	}
	node := os.Getenv("LMARK_NODE")
	if node == "" {
		node = filepath.Join(home, ".local/bin/node")
	}
	if r, err := filepath.EvalSymlinks(node); err == nil {
		node = filepath.Dir(filepath.Dir(r))
	}
	var pw []string
	for _, d := range []string{"chromium-1248", "chromium_headless_shell-1248"} {
		p := filepath.Join(home, ".cache/ms-playwright", d)
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			pw = append(pw, p)
		}
	}
	self, _ := os.Executable()
	if r, err := filepath.EvalSymlinks(self); err == nil {
		self = r
	}
	return Toolchain{Omp: omp, NodeDir: node, Playwright: pw, Lmark: self}
}

// Jail is one run's jail on the host: root/{work,home,etc}.
type Jail struct {
	Root           string
	Toolchain      Toolchain
	NewSession     bool
	PrivateNetwork bool
	RegistryPort   int
}

// Work is the host directory mounted at /work.
func (j Jail) Work() string { return filepath.Join(j.Root, "work") }

// Home is the host directory mounted at /home/bench.
func (j Jail) Home() string { return filepath.Join(j.Root, "home") }

func (j Jail) etc() string { return filepath.Join(j.Root, "etc") }

// ProfileDir is the host path of the run profile (omp --profile bench).
func (j Jail) ProfileDir() string {
	return filepath.Join(j.Home(), ".omp/profiles", ProfileArg, "agent")
}

// Create makes the host directories and the generated /etc files.
func (j Jail) Create() error {
	for _, d := range []string{j.Work(), j.Home(), filepath.Join(j.Home(), "tmp"), filepath.Join(j.Home(), ".npm"), j.etc()} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	uid, gid := strconv.Itoa(os.Getuid()), strconv.Itoa(os.Getgid())
	files := map[string]string{
		"passwd": "root:x:0:0:root:/root:/usr/sbin/nologin\n" +
			"bench:x:" + uid + ":" + gid + ":lmark bench:" + HomeIn + ":/bin/bash\n" +
			"nobody:x:65534:65534:nobody:/nonexistent:/usr/sbin/nologin\n",
		"group":    "root:x:0:\nbench:x:" + gid + ":\nnogroup:x:65534:\n",
		"hosts":    "127.0.0.1\tlocalhost\n::1\tlocalhost ip6-localhost ip6-loopback\n127.0.1.1\t" + Hostname + "\n",
		"hostname": Hostname + "\n",
		"masked":   "",
	}
	for name, content := range files {
		p := filepath.Join(j.etc(), name)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			return err
		}
	}
	return os.Chmod(filepath.Join(j.etc(), "masked"), 0o444)
}

// Env is the jail's whole environment.
func (j Jail) Env() map[string]string {
	env := map[string]string{
		"HOME": HomeIn, "USER": "bench", "LOGNAME": "bench", "SHELL": "/bin/bash",
		"PATH":                     "/opt/omp/bin:" + NodeIn + "/bin:/usr/bin:/usr/sbin",
		"LANG":                     "C.UTF-8",
		"TERM":                     Term,
		"TMPDIR":                   HomeIn + "/tmp",
		"npm_config_cache":         HomeIn + "/.npm",
		"PLAYWRIGHT_BROWSERS_PATH": PlaywIn,
		"GIT_AUTHOR_NAME":          "lmark-agent",
		"GIT_AUTHOR_EMAIL":         "agent@lmark.local",
		"GIT_COMMITTER_NAME":       "lmark-agent",
		"GIT_COMMITTER_EMAIL":      "agent@lmark.local",
	}
	if j.RegistryPort != 0 {
		env["npm_config_registry"] = "http://127.0.0.1:" + strconv.Itoa(j.RegistryPort) + "/"
		env["npm_config_replace_registry_host"] = "npmjs"
		env["npm_config_audit"] = "false"
		env["npm_config_fund"] = "false"
		env["npm_config_update_notifier"] = "false"
	}
	return env
}

// EnvNames are the sorted names of Env.
func (j Jail) EnvNames() []string {
	var out []string
	for k := range j.Env() {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Mount is one bwrap mount.
type Mount struct {
	Kind   string `json:"kind"` // ro, rw, proc, dev, symlink, mask
	Source string `json:"source,omitempty"`
	Target string `json:"target"`
}

// MaskedPaths are the resolved files the jail covers with an empty file.
func MaskedPaths() []string {
	set := map[string]bool{}
	for _, name := range Masked {
		p := filepath.Join("/usr/bin", name)
		if _, err := os.Lstat(p); err != nil {
			continue
		}
		r, err := filepath.EvalSymlinks(p)
		if err != nil || !strings.HasPrefix(r, "/usr/") {
			continue
		}
		set[r] = true
	}
	for _, p := range maskedExtra {
		if _, err := os.Stat(p); err == nil {
			set[p] = true
		}
	}
	out := make([]string, 0, len(set))
	for p := range set {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

func isDir(p string) bool {
	st, err := os.Lstat(p)
	return err == nil && st.IsDir()
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// Mounts are the jail's mounts in bwrap order.
func (j Jail) Mounts() []Mount {
	var m []Mount
	for _, d := range usrDirs {
		if isDir("/usr/" + d) {
			m = append(m, Mount{"ro", "/usr/" + d, "/usr/" + d})
		}
	}
	for _, l := range [][2]string{{"usr/bin", "/bin"}, {"usr/sbin", "/sbin"}, {"usr/lib", "/lib"}, {"usr/lib64", "/lib64"}} {
		m = append(m, Mount{"symlink", l[0], l[1]})
	}
	m = append(m, Mount{"proc", "", "/proc"}, Mount{"dev", "", "/dev"})
	for _, e := range etcReadOnly {
		if exists("/etc/" + e) {
			m = append(m, Mount{"ro", "/etc/" + e, "/etc/" + e})
		}
	}
	if r, err := filepath.EvalSymlinks("/etc/resolv.conf"); err == nil {
		m = append(m, Mount{"ro", r, "/etc/resolv.conf"})
	}
	for _, f := range []string{"passwd", "group", "hosts", "hostname"} {
		m = append(m, Mount{"ro", filepath.Join(j.etc(), f), "/etc/" + f})
	}
	for _, p := range MaskedPaths() {
		m = append(m, Mount{"mask", filepath.Join(j.etc(), "masked"), p})
	}
	if j.Toolchain.Omp != "" {
		m = append(m, Mount{"ro", j.Toolchain.Omp, OmpIn})
	}
	if j.Toolchain.NodeDir != "" {
		m = append(m, Mount{"ro", j.Toolchain.NodeDir, NodeIn})
	}
	for _, p := range j.Toolchain.Playwright {
		m = append(m, Mount{"ro", p, PlaywIn + "/" + filepath.Base(p)})
	}
	if j.Toolchain.Lmark != "" {
		m = append(m, Mount{"ro", j.Toolchain.Lmark, LmarkIn})
	}
	m = append(m, Mount{"rw", j.Work(), WorkIn})
	if isDir(filepath.Join(j.Work(), "brand")) {
		m = append(m, Mount{"ro", filepath.Join(j.Work(), "brand"), WorkIn + "/brand"})
	}
	m = append(m, Mount{"rw", j.Home(), HomeIn}, Mount{"rw", filepath.Join(j.Home(), "tmp"), "/tmp"})
	return m
}

// Argv is the bwrap argv that runs program inside the jail.
func (j Jail) Argv(program []string, setup ...string) []string {
	a := []string{"bwrap", "--die-with-parent", "--unshare-pid", "--unshare-ipc", "--unshare-uts", "--unshare-cgroup",
		"--hostname", Hostname, "--clearenv"}
	if j.PrivateNetwork {
		a = append(a, "--unshare-net")
	} else {
		a = append(a, "--share-net")
	}
	if j.NewSession {
		a = append(a, "--new-session")
	}
	env := j.Env()
	for _, k := range j.EnvNames() {
		a = append(a, "--setenv", k, env[k])
	}
	for _, mt := range j.Mounts() {
		switch mt.Kind {
		case "ro", "mask":
			a = append(a, "--ro-bind", mt.Source, mt.Target)
		case "rw":
			a = append(a, "--bind", mt.Source, mt.Target)
		case "proc":
			a = append(a, "--proc", mt.Target)
		case "dev":
			a = append(a, "--dev", mt.Target)
		case "symlink":
			a = append(a, "--symlink", mt.Source, mt.Target)
		}
	}
	a = append(a, setup...)
	a = append(a, "--remount-ro", "/", "--chdir", WorkIn, "--")
	return append(a, program...)
}

// BwrapVersion is `bwrap --version` ("bubblewrap 0.11.1" -> "0.11.1").
func BwrapVersion() string {
	out, err := exec.Command("bwrap", "--version").Output()
	if err != nil {
		return ""
	}
	f := strings.Fields(string(out))
	if len(f) == 0 {
		return ""
	}
	return f[len(f)-1]
}

// Writable lists what accepts writes inside the jail.
func Writable() []string {
	return []string{WorkIn, HomeIn, "/tmp (bind of /home/bench/tmp)", "/dev/shm (private tmpfs of --dev)"}
}

// Describe is the jail as the environment block records it.
func (j Jail) Describe() map[string]any {
	var mounts []any
	for _, mt := range j.Mounts() {
		var src any
		if mt.Source != "" {
			src = Tilde(mt.Source)
		}
		mounts = append(mounts, map[string]any{"kind": mt.Kind, "source": src, "target": mt.Target})
	}
	names := []any{}
	for _, n := range j.EnvNames() {
		names = append(names, n)
	}
	writable := []any{}
	for _, w := range Writable() {
		writable = append(writable, w)
	}
	return map[string]any{
		"namespaces": map[string]any{"user": true, "pid": true, "ipc": true, "uts": true, "cgroup": true,
			"net": j.PrivateNetwork, "mount": true},
		"new_session":     j.NewSession,
		"die_with_parent": true,
		"clearenv":        true,
		"env_names":       names,
		"root":            "tmpfs, remounted read-only",
		"writable":        writable,
		"mounts":          mounts,
	}
}

// Tilde writes a path under the user's home as ~/...
func Tilde(p string) string {
	home, _ := os.UserHomeDir()
	if home != "" && strings.HasPrefix(p, home+"/") {
		return "~" + p[len(home):]
	}
	return p
}

// Exec runs a short non-interactive program in a sibling jail of the run (same mounts, own pid namespace).
func (j Jail) Exec(program []string, timeout time.Duration) ([]byte, []byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	a := j.Argv(program)
	cmd := exec.CommandContext(ctx, a[0], a[1:]...)
	var out, errb strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	if err != nil {
		err = fmt.Errorf("%w: %s", err, lastN(errb.String(), 300))
	}
	return []byte(out.String()), []byte(errb.String()), err
}

func lastN(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		return s[len(s)-n:]
	}
	return s
}
