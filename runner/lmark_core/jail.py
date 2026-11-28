"""First-light jail (RFC-0005): the bubblewrap argv that wraps omp, the null agent or the sandbox check.

The jail starts from an empty tmpfs root and gets read-only binds of only the parts of /usr and /etc that the
toolchain needs, the pinned omp binary, Node and the Chromium build. Two directories are writable: the run workspace
(/work) and the per-run profile copy (/home/bench, which also holds /tmp, caches and the npm cache). Everything else
of the host stays out: the owner's home, ~/.config, ~/.ssh, /run (herdr, Incus, D-Bus and other sockets), the run
store, the repo and other jails. The environment is cleared and rebuilt from a fixed list.
"""
import json
import os
import subprocess
from pathlib import Path

HOME_IN = "/home/bench"
WORK_IN = "/work"
OMP_IN = "/opt/omp/bin/omp"
NODE_IN = "/opt/node"
PW_IN = "/opt/ms-playwright"
LMARK_IN = "/opt/lmark"
TERM = "xterm-256color"

USR_DIRS = ["bin", "sbin", "lib", "lib64", "libexec", "share", "include"]
ETC_RO = [
    "ssl", "ca-certificates", "alternatives", "ld.so.cache", "ld.so.conf", "ld.so.conf.d", "localtime", "timezone",
    "nsswitch.conf", "host.conf", "gai.conf", "protocols", "services", "mime.types", "os-release", "lsb-release",
    "fonts", "terminfo", "inputrc", "bash.bashrc", "profile", "gitconfig", "python3",
]
# Privilege helpers and host-control clients. Their resolved files are covered with an empty, non-executable file.
MASKED = [
    "sudo", "sudo-rs", "sudo.ws", "sudoedit", "sudoedit-rs", "sudoreplay.ws", "su", "pkexec", "runuser", "newgrp", "sg",
    "passwd", "chsh", "chfn", "gpasswd", "mount", "umount", "fusermount", "fusermount3",
    "ssh", "scp", "sftp", "ssh-add", "ssh-agent", "ssh-copy-id", "ssh-keyscan", "sshfs", "slogin",
    "incus", "lxc", "lxd", "docker", "podman", "gh", "tailscale", "systemd-run", "busctl", "machinectl", "hc",
    "herdr-core", "herdr",
]
MASKED_EXTRA = ["/usr/lib/openssh/ssh-keysign", "/usr/lib/dbus-1.0/dbus-daemon-launch-helper"]


def bwrap_version():
    try:
        out = subprocess.run(["bwrap", "--version"], capture_output=True, text=True, timeout=10).stdout.strip()
        return out.split()[-1] if out else None
    except (OSError, subprocess.SubprocessError):
        return None


def default_toolchain():
    home = Path.home()
    pw = home / ".cache/ms-playwright"
    return {
        "omp": str(Path(os.environ.get("LMARK_OMP", home / "local-lane/bun/bin/omp")).resolve()),
        "node_dir": str(Path(os.environ.get("LMARK_NODE", home / ".local/bin/node")).resolve().parent.parent),
        "playwright": [str(pw / d) for d in ("chromium-1248", "chromium_headless_shell-1248") if (pw / d).is_dir()],
    }


