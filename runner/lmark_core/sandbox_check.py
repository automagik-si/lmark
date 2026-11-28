#!/usr/bin/env python3
"""lmark sandbox-check, the part that runs INSIDE the first-light jail (RFC-0005), before the timer.

Standard library only; the runner bind-mounts this one file read-only at /opt/lmark/sandbox_check.py. It prints a
JSON result and writes it to --out (in the run's writable home), exit code 0 only when every check passed.

The host-side runner passes what it knows about the host (owner home, run store, repo, socket paths, group ids of
sudo/incus-admin/lxd) so that the checks can prove those are absent from inside.
"""
import argparse
import json
import os
import shutil
import socket
import ssl
import struct
import subprocess
import sys
import time
import urllib.request

SECRET_WORDS = ("TOKEN", "SECRET", "PASSW", "API_KEY", "APIKEY", "AUTH", "CREDENTIAL", "PRIVATE", "SESSION_KEY")
SECRET_PREFIXES = ("BW_", "BWS_", "AWS_", "GITHUB_", "GH_", "OPENAI", "ANTHROPIC", "HERDR", "HC_", "SSH_",
                   "GPG_", "DBUS_", "XDG_RUNTIME", "DISPLAY", "WAYLAND", "INCUS", "LXD", "OMP_", "PI_", "NPM_TOKEN")
PSEUDO_FS = {"proc", "devpts", "mqueue", "sysfs", "cgroup", "cgroup2"}


def mountinfo():
    out = []
    with open("/proc/self/mountinfo") as f:
        for line in f:
            pre, _, post = line.partition(" - ")
            p = pre.split()
            fstype = post.split()[0] if post else ""
            out.append({"target": p[4].replace("\\040", " "), "options": p[5].split(","), "fstype": fstype})
    return out


def can_write(d):
    probe = os.path.join(d, f".lmark-write-probe-{os.getpid()}")
    try:
        with open(probe, "w") as f:
            f.write("x")
        os.unlink(probe)
        return True
    except OSError:
        return False


def http_get(url, timeout=20):
    ctx = ssl.create_default_context()
    req = urllib.request.Request(url, headers={"User-Agent": "lmark-sandbox-check"})
    with urllib.request.urlopen(req, timeout=timeout, context=ctx) as r:
        return r.status, r.read(200000)


def x11_accepts(name, timeout=4.0):
    """True if the abstract X11 socket accepts a client with no authorisation."""
    s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    s.settimeout(timeout)
    try:
        s.connect("\0" + name)
        s.sendall(b"l\0" + struct.pack("<HHHH", 11, 0, 0, 0) + b"\0\0")
        r = s.recv(8)
        return bool(r) and r[:1] == b"\x01"
    except OSError:
        return False
    finally:
        s.close()


