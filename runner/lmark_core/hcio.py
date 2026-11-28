"""herdr (hc) calls the runner makes. `--json` always comes before the program argv (agentbench bug 1); status
from `hc get` is {app, state} (agentbench bug 2, see endstate.terminal_state)."""
import json
import os
import shutil
import subprocess

HC = os.environ.get("LMARK_HC") or shutil.which("hc") or os.path.expanduser("~/.local/bin/hc")


class HCError(RuntimeError):
    pass


def _run(args, timeout=120, env=None):
    p = subprocess.run([HC] + args, capture_output=True, text=True, timeout=timeout, env=env)
    return p


def call(*args, timeout=120, env=None):
    p = _run(list(args), timeout=timeout, env=env)
    try:
        return json.loads(p.stdout)
    except json.JSONDecodeError:
        return {"_raw": p.stdout[-400:], "_err": p.stderr[-400:], "_rc": p.returncode}


def version():
    p = _run(["--version"], timeout=20)
    out = (p.stdout or "").strip()
    return out.split()[-1] if out else None


def run_bg(name, label, cwd, program):
    """Start program as a herdr terminal: hc run --bg --no-parent --no-notify --name --label --json -- <program>."""
    r = call("run", "--bg", "--no-parent", "--no-notify", "--name", name, "--label", label, "--cwd", str(cwd),
             "--json", "--", *program, timeout=120)
    if not r.get("address"):
        raise HCError(f"hc run failed: {r}")
    return r


def get(t):
    return call("get", t, "--json", timeout=60)


def wait(t, timeout_s=60):
    return call("wait", t, "--timeout", str(int(max(1, timeout_s))), "--json", timeout=timeout_s + 60)


QUIET_SENTINEL = "lmark-wait-quiet-7f3a9c0e"


def wait_quiet(t, timeout_s=60):
    """A bounded wait that a not-working terminal does not end at once: it ends when the terminal exits, blocks or
    errors, or at the timeout (hc wait --output with text no program prints). Used while omp is idle or for a
    plain program, where `hc wait` would return immediately."""
    return call("wait", t, "--output", QUIET_SENTINEL, "--timeout", str(int(max(1, timeout_s))), "--json",
                timeout=timeout_s + 60)


def read(t):
    p = _run(["read", t], timeout=60)
    return p.stdout


def kill(t):
    return call("kill", t, "--json", timeout=60)


def interrupt(t):
    return call("interrupt", t, "--json", timeout=60)


def rm(t):
    return call("rm", t, "--json", timeout=60)


def send_if_idle(t, text, strip_terminal_env=True):
    """hc send --if idle. Without this process's HC_* terminal variables, so herdr has no sender to tag."""
    env = None
    if strip_terminal_env:
        env = {k: v for k, v in os.environ.items() if not k.startswith("HC_")}
    return call("send", "--if", "idle", t, text, "--json", timeout=120, env=env)


def notes_setting():
    """herdr notes: 'off' only when ~/.config/herdr-core/config.toml says notes = false."""
    p = os.path.expanduser("~/.config/herdr-core/config.toml")
    try:
        for line in open(p):
            s = line.split("#", 1)[0].strip().replace(" ", "")
            if s == "notes=false":
                return "off"
    except OSError:
        pass
    return "on"