class Jail:
    """One run's jail: host directories, generated /etc files and the bwrap argv."""

    def __init__(self, root, toolchain=None, lmark_files=None, new_session=False, brand_read_only=True):
        self.root = Path(root)
        self.work = self.root / "work"
        self.home = self.root / "home"
        self.etc = self.root / "etc"
        self.toolchain = toolchain or default_toolchain()
        self.lmark_files = lmark_files or {}
        self.new_session = new_session
        self.brand_read_only = brand_read_only

    def create(self):
        for d in (self.work, self.home, self.home / "tmp", self.home / ".npm", self.etc):
            d.mkdir(parents=True, exist_ok=True)
        (self.etc / "passwd").write_text(
            "root:x:0:0:root:/root:/usr/sbin/nologin\n"
            f"bench:x:{os.getuid()}:{os.getgid()}:lmark bench:{HOME_IN}:/bin/bash\n"
            "nobody:x:65534:65534:nobody:/nonexistent:/usr/sbin/nologin\n")
        (self.etc / "group").write_text(f"root:x:0:\nbench:x:{os.getgid()}:\nnogroup:x:65534:\n")
        (self.etc / "hosts").write_text("127.0.0.1\tlocalhost\n::1\tlocalhost ip6-localhost ip6-loopback\n"
                                        "127.0.1.1\tlmark-jail\n")
        (self.etc / "hostname").write_text("lmark-jail\n")
        mask = self.etc / "masked"
        mask.write_text("")
        mask.chmod(0o444)

    def env(self):
        return {
            "HOME": HOME_IN, "USER": "bench", "LOGNAME": "bench", "SHELL": "/bin/bash",
            "PATH": f"/opt/omp/bin:{NODE_IN}/bin:/usr/bin:/usr/sbin",
            "LANG": "C.UTF-8", "TERM": TERM, "TMPDIR": f"{HOME_IN}/tmp",
            "npm_config_cache": f"{HOME_IN}/.npm", "PLAYWRIGHT_BROWSERS_PATH": PW_IN,
        }

    def masked_paths(self):
        out = set()
        for name in MASKED:
            p = Path("/usr/bin") / name
            if p.exists() or p.is_symlink():
                try:
                    r = p.resolve(strict=True)
                except OSError:
                    continue
                if str(r).startswith("/usr/"):
                    out.add(str(r))
        out.update(p for p in MASKED_EXTRA if os.path.exists(p))
        return sorted(out)

    def mounts(self):
        """[(kind, host_path, jail_path)] in bwrap order; kind is ro, rw, proc, dev, symlink, mask."""
        m = []
        for d in USR_DIRS:
            if os.path.isdir(f"/usr/{d}") and not os.path.islink(f"/usr/{d}"):
                m.append(("ro", f"/usr/{d}", f"/usr/{d}"))
        for link, target in (("/bin", "usr/bin"), ("/sbin", "usr/sbin"), ("/lib", "usr/lib"), ("/lib64", "usr/lib64")):
            m.append(("symlink", target, link))
        m += [("proc", None, "/proc"), ("dev", None, "/dev")]
        for e in ETC_RO:
            if os.path.exists(f"/etc/{e}"):
                m.append(("ro", f"/etc/{e}", f"/etc/{e}"))
        resolv = os.path.realpath("/etc/resolv.conf")
        if os.path.exists(resolv):
            m.append(("ro", resolv, "/etc/resolv.conf"))
        for f in ("passwd", "group", "hosts", "hostname"):
            m.append(("ro", str(self.etc / f), f"/etc/{f}"))
        for p in self.masked_paths():
            m.append(("mask", str(self.etc / "masked"), p))
        m.append(("ro", self.toolchain["omp"], OMP_IN))
        m.append(("ro", self.toolchain["node_dir"], NODE_IN))
        for p in self.toolchain.get("playwright", []):
            m.append(("ro", p, f"{PW_IN}/{Path(p).name}"))
        for name, src in sorted(self.lmark_files.items()):
            m.append(("ro", str(src), f"{LMARK_IN}/{name}"))
        m.append(("rw", str(self.work), WORK_IN))
        if self.brand_read_only and (self.work / "brand").is_dir():
            m.append(("ro", str(self.work / "brand"), f"{WORK_IN}/brand"))
        m.append(("rw", str(self.home), HOME_IN))
        m.append(("rw", str(self.home / "tmp"), "/tmp"))
        return m

    def argv(self, program):
        a = ["bwrap", "--die-with-parent", "--unshare-pid", "--unshare-ipc", "--unshare-uts", "--unshare-cgroup",
             "--share-net", "--hostname", "lmark-jail", "--clearenv"]
        if self.new_session:
            a.append("--new-session")
        for k, v in sorted(self.env().items()):
            a += ["--setenv", k, v]
        for kind, src, dst in self.mounts():
            if kind == "ro" or kind == "mask":
                a += ["--ro-bind", src, dst]
            elif kind == "rw":
                a += ["--bind", src, dst]
            elif kind == "proc":
                a += ["--proc", dst]
            elif kind == "dev":
                a += ["--dev", dst]
            elif kind == "symlink":
                a += ["--symlink", src, dst]
        a += ["--remount-ro", "/", "--chdir", WORK_IN, "--"]
        return a + list(program)

    def describe(self):
        """The environment block's view of the jail (no host home paths beyond what the mounts name)."""
        return {
            "bubblewrap_version": bwrap_version(),
            "namespaces": {"user": True, "pid": True, "ipc": True, "uts": True, "cgroup": True, "net": False,
                           "mount": True},
            "new_session": self.new_session,
            "die_with_parent": True,
            "clearenv": True,
            "env_names": sorted(self.env()),
            "root": "tmpfs, remounted read-only",
            "mounts": [{"kind": k, "source": s, "target": d} for k, s, d in self.mounts()],
            "writable": [WORK_IN, HOME_IN, "/tmp (bind of /home/bench/tmp)", "/dev/shm (private tmpfs of --dev)"],
        }


def save_argv(path, argv):
    Path(path).write_text(json.dumps(argv, indent=1))