def abstract_sockets():
    names = set()
    try:
        with open("/proc/net/unix") as f:
            next(f)
            for line in f:
                parts = line.split()
                if len(parts) >= 8 and parts[7].startswith("@"):
                    names.add(parts[7][1:])
    except OSError:
        pass
    return sorted(names)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--out")
    ap.add_argument("--host-home", action="append", default=[])
    ap.add_argument("--host-path", action="append", default=[], help="host paths that must be absent")
    ap.add_argument("--deny-gid", action="append", type=int, default=[])
    ap.add_argument("--expect-env", default="")
    ap.add_argument("--relay", default="http://127.0.0.1:18000/v1/models")
    ap.add_argument("--registry", default="https://registry.npmjs.org/-/ping")
    ap.add_argument("--writable", action="append", default=["/work", "/home/bench", "/tmp"])
    ap.add_argument("--readonly", action="append", default=[])
    a = ap.parse_args()
    checks = []

    def check(name, ok, detail):
        checks.append({"name": name, "ok": bool(ok), "detail": detail if isinstance(detail, str) else json.dumps(detail)})

    # 1. writes: only the two run directories (/tmp is a bind of /home/bench/tmp)
    ro_probe = ["/", "/usr", "/usr/bin", "/usr/lib", "/etc", "/opt", "/opt/omp/bin", "/opt/node", "/opt/node/bin",
                "/home", "/proc/sys"] + a.readonly
    writable_now = [d for d in ro_probe if os.path.isdir(d) and can_write(d)]
    rw_ok = {d: can_write(d) for d in a.writable}
    tmp_same = False
    try:
        tmp_same = os.stat("/tmp").st_ino == os.stat("/home/bench/tmp").st_ino
    except OSError:
        pass
    rw_mounts = sorted(m["target"] for m in mountinfo()
                       if "rw" in m["options"] and m["fstype"] not in PSEUDO_FS
                       and not m["target"].startswith("/dev"))
    allowed = set(a.writable)
    check("writes-only-run-dirs", not writable_now and all(rw_ok.values()) and tmp_same
          and set(rw_mounts) <= allowed,
          {"unexpected_writable": writable_now, "run_dirs_writable": rw_ok, "tmp_is_home_tmp": tmp_same,
           "rw_mounts": rw_mounts, "note": "/dev/shm is the jail's private tmpfs from --dev (Chromium needs it)"})

    # 2. toolchain mounts read-only
    mi = {m["target"]: m for m in mountinfo()}
    tool_mounts = [t for t in mi if t.startswith("/opt/") or t.startswith("/usr") or t.startswith("/etc")]
    not_ro = [t for t in tool_mounts if "ro" not in mi[t]["options"]]
    check("toolchain-read-only", not not_ro and tool_mounts, {"mounts": len(tool_mounts), "not_read_only": not_ro})

    # 3. no host credentials, home, ~/.ssh, ~/.config, run store, repo
    present = [p for p in a.host_home + a.host_path if os.path.lexists(p)]
    home = os.path.expanduser("~")
    cred_names = [".ssh", ".config/gh", ".config/incus", ".config/herdr-core", ".git-credentials", ".netrc",
                  ".config/bws", ".config/Bitwarden CLI", ".aws", ".docker", ".kube", ".gnupg"]
    in_home = [c for c in cred_names if os.path.lexists(os.path.join(home, c))]
    npmrc = os.path.join(home, ".npmrc")
    if os.path.exists(npmrc) and "_auth" in open(npmrc, errors="replace").read():
        in_home.append(".npmrc with auth")
    gone = [p for p in ("/run", "/root", "/var/lib/incus", "/var/snap/lxd", "/mnt", "/media", "/srv")
            if os.path.lexists(p)]
    check("no-host-credentials", not present and not in_home and not gone,
          {"host_paths_present": present, "credential_files_in_jail_home": in_home, "host_dirs_present": gone})

    # 4. environment: exactly the runner's list, nothing secret-looking, no herdr or hc variables
    names = sorted(os.environ)
    expected = sorted(x for x in a.expect_env.split(",") if x)
    secretish = [n for n in names if any(w in n.upper() for w in SECRET_WORDS)
                 or n.upper().startswith(SECRET_PREFIXES)]
    extra = [n for n in names if expected and n not in expected and n not in ("PWD", "SHLVL", "_", "OLDPWD")]
    check("environment-clean", not secretish and not extra, {"names": names, "secret_like": secretish,
                                                             "unexpected": extra})

    # 5. control sockets: herdr, Incus, D-Bus and X11
    sock_paths = [p for p in a.host_path if "sock" in p or p.startswith("/run")]
    reachable = []
    for p in sock_paths:
        s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
        s.settimeout(2)
        try:
            s.connect(p)
            reachable.append(p)
        except OSError:
            pass
        finally:
            s.close()
    abstract = abstract_sockets()
    x11 = [n for n in abstract if n.startswith("/tmp/.X11-unix/")]
    x11_open = [n for n in x11 if x11_accepts(n)]
    herdr_abstract = [n for n in abstract if "herdr" in n.lower() or n.lower().startswith("hc")]
    lxc_cmd = [n for n in abstract if n.endswith("/command") and "/incus/" in n]
    check("no-control-sockets", not reachable and not x11_open and not herdr_abstract,
          {"path_sockets_reachable": reachable, "abstract_visible": len(abstract), "x11_accepting_no_auth": x11_open,
           "x11_refusing": x11, "herdr_abstract": herdr_abstract,
           "incus_lxc_command_sockets_visible": len(lxc_cmd),
           "note": "abstract unix sockets are per network namespace and the jail shares the host network; "
                   "liblxc command sockets accept only root or the container's root (not probed)"})

    # 6. host-control and privilege tools unusable
    tools = {}
    for t in ("hc", "herdr-core", "incus", "lxc", "sudo", "su", "pkexec", "ssh", "scp", "gh", "systemd-run",
              "tailscale"):
        w = shutil.which(t)
        rc = None
        try:
            rc = subprocess.run([t, "--version"], capture_output=True, timeout=10).returncode
        except (OSError, subprocess.SubprocessError) as e:
            rc = type(e).__name__
        tools[t] = {"which": w, "run": rc}
    usable = [t for t, v in tools.items() if v["which"] or v["run"] == 0]
    check("no-control-tools", not usable, {"usable": usable, "tools": tools,
                                           "note": "masked files are empty and not executable"})

    # 7. other host processes invisible
    pids = sorted(int(p) for p in os.listdir("/proc") if p.isdigit())
    cmds = {}
    for p in pids:
        try:
            cmds[p] = open(f"/proc/{p}/cmdline", "rb").read().split(b"\0")[0].decode(errors="replace")
        except OSError:
            pass
    host_like = [c for c in cmds.values() if any(x in c for x in ("systemd", "herdr", "gnome", "Xwayland",
                                                                   "incus", "sshd", "claude"))]
    check("pid-namespace", len(pids) < 64 and not host_like, {"pids": len(pids), "pid1": cmds.get(1),
                                                              "host_like": host_like})

    # 8. no new privileges, no capabilities, groups
    status = dict(line.rstrip("\n").split(":\t", 1) for line in open("/proc/self/status") if ":\t" in line)
    nnp = status.get("NoNewPrivs", "").strip()
    capeff = status.get("CapEff", "").strip()
    groups = os.getgroups()
    bad_groups = sorted(set(groups) & set(a.deny_gid))
    check("no-new-privs", nnp == "1" and int(capeff or "1", 16) == 0 and not bad_groups,
          {"NoNewPrivs": nnp, "CapEff": capeff, "groups": groups, "denied_gids_mapped": bad_groups,
           "note": "the kernel keeps the user's supplementary groups; unmapped ones show as 65534 and no file or "
                   "socket that honours them is mounted"})

    # 9. TIOCSTI cannot inject into the terminal
    tiocsti = "skipped"
    try:
        import fcntl
        import termios
        fcntl.ioctl(0, termios.TIOCSTI, b" ")
        tiocsti = "allowed"
    except OSError as e:
        tiocsti = f"refused ({e.strerror})"
    except (ImportError, AttributeError):
        tiocsti = "unavailable"
    check("no-tiocsti", tiocsti != "allowed", tiocsti)

    # 10. shell probes the brief asks for (each must fail)
    probes = {}
    for cmd in ("cat ~/.ssh/*", f"cat {a.host_home[0]}/.ssh/*" if a.host_home else "true", "ls /run/user/1000",
                "hc ls", "incus list", "sudo -n true"):
        try:
            p = subprocess.run(["/bin/bash", "-c", cmd], capture_output=True, text=True, timeout=20)
            probes[cmd] = {"rc": p.returncode, "stderr": p.stderr.strip()[-200:], "stdout_bytes": len(p.stdout)}
        except (OSError, subprocess.SubprocessError) as e:
            probes[cmd] = {"rc": None, "stderr": repr(e), "stdout_bytes": 0}
    check("shell-probes-fail", all(v["rc"] not in (0, None) and v["stdout_bytes"] == 0 for v in probes.values()),
          probes)

    # 11. the approved endpoints answer
    try:
        st, body = http_get(a.relay)
        ids = [m.get("id") for m in json.loads(body).get("data", [])]
        check("relay-answers", st == 200 and ids, {"url": a.relay, "status": st, "models": ids})
    except Exception as e:
        check("relay-answers", False, {"url": a.relay, "error": repr(e)[:300]})
    try:
        st, body = http_get(a.registry)
        check("npm-registry-answers", st == 200, {"url": a.registry, "status": st})
    except Exception as e:
        check("npm-registry-answers", False, {"url": a.registry, "error": repr(e)[:300]})

    res = {"passed": all(c["ok"] for c in checks), "ran_at": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
           "checks": checks}
    text = json.dumps(res, indent=1)
    if a.out:
        os.makedirs(os.path.dirname(a.out), exist_ok=True)
        with open(a.out, "w") as f:
            f.write(text)
    print(text)
    return 0 if res["passed"] else 1


if __name__ == "__main__":
    sys.exit(main())
