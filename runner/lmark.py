#!/usr/bin/env python3
"""lmark runner (RFC-0003): prepare, run, record, validate, go, sandbox-check, task-manifest.

Derived from agentbench.py (gpu-workbench). Python 3 standard library; `jsonschema` is used by `validate` when
installed. It makes no model calls and takes no decision from model output except end-state detection.

  lmark prepare --task 01-viewer --system <system-id>   run dir, jail, workspace, fresh profile, sandbox check, warm-up
  lmark run <run-id>                                    start the agent, deliver the prompt, wait, end the run
  lmark record <run-id>                                 artifacts, manifest.json, measurements.json, then validate
  lmark go --task 01-viewer --system <system-id>        prepare, run and record
  lmark validate <run-dir|run-id>                       the six checks of RFC-0002 section 8
  lmark sandbox-check <run-id>                          rerun the in-jail checks of a prepared run
  lmark task-manifest --task <task>                     write tasks/<task>/task.json and environment.lock.json

Run store: $LMARK_RUN_STORE (default ~/.local/share/lmark/runs). Jails: $LMARK_JAIL_ROOT (default
~/.local/share/lmark/jails); only a run's own work/ and home/ are mounted into its jail.
"""
import argparse
import hashlib
import json
import os
import platform
import re
import secrets
import shutil
import signal
import subprocess
import sys
import threading
import time
import traceback
import urllib.request
from pathlib import Path

RUNNER = Path(__file__).resolve().parent
REPO = RUNNER.parent
sys.path.insert(0, str(RUNNER))

from lmark_core import endstate, hcio, jail as jailmod, keys, serving, session, taskmanifest, validate as val  # noqa
from lmark_core.jcs import canonicalize, sha256_key  # noqa

try:
    import telemetry  # owned by the telemetry worker (runner/telemetry/)
    TELEMETRY_ERR = None
except Exception as e:  # missing or broken: the telemetry block is written with nulls
    telemetry = None
    TELEMETRY_ERR = f"{type(e).__name__}: {e}"

SPEC = "lmark/0.1"
STORE = Path(os.environ.get("LMARK_RUN_STORE", Path.home() / ".local/share/lmark/runs"))
JAILS = Path(os.environ.get("LMARK_JAIL_ROOT", Path.home() / ".local/share/lmark/jails"))
JAIL_LABEL = "jailed, unofficial"
PROFILE_NAME = "bench"
SESSION_DIR_IN = "/home/bench/sessions"
WARMUP_DIR_IN = "/home/bench/warmup-sessions"
RELAY = "http://127.0.0.1:18000"
DEFAULT_STALL_S = 1800
INFRA_WINDOW_S = 120
DELIVERY_WAIT_S = 180
WARMUP_LIMIT_S = 600
ROLES = ["default", "smol", "slow", "plan", "commit", "tiny", "memory", "task", "advisor", "widget", "vision", "judge"]
SWITCHES = ["offline", "spotlight", "judge_restricted", "web_search", "otlp_export", "skills", "context_files",
            "extensions", "rules", "title", "advisor", "prewalk", "lsp", "mcp"]
TELEMETRY_KEYS = ["wall_split_s", "busy_s", "split_version", "tokens", "cache_hit_rate", "requests", "turns",
                  "peak_context_tokens", "compactions", "subagents", "preemptions", "kv_peak_fraction",
                  "engine_restarts", "oom_events", "relay_drops", "energy", "exclusive", "sources", "cross_checks"]


# ---------------------------------------------------------------------------------------------------- helpers

def now():
    return time.time()


def iso(t):
    return session.iso(t)


def sha256_file(p):
    return taskmanifest.sha256_file(p)


def sha256_bytes(b):
    return hashlib.sha256(b).hexdigest()


def git(*args):
    p = subprocess.run(["git", "-C", str(REPO), *args], capture_output=True, text=True, timeout=60)
    return p.stdout.strip() if p.returncode == 0 else None


def runner_commit():
    return git("rev-parse", "HEAD"), bool(git("status", "--porcelain", "--untracked-files=no"))


class Log:
    def __init__(self, path=None):
        self.path = path
        self.lock = threading.Lock()

    def __call__(self, msg):
        line = f"{time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime())} {msg}"
        with self.lock:
            print(line, flush=True)
            if self.path:
                self.path.parent.mkdir(parents=True, exist_ok=True)
                with open(self.path, "a") as f:
                    f.write(line + "\n")


log = Log()


def load_system(system_id):
    p = REPO / "systems" / f"{system_id}.json"
    if not p.exists():
        raise SystemExit(f"no system file {p}")
    s = json.loads(p.read_text())
    s["_file_sha256"] = sha256_file(p)
    return s


def run_dir_of(run_id):
    d = STORE / run_id
    if not (d / "artifacts/runner/state.json").exists():
        raise SystemExit(f"no prepared run {run_id} in {STORE}")
    return d


def load_state(d):
    return json.loads((d / "artifacts/runner/state.json").read_text())


def save_state(d, st):
    p = d / "artifacts/runner/state.json"
    p.parent.mkdir(parents=True, exist_ok=True)
    tmp = p.with_suffix(".tmp")
    tmp.write_text(json.dumps(st, indent=1))
    tmp.replace(p)


def lmark_files():
    return {"sandbox_check.py": RUNNER / "lmark_core/sandbox_check.py",
            "null_agent.py": RUNNER / "lmark_core/null_agent.py"}


def make_jail(st):
    tc = st["toolchain"]
    return jailmod.Jail(st["jail_root"], toolchain=tc, lmark_files=lmark_files(), new_session=st["new_session"])


def engine_counters():
    """Engine counters through the relay's /metrics (a plain GET, not a model request); None if unreachable."""
    try:
        with urllib.request.urlopen(RELAY + "/metrics", timeout=10) as r:
            text = r.read().decode(errors="replace")
    except Exception:
        return None
    out = {}
    for line in text.splitlines():
        m = re.match(r"^(vllm:[a-z_]+)(\{[^}]*\})?\s+([0-9.eE+-]+)$", line)
        if not m:
            continue
        name, labels, v = m.group(1), m.group(2) or "", float(m.group(3))
        if name in ("vllm:generation_tokens_total", "vllm:prompt_tokens_total", "vllm:num_requests_running",
                    "vllm:num_requests_waiting", "vllm:num_preemptions_total"):
            out[name] = out.get(name, 0.0) + v
        elif name == "vllm:request_success_total":
            out[name] = out.get(name, 0.0) + v
    return out


def tree_signature(root):
    count, total, newest = 0, 0, 0.0
    for dirpath, dirnames, filenames in os.walk(root):
        for n in filenames:
            try:
                st = os.lstat(os.path.join(dirpath, n))
            except OSError:
                continue
            count += 1
            total += st.st_size
            newest = max(newest, st.st_mtime)
    return (count, total, round(newest, 3))


def tel_call(name, *args, **kw):
    """Call a telemetry function; (value, error string or None)."""
    if telemetry is None:
        return None, f"telemetry module not installed ({TELEMETRY_ERR})"
    fn = getattr(telemetry, name, None)
    if fn is None:
        return None, f"telemetry.{name} missing"
    try:
        return fn(*args, **kw), None
    except Exception as e:
        return None, f"telemetry.{name} failed: {type(e).__name__}: {e}"


# ---------------------------------------------------------------------------------------------------- agent argv

def omp_flags(system, session_dir):
    """RFC-0003 section 4, in order. The model is passed with its provider prefix (models.yml provider `gpu-host`)."""
    return ["--profile", PROFILE_NAME, "--model", system["model_arg"], "--thinking", system["thinking"],
            "--offline", "--no-spotlight", "--no-judge",
            "--auto-approve", "--approval-mode", "yolo",
            "--no-skills", "--no-context-files", "--no-extensions", "--no-rules",
            "--no-title", "--no-prewalk",
            "--session-dir", session_dir]


def agent_argv(system, session_dir, message=None):
    if system["kind"] == "null-agent":
        prog = ["/usr/bin/python3", f"{jailmod.LMARK_IN}/null_agent.py"]
        flags = ["--profile", PROFILE_NAME, "--session-dir", session_dir]
    else:
        prog = [jailmod.OMP_IN]
        flags = omp_flags(system, session_dir)
    return prog + flags + ([message] if message is not None else [])


# ---------------------------------------------------------------------------------------------------- sandbox check

def host_facts_for_check():
    gids = []
    for g in ("sudo", "incus-admin", "lxd", "incus", "docker", "adm"):
        try:
            import grp
            gids.append(grp.getgrnam(g).gr_gid)
        except KeyError:
            pass
    home = str(Path.home())
    paths = [str(STORE), str(REPO), str(taskmanifest.MAIN_CHECKOUT), f"/run/user/{os.getuid()}",
             f"/run/user/{os.getuid()}/bus", "/var/lib/incus/unix.socket", "/var/snap/lxd/common/lxd/unix.socket",
             "/run/systemd/private", "/run/dbus/system_bus_socket"]
    for k in ("HC_TERMINAL_SOCKET",):
        if os.environ.get(k):
            paths.append(os.environ[k])
    return home, paths, gids


def sandbox_check(d, st, name_suffix="chk"):
    """Runs lmark_core/sandbox_check.py inside the jail as a herdr terminal; returns the parsed result."""
    j = make_jail(st)
    home, paths, gids = host_facts_for_check()
    out_in = "/home/bench/.lmark/sandbox-check.json"
    out_host = Path(st["jail_root"]) / "home/.lmark/sandbox-check.json"
    if out_host.exists():
        out_host.unlink()
    prog = ["/usr/bin/python3", f"{jailmod.LMARK_IN}/sandbox_check.py", "--out", out_in, "--host-home", home,
            "--expect-env", ",".join(j.env())]
    for p in paths:
        prog += ["--host-path", p]
    for g in gids:
        prog += ["--deny-gid", str(g)]
    if (Path(st["jail_root"]) / "work/brand").is_dir():
        prog += ["--readonly", "/work/brand"]
    name = f"lm-{st['uid']}-{name_suffix}"
    argv = j.argv(prog)
    r = hcio.run_bg(name, f"lmark={st['run_id']}", st["jail_root"], argv)
    t = r["address"]
    deadline = now() + 300
    g = {}
    while now() < deadline:
        hcio.wait_quiet(t, 60)
        g = hcio.get(t)
        if g.get("state") != "live":
            break
    screen = hcio.read(t)
    if g.get("state") == "live":
        hcio.kill(t)
    hcio.rm(t)
    (d / "artifacts/logs").mkdir(parents=True, exist_ok=True)
    (d / f"artifacts/logs/sandbox-check-{name_suffix}.screen.txt").write_text(screen)
    if not out_host.exists():
        return {"passed": False, "ran_at": iso(now()),
                "checks": [{"name": "ran", "ok": False, "detail": f"no result file; exit {g.get('exit_code')}"}]}
    res = json.loads(out_host.read_text())
    dst = d / f"artifacts/sandbox-check{'' if name_suffix == 'chk' else '-' + name_suffix}.json"
    shutil.move(str(out_host), dst)
    return res


# ---------------------------------------------------------------------------------------------------- prepare

def allocate(task, system_id):
    base = STORE / task / system_id
    base.mkdir(parents=True, exist_ok=True)
    while True:
        ns = [int(p.name) for p in base.iterdir() if p.name.isdigit()]
        n = max(ns, default=0) + 1
        try:
            (base / str(n)).mkdir()
            return n, base / str(n)
        except FileExistsError:
            continue


def jail_exec(st, program, timeout=120):
    """A short non-interactive command in a sibling jail of the run (same mounts, own pid namespace)."""
    j = make_jail(st)
    a = j.argv(program)
    return subprocess.run(a, capture_output=True, text=True, timeout=timeout, stdin=subprocess.DEVNULL)


def effective_config(st):
    p = jail_exec(st, [jailmod.OMP_IN, "--profile", PROFILE_NAME, "config", "list", "--json"], timeout=120)
    try:
        return json.loads(p.stdout)
    except json.JSONDecodeError:
        return {"_error": (p.stdout + p.stderr)[-500:]}


SECRET_KEY = re.compile(r"(token|secret|password|apikey|api_key|credential)", re.I)


def config_values(cfg):
    """`omp config list --json` gives {"<dotted key>": {"value"?, "type", "description"}}; keys without a value are
    unset. Returns {"<dotted key>": value} for the set keys."""
    out = {}
    if isinstance(cfg, dict):
        for k, v in cfg.items():
            if isinstance(v, dict) and "value" in v:
                out[k] = v["value"]
    return out


def redact_config(cfg):
    """The effective config as saved in the record's artifacts: values of secret-looking keys are replaced."""
    if not isinstance(cfg, dict):
        return cfg
    out = {}
    for k, v in cfg.items():
        if isinstance(v, dict) and "value" in v and SECRET_KEY.search(k) and v["value"] not in (None, "", [], {}):
            v = {**v, "value": "<redacted by lmark>"}
        out[k] = v
    return out


def background_jobs(st):
    """Running daemon-supervised jobs of the run's omp (omp ps --all --json in a sibling jail); None if unknown."""
    try:
        p = jail_exec(st, [jailmod.OMP_IN, "--profile", PROFILE_NAME, "ps", "--all", "--json"], timeout=60)
        data = json.loads(p.stdout)
    except Exception:
        return None
    units = data if isinstance(data, list) else (data.get("units") or data.get("processes") or [])
    running = [u for u in units if isinstance(u, dict) and str(u.get("state") or u.get("status") or "").lower()
               in ("running", "starting", "active")]
    return len(running)


def profile_hash(st, cfg):
    """profile_sha256 over models.yml, config.yml and the resolved role map; profile_files for every file."""
    home = Path(st["jail_root"]) / "home"
    agent = home / ".omp/profiles" / PROFILE_NAME / "agent"
    roles = {}
    flat = config_values(cfg)
    mr = flat.get("modelRoles") if isinstance(flat.get("modelRoles"), dict) else None
    for r in ROLES:
        roles[r] = (mr or {}).get(r)
    files = {}
    for f in ("models.yml", "config.yml"):
        p = agent / f
        files[f] = sha256_file(p) if p.exists() else None
    psha = hashlib.sha256(canonicalize({"files": files, "roles": roles})).hexdigest()
    listing = []
    for p in sorted(home.rglob("*")):
        rel = p.relative_to(home).as_posix()
        if rel.startswith("tmp/") or rel == "tmp" or not p.is_file() or p.is_symlink():
            continue
        try:
            listing.append({"path": rel, "sha256": sha256_file(p), "bytes": p.stat().st_size})
        except OSError:
            listing.append({"path": rel, "sha256": None, "bytes": None})
    return psha, listing, roles


def warmup(d, st, system):
    """RFC-0003 section 3: start omp with the run flags and no message, wait until idle, then let it exit."""
    j = make_jail(st)
    argv = j.argv(agent_argv(system, WARMUP_DIR_IN))
    name = f"lm-{st['uid']}-warm"
    st["t_warmup_start"] = now()
    st["engine_at_warmup_start"] = engine_counters()
    r = hcio.run_bg(name, f"lmark={st['run_id']}", st["jail_root"], argv)
    t = r["address"]
    deadline = now() + WARMUP_LIMIT_S
    outcome, g = "timeout", {}
    while now() < deadline:
        hcio.wait(t, 30)
        g = hcio.get(t)
        scr = hcio.read(t)
        tail = "\n".join(scr.splitlines()[-40:])
        if g.get("state") != "live":
            outcome = f"exited {g.get('exit_code')}"
            break
        if "Setup step" in tail or "press ⏎ to skip" in tail and "Setup" in tail:
            outcome = "setup-question"
            break
        stt = endstate.terminal_state(g)
        if stt in ("blocked",):
            outcome = "blocked"
            break
        if stt in ("idle", "done") and "Optimizing skills" not in tail:
            outcome = "idle"
            break
    screen = hcio.read(t)
    (d / "artifacts/logs").mkdir(parents=True, exist_ok=True)
    (d / "artifacts/logs/warmup.screen.txt").write_text(screen)
    (d / "artifacts/runner/warmup-terminal.json").write_text(json.dumps(g, indent=1))
    if g.get("state") == "live":
        kill_terminal(t)
    hcio.rm(t)
    st["t_warmup_end"] = now()
    st["warmup_outcome"] = outcome
    if outcome != "idle":
        raise RuntimeError(f"warm-up did not reach idle: {outcome} (fix the template so no question appears)")


def prepare(task, system_id, stall_window_s=DEFAULT_STALL_S, rerun_of=None, new_session=True, allow_env_drift=False):
    system = load_system(system_id)
    manifest, lock = taskmanifest.load(task)
    n, d = allocate(task, system_id)
    run_id = f"{task}/{system_id}/{n}"
    global log
    log = Log(d / "artifacts/logs/runner.log")
    uid = secrets.token_hex(4)
    t_prep = now()
    log(f"prepare {run_id} uid {uid}")
    commit, dirty = runner_commit()
    st = {"run_id": run_id, "task": task, "system_id": system_id, "n": n, "uid": uid, "rerun_of": rerun_of,
          "t_prepare_start": t_prep, "stall_window_s": stall_window_s, "new_session": new_session,
          "runner_commit": commit, "runner_dirty": dirty, "jail_root": str(JAILS / uid),
          "toolchain": jailmod.default_toolchain(), "phase": "preparing", "errors": []}
    save_state(d, st)

    base_thread = None
    if telemetry is not None and system["kind"] != "null-agent":
        def _baseline():
            _, err = tel_call("baseline", str(d))
            if err:
                st["errors"].append(err)
        base_thread = threading.Thread(target=_baseline, daemon=True)
        base_thread.start()
    elif telemetry is None:
        st["errors"].append(f"telemetry module not installed ({TELEMETRY_ERR})")

    try:
        live = taskmanifest.environment_lock(st["toolchain"])
        st["environment_lock_live"] = live
        if live["runtime_digest"] != manifest["environment"]["runtime_digest"] and not allow_env_drift:
            raise RuntimeError("the live environment differs from tasks/%s/environment.lock.json (%s vs %s): rerun "
                               "lmark task-manifest" % (task, live["runtime_digest"],
                                                        manifest["environment"]["runtime_digest"]))
        j = make_jail(st)
        j.create()
        starter = REPO / "tasks" / task / "starter"
        shutil.copytree(starter, j.work, symlinks=True, dirs_exist_ok=True)
        if system["kind"] == "omp":
            agent = j.home / ".omp/profiles" / PROFILE_NAME / "agent"
            agent.mkdir(parents=True)
            tdir = REPO / "profiles" / system["profile_template"]
            for f in ("models.yml", "config.yml"):
                shutil.copy2(tdir / f, agent / f)
        jailmod.save_argv(d / "artifacts/runner/jail.json", {"describe": j.describe(), "argv_prefix": j.argv([])})
        log("sandbox check (in the jail, as a herdr terminal)")
        sc = sandbox_check(d, st)
        st["sandbox_check"] = sc
        save_state(d, st)
        if not sc.get("passed"):
            bad = [c["name"] for c in sc.get("checks", []) if not c.get("ok")]
            raise RuntimeError(f"sandbox check failed: {bad}")
        log("sandbox check passed: " + ", ".join(c["name"] for c in sc["checks"]))
        if base_thread is not None:
            base_thread.join()
        if system["kind"] == "omp":
            log("warm-up")
            warmup(d, st, system)
            cfg = effective_config(st)
            (d / "artifacts/harness").mkdir(parents=True, exist_ok=True)
            (d / "artifacts/harness/effective-config.json").write_text(json.dumps(redact_config(cfg), indent=1))
            st["effective_config"] = redact_config(cfg)
            psha, files, roles = profile_hash(st, cfg)
            psha2, _, _ = profile_hash(st, cfg)
            st.update(profile_sha256=psha, profile_sha256_second=psha2, profile_files=files, roles=roles)
            agent = Path(st["jail_root"]) / "home/.omp/profiles" / PROFILE_NAME / "agent"
            (d / "artifacts/profile").mkdir(parents=True, exist_ok=True)
            for f in ("models.yml", "config.yml"):
                if (agent / f).exists():
                    shutil.copy2(agent / f, d / "artifacts/profile" / f)
            log(f"warm-up {st['warmup_outcome']} in {st['t_warmup_end'] - st['t_warmup_start']:.1f} s; "
                f"profile_sha256 {psha} (second computation {psha2})")
        st["phase"] = "prepared"
        st["t_prepare_end"] = now()
        save_state(d, st)
        return run_id
    except Exception as e:
        st["phase"] = "prepare-failed"
        st["errors"].append(f"prepare: {type(e).__name__}: {e}")
        st["traceback"] = traceback.format_exc()
        save_state(d, st)
        log(f"prepare FAILED: {e}")
        raise


# ---------------------------------------------------------------------------------------------------- run

def kill_terminal(t):
    hcio.kill(t)
    for _ in range(3):
        g = hcio.get(t)
        if g.get("state") != "live":
            return g
        hcio.wait_quiet(t, 10)
    return hcio.get(t)


def run(run_id, delivery="auto"):
    d = run_dir_of(run_id)
    global log
    log = Log(d / "artifacts/logs/runner.log")
    st = load_state(d)
    if st.get("phase") != "prepared":
        raise SystemExit(f"run {run_id} is in phase {st.get('phase')}, not prepared")
    system = load_system(st["system_id"])
    prompt_path = REPO / "tasks" / st["task"] / "PROMPT.md"
    prompt_bytes = prompt_path.read_bytes()
    prompt = prompt_bytes.decode("utf-8")
    src_sha = sha256_bytes(prompt_bytes)
    j = make_jail(st)
    sess_host = Path(st["jail_root"]) / "home/sessions"
    work_host = Path(st["jail_root"]) / "work"
    st["phase"] = "running"
    st["engine_at_delivery"] = engine_counters()

    h, err = (None, None)
    if system["kind"] != "null-agent":
        h, err = tel_call("start", str(d), run_id)
        if err:
            st["errors"].append(err)

    name = f"lm-{st['uid']}"
    path = "initial-message" if delivery in ("auto", "a") else "hc-send-notes-off"
    message = prompt if path == "initial-message" else None
    argv_inner = agent_argv(system, SESSION_DIR_IN, message)
    st["argv_exact"] = argv_inner
    # the record's argv names the prompt instead of carrying it, so config_key does not depend on the task
    st["argv"] = argv_inner[:-1] + ["<prompt: the task PROMPT.md bytes, see prompt.source_sha256>"] if message is not None else list(argv_inner)
    st["delivery"] = path
    st["t_delivery_runner"] = now()
    r = hcio.run_bg(name, f"lmark={run_id}", st["jail_root"], j.argv(argv_inner))
    t = r["address"]
    st["terminal"] = {"name": name, "address": t}
    save_state(d, st)
    log(f"run {run_id}: started {name} ({t}), delivery {path}")

    runner_infra = None
    first_text, t0 = None, None
    turn0 = 0
    if path == "hc-send-notes-off":
        g = {}
        deadline = now() + WARMUP_LIMIT_S
        while now() < deadline:
            hcio.wait(t, 30)
            g = hcio.get(t)
            if endstate.terminal_state(g) in ("idle", "done") or g.get("state") != "live":
                break
        turn0 = g.get("turn", 0) or 0
        st["t_delivery_runner"] = now()
        sr = hcio.send_if_idle(t, prompt)
        st["send_result"] = sr
    deadline = now() + DELIVERY_WAIT_S
    while now() < deadline:
        files = session.session_files(sess_host)
        first_text, t0 = session.first_user_message(files["main"])
        if first_text is not None:
            break
        g = hcio.get(t)
        if g.get("state") != "live":
            break
        hcio.wait_quiet(t, 5)
    if first_text is None:
        runner_infra = "prompt-not-delivered: no user message in session.jsonl within %d s" % DELIVERY_WAIT_S
    else:
        dsha = sha256_bytes(first_text.encode("utf-8"))
        st["delivered_sha256"], st["delivered_bytes"] = dsha, len(first_text.encode("utf-8"))
        st["prompt_match"] = dsha == src_sha
        st["wrapper_seen"] = "<hc from=" in first_text
        if not st["prompt_match"]:
            runner_infra = "prompt-mismatch"
            log("prompt MISMATCH: stopping the agent")
            hcio.interrupt(t)
    st["t0"] = t0
    save_state(d, st)

    # ------------------------------------------------------------- wait for the end (RFC-0003 sections 6-9)
    window = float(st["stall_window_s"])
    last_progress = now()
    longest_gap = 0.0
    sig = {"session": session.progress_signature(sess_host), "workspace": tree_signature(work_host),
           "engine": None, "telemetry": None}
    eng0 = engine_counters()
    sig["engine"] = (eng0 or {}).get("vllm:generation_tokens_total"), (eng0 or {}).get("vllm:prompt_tokens_total")
    observed, fired_at, pending_jobs = None, None, None
    g = hcio.get(t)
    exit_info = {}
    while runner_infra is None:
        left = window - (now() - last_progress)
        # while omp works, `hc wait` ends at the end of its turn; while it is idle (path B before the turn, or
        # background jobs still running) it would return at once, so wait quietly instead
        if endstate.terminal_state(g) == "working":
            hcio.wait(t, max(5, min(60, left)))
        else:
            hcio.wait_quiet(t, max(5, min(60, left)))
        g = hcio.get(t)
        # progress
        changed = []
        s1 = session.progress_signature(sess_host)
        if s1 != sig["session"]:
            changed.append("session")
            sig["session"] = s1
        w1 = tree_signature(work_host)
        if w1 != sig["workspace"]:
            changed.append("workspace")
            sig["workspace"] = w1
        # engine counters (relay /metrics) stand in for telemetry.progress while the telemetry module is absent
        e1 = engine_counters() if h is None else None
        if e1 is not None:
            ek = (e1.get("vllm:generation_tokens_total"), e1.get("vllm:prompt_tokens_total"))
            if ek != sig["engine"] or (e1.get("vllm:num_requests_running") or 0) > 0:
                changed.append("engine")
            sig["engine"] = ek
        if h is not None:
            tp, _ = tel_call("progress", h)
            if tp is not None and tp != sig["telemetry"]:
                if sig["telemetry"] is not None:
                    changed.append("telemetry")
                sig["telemetry"] = tp
        tnow = now()
        if changed:
            longest_gap = max(longest_gap, tnow - last_progress)
            last_progress = tnow
        # end detection
        if g.get("state") != "live":
            observed = "exited"
            exit_info = {"exit_code": g.get("exit_code"), "signal": g.get("signal"),
                         "finished_ms": g.get("finished_ms")}
            break
        status, turn = endstate.terminal_state(g), g.get("turn", 0)
        if endstate.turn_ended(status, turn, turn0):
            hcio.wait_quiet(t, 3)  # settle: a tool may restart work right away (agentbench)
            g2 = hcio.get(t)
            if g2.get("state") == "live" and endstate.terminal_state(g2) == status and g2.get("turn", 0) == turn:
                if status == "blocked":
                    observed = "blocked"
                    break
                if status == "error":
                    observed = "error"
                    break
                jobs = background_jobs(st)
                if jobs:
                    if pending_jobs is None:
                        log(f"turn ended with {jobs} background job(s) running: the run goes on")
                    pending_jobs = jobs
                    continue
                st["background_jobs_at_end"] = jobs
                observed = "done"
                break
        if tnow - last_progress >= window:
            longest_gap = max(longest_gap, tnow - last_progress)
            fired_at = tnow
            observed = "stalled"
            log(f"watchdog: no progress for {window:.0f} s")
            break
    t_end_seen = now()

    stop_res, terr = (None, None)
    if h is not None:
        stop_res, terr = tel_call("stop", h)
        if terr:
            st["errors"].append(terr)

    # save the screen, then stop the agent
    screen = hcio.read(t)
    (d / "artifacts/logs").mkdir(parents=True, exist_ok=True)
    (d / "artifacts/logs/screen-end.txt").write_text(screen)
    final = g if g.get("state") != "live" else kill_terminal(t)
    (d / "artifacts/runner/terminal.json").write_text(json.dumps(final, indent=1))
    hcio.rm(t)

    files = session.session_files(sess_host)
    summ = session.summarize(files)
    if observed == "done" or observed in ("blocked", "error"):
        t_end = summ["last_assistant"] or summ["last_event"] or t_end_seen
    elif observed == "exited":
        fm = exit_info.get("finished_ms")
        t_end = fm / 1000.0 if fm else t_end_seen
    elif observed == "stalled":
        t_end = fired_at
    else:
        t_end = t_end_seen
    evidence = []
    if observed in ("error", "exited", "stalled") and system["kind"] != "null-agent":
        ev, err = tel_call("infra_evidence", str(d), iso(t_end), window_s=INFRA_WINDOW_S)
        if err:
            st["errors"].append(err)
        evidence = list(ev or [])
    state, reason, charged = endstate.classify(observed or "exited", evidence, runner_infra,
                                               exit_code=exit_info.get("exit_code"),
                                               background_jobs=st.get("background_jobs_at_end") or 0)
    st.update(phase="ran", observed=observed, end_state=state, end_reason=reason, charged_to=charged,
              t_end=t_end, t_end_seen=t_end_seen, exit_info=exit_info, watchdog={
                  "stall_window_s": window, "fired": observed == "stalled", "fired_at": fired_at,
                  "longest_gap_s": round(longest_gap, 1),
                  "progress_sources": ["session.jsonl", "workspace"] + (["telemetry.progress"] if h is not None
                                                                         else ["engine counters (relay /metrics)"])},
              telemetry_stop=stop_res if isinstance(stop_res, (dict, list, str, int, float, type(None))) else None,
              engine_at_end=engine_counters())
    save_state(d, st)
    log(f"run {run_id}: {state}{f' ({reason})' if reason else ''}; wall {None if not t0 else round(t_end - t0, 1)} s")
    return st


# ---------------------------------------------------------------------------------------------------- record

KIND = [("artifacts/session-warmup/", "warmup-session"), ("artifacts/session/", "session"),
        ("artifacts/workspace-final", "workspace"), ("artifacts/telemetry/", "telemetry"),
        ("artifacts/logs/relay", "relay-log"), ("artifacts/logs/engine", "engine-log"), ("artifacts/logs/", "log"),
        ("artifacts/harness/", "harness"), ("artifacts/profile/", "profile"), ("artifacts/runner/", "runner"),
        ("artifacts/sandbox-check", "sandbox-check")]


def kind_of(rel):
    if rel.endswith("changes.jsonl"):
        return "changes"
    for prefix, k in KIND:
        if rel.startswith(prefix):
            return k
    return "artifact"


def omp_version(binary):
    try:
        out = subprocess.run([binary, "--version"], capture_output=True, text=True, timeout=60).stdout.strip()
    except (OSError, subprocess.SubprocessError):
        return None, None
    m = re.search(r"(\d+\.\d+\.\d+)", out)
    return (m.group(1) if m else None), out


def host_build():
    cpu = None
    try:
        cpu = next((l.split(":", 1)[1].strip() for l in open("/proc/cpuinfo") if l.startswith("model name")), None)
    except OSError:
        pass
    mem = None
    try:
        mem = next((int(l.split()[1]) for l in open("/proc/meminfo") if l.startswith("MemTotal")), None)
    except OSError:
        pass
    osr = None
    try:
        osr = next((l.split("=", 1)[1].strip().strip('"') for l in open("/etc/os-release")
                    if l.startswith("PRETTY_NAME=")), None)
    except OSError:
        pass
    return {"alias": "build-01", "cpu": cpu, "cpu_threads": os.cpu_count(),
            "ram_gib": round(mem / 1048576, 1) if mem else None,
            "software": {"os": osr, "kernel": platform.release()}}


def write_private_hosts():
    p = STORE / "hosts.private.json"
    data = {"build-01": platform.node(),
            "inference-01": "Incus remote gpu-host-os, container gpu-workbench (project arcak-svc)",
            "note": "private alias-to-hostname map (decision 8); never copied into a record"}
    if not p.exists() or json.loads(p.read_text()) != data:
        p.write_text(json.dumps(data, indent=1) + "\n")
    p.chmod(0o600)


def parse_models_yml_vision(path):
    try:
        text = Path(path).read_text()
    except OSError:
        return None
    m = re.search(r"input:\s*\[([^\]]*)\]", text)
    if not m:
        return None
    return "image" in m.group(1)


def harness_block(st, system, missing):
    if system["kind"] == "null-agent":
        nb = RUNNER / "lmark_core/null_agent.py"
        h = {"name": "lmark-null-agent", "version": (st.get("runner_commit") or "")[:12] or None,
             "binary_sha256": sha256_file(nb), "profile_template": None, "profile_sha256": None, "profile_files": [],
             "roles": None, "thinking": None, "approval_mode": None, "auto_approve": None, "argv": st.get("argv"),
             "switches": None, "switches_source": None, "skills_loaded": [], "context_files_loaded": [],
             "vision_input": None,
             "hc": {"version": hcio.version(), "notes": hcio.notes_setting(), "wrapper_seen": st.get("wrapper_seen")}}
        for k in ("profile_template", "profile_sha256", "roles", "thinking", "approval_mode", "auto_approve",
                  "switches", "switches_source", "vision_input"):
            missing.append({"field": f"harness.{k}", "reason": "not applicable: the null agent has no profile or model"})
        return h
    binary = st["toolchain"]["omp"]
    ver, raw = omp_version(binary)
    flat = config_values(st.get("effective_config") or {})
    argv = st.get("argv") or []

    def cfg(key):
        return flat.get(key)

    def flag(f):
        return f in argv
    sw, src = {}, {}

    def put(name, value, source):
        sw[name], src[name] = value, source
    put("offline", bool(cfg("models.offline")) or flag("--offline"),
        f"config models.offline={cfg('models.offline')}; argv --offline={flag('--offline')}")
    put("spotlight", not (bool(cfg("models.noSpotlight")) or flag("--no-spotlight")),
        f"config models.noSpotlight={cfg('models.noSpotlight')}; argv --no-spotlight={flag('--no-spotlight')}")
    put("judge_restricted", bool(cfg("models.noJudge")) or flag("--no-judge"),
        f"config models.noJudge={cfg('models.noJudge')}; argv --no-judge={flag('--no-judge')}")
    put("web_search", bool(cfg("web_search.enabled")), f"config web_search.enabled={cfg('web_search.enabled')}")
    put("otlp_export", bool(cfg("telemetry.otlpExportEnabled")),
        f"config telemetry.otlpExportEnabled={cfg('telemetry.otlpExportEnabled')}")
    put("skills", bool(cfg("skills.enabled")) and not flag("--no-skills"),
        f"config skills.enabled={cfg('skills.enabled')}; argv --no-skills={flag('--no-skills')}")
    put("context_files", not flag("--no-context-files"), "argv --no-context-files (omp has no config key)")
    put("extensions", bool(cfg("extensions")) and not flag("--no-extensions"),
        f"config extensions={cfg('extensions')}; argv --no-extensions={flag('--no-extensions')}")
    put("rules", not flag("--no-rules"), "argv --no-rules (omp has no config key)")
    put("title", not flag("--no-title"), f"argv --no-title (config title.generator={cfg('title.generator')})")
    put("advisor", bool(cfg("advisor.enabled")) or flag("--advisor"),
        f"config advisor.enabled={cfg('advisor.enabled')}; argv --advisor={flag('--advisor')}")
    put("prewalk", bool(cfg("prewalk.enabled")) and not flag("--no-prewalk"),
        f"config prewalk.enabled={cfg('prewalk.enabled')}; argv --no-prewalk={flag('--no-prewalk')}")
    put("lsp", bool(cfg("lsp.enabled")) and not flag("--no-lsp"), f"config lsp.enabled={cfg('lsp.enabled')}")
    home = Path(st["jail_root"]) / "home"
    mcp_files = [p.relative_to(home).as_posix() for p in home.rglob("mcp*.json")]
    put("mcp", bool(mcp_files), f"MCP config files in the profile: {mcp_files or 'none'}; omp has no global switch")
    commit = git("log", "-1", "--format=%H", "--", f"profiles/{system['profile_template']}")
    dirty = bool(git("status", "--porcelain", "--", f"profiles/{system['profile_template']}"))
    agent = home / ".omp/profiles" / PROFILE_NAME / "agent"
    h = {
        "name": "omp", "version": ver, "binary_sha256": sha256_file(binary),
        "profile_template": f"{system['profile_template']}@{commit}{'+dirty' if dirty else ''}" if commit else None,
        "profile_sha256": st.get("profile_sha256"), "profile_files": st.get("profile_files"),
        "roles": {r: (st.get("roles") or {}).get(r) for r in ROLES},
        "thinking": system.get("thinking"),
        "approval_mode": cfg("tools.approvalMode"),
        "auto_approve": flag("--auto-approve"),
        "argv": argv,
        "switches": sw, "switches_source": src,
        "skills_loaded": [], "context_files_loaded": [],
        "vision_input": parse_models_yml_vision(agent / "models.yml"),
        "hc": {"version": hcio.version(), "notes": hcio.notes_setting(), "wrapper_seen": st.get("wrapper_seen")},
    }
    if h["profile_template"] is None:
        missing.append({"field": "harness.profile_template", "reason": "template not committed in git"})
    for r in ROLES:
        if h["roles"][r] is None:
            missing.append({"field": f"harness.roles.{r}", "reason": "role not set in the effective config"})
    files = session.session_files(Path(st["jail_root"]) / "home/sessions")
    sk, cf = session.skills_and_context_files(files)
    h["skills_loaded"], h["context_files_loaded"] = sk, cf
    if h["hc"]["wrapper_seen"] is None:
        missing.append({"field": "harness.hc.wrapper_seen", "reason": "no user message to inspect"})
    return h


def tokens_or_null(acc, prefix, missing):
    out = {}
    for k in ("input", "cache_read", "cache_write", "output", "reasoning"):
        if k in (acc.get("_none") or set()) and k not in acc:
            out[k] = None
            missing.append({"field": f"{prefix}.{k}", "reason": "not reported in session.jsonl usage"})
        else:
            out[k] = acc.get(k, 0)
    return out


def usage_block(st, system, missing):
    home = Path(st["jail_root"]) / "home"
    files = session.session_files(home / "sessions")
    s = session.summarize(files)
    tot = tokens_or_null(s["totals"], "usage", missing)
    per_model = []
    for i, pm in enumerate(s["per_model"]):
        per_model.append({"model": pm["model"], "requests": pm["requests"],
                          **tokens_or_null(pm, f"usage.per_model.{i}", missing)})
    aux = []
    for i, a in enumerate(s["auxiliary"]):
        aux.append({"purpose": a["purpose"], "model": a.get("model"), "requests": a["requests"],
                    **tokens_or_null(a, f"usage.auxiliary.{i}", missing)})
        if a.get("model") is None:
            missing.append({"field": f"usage.auxiliary.{i}.model", "reason": "not reported"})
    wfiles = session.session_files(home / "warmup-sessions")
    wreq = session.count_requests(wfiles)
    pre = {"requests": len(wreq), "input": 0, "cache_read": 0, "cache_write": 0, "output": 0, "reasoning": 0,
           "purposes": sorted({r["purpose"] for r in wreq})}
    for r in wreq:
        for k in ("input", "cache_read", "cache_write", "output", "reasoning"):
            pre[k] += r["usage"].get(k) or 0
    t0, t_end = st.get("t0"), st.get("t_end")
    in_run = [r for r in wreq if r["ts"] and t0 and t_end and t0 <= r["ts"] <= t_end]
    local = system["kind"] != "null-agent" and (system.get("serving") or {}).get("kind") == "local"
    u = {**tot, "turns": s["turns"], "tool_calls": s["tool_calls"], "compactions": s["compactions"],
         "subagents": s["subagents"], "cost_usd": None,
         "cost_source": "local" if local else None, "requests": s["requests"], "per_model": per_model,
         "auxiliary": aux, "prepare_usage": pre, "warmup_requests_in_run": len(in_run)}
    missing.append({"field": "usage.cost_usd", "reason": "local system: no price (RFC-0006 section 6); energy "
                                                         "stands beside it" if local else "null agent: no cost"})
    if u["cost_source"] is None:
        missing.append({"field": "usage.cost_source", "reason": "null agent: no model"})
    served = [{"model": pm["model"], "requests": pm["requests"],
               "source": "session.jsonl assistant messages (agent-writable; relay capture is RFC-0016)"}
              for pm in s["per_model"]]
    return u, served, s, files


def environment_block(st, missing):
    j = make_jail(st)
    desc = j.describe()
    live = st.get("environment_lock_live") or {}
    tc = st["toolchain"]
    omp_ver, _ = omp_version(tc["omp"])

    def tool(x, path=None):
        if not x:
            return None
        return {"version": x.get("version"), "path": path or x.get("path"), "sha256": x.get("binary_sha256")}
    toolchain = {"omp": {"version": omp_ver, "path": taskmanifest.tilde(tc["omp"]), "sha256": sha256_file(tc["omp"])},
                 "node": tool(live.get("node")), "chromium": tool(live.get("chromium")),
                 "python3": tool(live.get("python3")), "git": tool(live.get("git"))}
    for k, v in toolchain.items():
        if v is None:
            missing.append({"field": f"environment.toolchain.{k}", "reason": "not found on the build host"})
    sc = st.get("sandbox_check") or {"passed": None, "ran_at": None, "checks": None}
    env = {
        "isolation": "bubblewrap", "official": False, "label": JAIL_LABEL,
        "bubblewrap_version": desc["bubblewrap_version"], "image_digest": None,
        "toolchain": toolchain, "toolchain_digest": live.get("runtime_digest"),
        "limits": None,
        "network": {"mode": "shared host network namespace (loopback relay, npm registry)", "egress": None},
        "jail": {"namespaces": desc["namespaces"], "new_session": desc["new_session"],
                 "new_session_tested": "omp 19.2.1 TUI renders, takes input and reports status to herdr under "
                                       "--new-session (2026-11-28); the kernel also has dev.tty.legacy_tiocsti=0",
                 "die_with_parent": True, "clearenv": True, "env_names": desc["env_names"], "root": desc["root"],
                 "writable": desc["writable"]},
        "mounts": [{**m, "source": taskmanifest.tilde(m["source"]) if m["source"] else None} for m in desc["mounts"]],
        "sandbox_check": {"passed": sc.get("passed"), "ran_at": sc.get("ran_at"), "checks": sc.get("checks")},
    }
    missing.append({"field": "environment.image_digest", "reason": "not applicable: first-light bubblewrap jail "
                                                                   "(the disposable container comes by 0.3)"})
    missing.append({"field": "environment.limits", "reason": "the first-light jail sets no CPU, memory, disk or "
                                                             "process limits"})
    missing.append({"field": "environment.network.egress", "reason": "shared networking: no egress allowlist in the "
                                                                     "first-light jail"})
    for i, m in enumerate(env["mounts"]):
        if m["source"] is None:
            missing.append({"field": f"environment.mounts.{i}.source", "reason": f"{m['kind']} has no host source"})
    if env["toolchain_digest"] is None:
        missing.append({"field": "environment.toolchain_digest", "reason": "environment lock not measured"})
    return env


def telemetry_block(st, system, d, files, missing):
    if system["kind"] == "null-agent":
        reason = "not applicable: the null agent makes no model requests"
        block = {k: None for k in TELEMETRY_KEYS}
        missing.extend({"field": f"telemetry.{k}", "reason": reason} for k in TELEMETRY_KEYS)
        return block
    paths = [str(p) for p in files["main"] + files["subagents"]]
    res, err = tel_call("summarize", str(d), iso(st.get("t0")), iso(st.get("t_end")), paths)
    if err or not isinstance(res, (tuple, list)) or len(res) != 2:
        reason = err or "telemetry.summarize returned no (block, missing) pair"
        if telemetry is None:
            reason = "telemetry module not installed"
        block = {k: None for k in TELEMETRY_KEYS}
        missing.extend({"field": f"telemetry.{k}", "reason": reason} for k in TELEMETRY_KEYS)
        return block
    block, tmiss = res
    block = dict(block or {})
    for k in TELEMETRY_KEYS:
        if k not in block:
            block[k] = None
            missing.append({"field": f"telemetry.{k}", "reason": "not returned by telemetry.summarize"})
    for m in tmiss or []:
        f = m.get("field", "")
        missing.append({"field": f if f.startswith("telemetry.") else f"telemetry.{f}", "reason": m.get("reason", "")})
    return block


def fill_nulls(rec, missing, defaults):
    have = {m["field"] for m in missing}
    for p in val.null_paths(rec):
        if not val.covered(p, have):
            missing.append({"field": p, "reason": defaults.get(p, "not measured")})
            have.add(p)


def record(run_id):
    d = run_dir_of(run_id)
    global log
    log = Log(d / "artifacts/logs/runner.log")
    st = load_state(d)
    if st.get("phase") not in ("ran", "prepare-failed"):
        raise SystemExit(f"run {run_id} is in phase {st.get('phase')}; record needs a finished run")
    system = load_system(st["system_id"])
    manifest, lock = taskmanifest.load(st["task"])
    home = Path(st["jail_root"]) / "home"
    art = d / "artifacts"
    # artifacts
    for src, dst in ((home / "sessions", art / "session"), (home / "warmup-sessions", art / "session-warmup")):
        if src.is_dir():
            shutil.copytree(src, dst, dirs_exist_ok=True,
                            ignore=lambda dirpath, names: [n for n in names if n.endswith(".lock.os")])
    tarp = art / "workspace-final.tar.zst"
    if not tarp.exists():
        p = subprocess.run(["tar", "--zstd", "--sort=name", "-cf", str(tarp), "-C", st["jail_root"], "work"],
                           capture_output=True, text=True, timeout=3600)
        if p.returncode != 0:
            st["errors"].append(f"workspace tar failed: {p.stderr[-300:]}")
    (art / "runner").mkdir(parents=True, exist_ok=True)
    (art / "runner/system.json").write_text(json.dumps({k: v for k, v in system.items() if not k.startswith("_")},
                                                       indent=1))
    shutil.copy2(REPO / "tasks" / st["task"] / "task.json", art / "runner/task.json")
    missing = []
    t0, t_end = st.get("t0"), st.get("t_end")
    harness = harness_block(st, system, missing)
    if system["kind"] == "null-agent":
        serv, smiss = serving.null_serving("not applicable: the null agent uses no model server")
        missing.extend(smiss)
        inference = None
        missing.append({"field": "hosts.inference", "reason": "not applicable: the null agent uses no model server"})
    else:
        try:
            facts = serving.remote_facts()
            models = serving.relay_models()
            (art / "harness").mkdir(parents=True, exist_ok=True)
            (art / "harness/serving-facts.json").write_text(json.dumps(facts, indent=1))
            serv = serving.serving_block(facts, models, missing)
            inference = {"alias": "inference-01", "cpu": facts.get("cpu"), "cpu_threads": None, "ram_gib": None,
                         "software": {"os": None, "kernel": facts.get("kernel")}, "gpus": serv.get("gpus")}
            missing.append({"field": "hosts.inference.cpu_threads",
                            "reason": f"the container sees {facts.get('container_threads')} threads, not the host's"})
            missing.append({"field": "hosts.inference.ram_gib",
                            "reason": f"the container sees a {round((facts.get('container_mem_kb') or 0) / 1048576, 1)}"
                                      " GiB limit, not the host's RAM"})
            missing.append({"field": "hosts.inference.software.os", "reason": "the container shows its own OS"})
            if facts.get("kernel") is None:
                missing.append({"field": "hosts.inference.software.kernel", "reason": "not read from the container"})
        except Exception as e:
            serv, smiss = serving.null_serving(f"engine probe failed: {e}")
            missing.extend(smiss)
            inference = None
            missing.append({"field": "hosts.inference", "reason": f"engine probe failed: {e}"})
    if system["kind"] != "null-agent":
        mt = re.search(r"maxTokens:\s*(\d+)", (home / ".omp/profiles" / PROFILE_NAME / "agent/models.yml").read_text()
                       if (home / ".omp/profiles" / PROFILE_NAME / "agent/models.yml").exists() else "")
        if mt and serv.get("sampling"):
            serv["sampling"]["sent"]["max_tokens"] = int(mt.group(1))
            serv["sampling"]["source"] += "; sent.max_tokens from models.yml maxTokens (sent as max_tokens)"
            missing[:] = [m for m in missing if m["field"] != "serving.sampling.sent.max_tokens"]
    hosts = {"build": host_build(), "inference": inference}
    write_private_hosts()
    env = environment_block(st, missing)
    src_sha = manifest["prompt_sha256"]
    prompt = {"source_path": manifest.get("prompt_path"), "source_sha256": src_sha,
              "source_bytes": manifest.get("prompt_bytes"), "delivered_sha256": st.get("delivered_sha256"),
              "delivered_bytes": st.get("delivered_bytes"), "delivery": st.get("delivery"),
              "match": st.get("prompt_match")}
    for k in ("delivered_sha256", "delivered_bytes", "match"):
        if prompt[k] is None:
            missing.append({"field": f"prompt.{k}", "reason": "no user message reached session.jsonl"})
    usage, served, summ, files = usage_block(st, system, missing)
    times = {
        "t_prepare_start": iso(st.get("t_prepare_start")), "t_warmup_start": iso(st.get("t_warmup_start")),
        "t_warmup_end": iso(st.get("t_warmup_end")), "t_delivery_runner": iso(st.get("t_delivery_runner")),
        "delivery_to_t0_s": round(t0 - st["t_delivery_runner"], 3) if t0 and st.get("t_delivery_runner") else None,
        "clock_skew_s": 0.0,
        "clock_source": "build host CLOCK_REALTIME; the runner and the jail share one kernel clock",
        "t0": iso(t0), "t_end": iso(t_end), "t_end_seen": iso(st.get("t_end_seen")),
        "wall_s": round(t_end - t0, 3) if t0 and t_end else None,
        "end_state": st.get("end_state"), "end_reason": st.get("end_reason"), "charged_to": st.get("charged_to"),
        "watchdog": {k: (iso(v) if k == "fired_at" else v) for k, v in (st.get("watchdog") or {}).items()} or None,
    }
    if system["kind"] == "null-agent":
        for k in ("t_warmup_start", "t_warmup_end"):
            missing.append({"field": f"times.{k}", "reason": "not applicable: the null agent has no warm-up"})
    if times["end_reason"] is None:
        missing.append({"field": "times.end_reason", "reason": "none: the run ended done"})
    if times["watchdog"] and times["watchdog"].get("fired_at") is None:
        missing.append({"field": "times.watchdog.fired_at", "reason": "the watchdog did not fire"})
    tel = telemetry_block(st, system, d, files, missing)
    commit, dirty = st.get("runner_commit"), st.get("runner_dirty")
    rec = {
        "versions": {"spec": SPEC, "record_schema": "measurements/1", "task": st["task"],
                     "task_version": manifest["task_version"], "runner_commit": commit, "runner_dirty": dirty},
        "run": {"id": run_id, "n": st["n"], "uid": st["uid"], "system_id": st["system_id"],
                "model": system.get("model"), "system_key": "", "config_key": "", "time_key": "",
                "rerun_of": st.get("rerun_of"), "official": False, "labels": {},
                "terminal": (st.get("terminal") or {}).get("name"), "recorded_at": iso(now())},
        "harness": harness, "serving": serv, "hosts": hosts, "environment": env, "prompt": prompt, "times": times,
        "usage": usage, "served_by": served, "telemetry": tel, "preview": None, "gate": None,
        "manifest_sha256": "", "missing": missing,
    }
    if system.get("model") is None:
        missing.append({"field": "run.model", "reason": "the null agent is scored as no model"})
    if rec["run"]["rerun_of"] is None:
        missing.append({"field": "run.rerun_of", "reason": "first attempt, not a rerun"})
    missing.append({"field": "preview", "reason": "the owner preview runs after the record (RFC-0007)"})
    missing.append({"field": "gate", "reason": "null until RFC-0008"})
    if commit is None:
        missing.append({"field": "versions.runner_commit", "reason": "runner not in a git checkout"})
    fill_nulls(rec, missing, {})
    # de-duplicate missing entries, keep order
    seen, uniq = set(), []
    for m in missing:
        key = (m["field"], m["reason"])
        if key not in seen:
            seen.add(key)
            uniq.append(m)
    rec["missing"] = uniq
    sk, ck, tk = keys.compute_keys(rec)
    rec["run"].update(system_key=sk, config_key=ck, time_key=tk)
    # registry
    reg_p = STORE / "systems.json"
    reg = json.loads(reg_p.read_text()) if reg_p.exists() else {}
    reg_conflict = None
    if st["system_id"] in reg and reg[st["system_id"]]["system_key"] != sk:
        reg_conflict = (f"systems.json maps {st['system_id']} to {reg[st['system_id']]['system_key']}; this run "
                        f"computes {sk}: the system changed, give it a new system id")
    elif st["system_id"] not in reg:
        reg[st["system_id"]] = {"system_key": sk, "first_run": run_id}
        reg_p.write_text(json.dumps(reg, indent=1, sort_keys=True) + "\n")
    # state (final) and manifest; from here on the runner log goes to stdout only (the log file is an artifact)
    log("record: writing manifest.json and measurements.json")
    log.path = None
    st["phase"] = "recorded"
    st["registry_conflict"] = reg_conflict
    save_state(d, st)
    files_m = []
    for p in sorted(art.rglob("*")):
        if p.is_file() and not p.is_symlink():
            rel = p.relative_to(d).as_posix()
            files_m.append({"path": rel, "sha256": sha256_file(p), "bytes": p.stat().st_size, "kind": kind_of(rel)})
    mbytes = (json.dumps({"run": run_id, "files": files_m}, indent=1) + "\n").encode()
    (d / "manifest.json").write_bytes(mbytes)
    rec["manifest_sha256"] = sha256_bytes(mbytes)
    (d / "measurements.json").write_text(json.dumps(rec, indent=1, ensure_ascii=False) + "\n")
    # read-only: the record files and every artifact; the run dir stays writable for preview.json and annotations
    for p in [d / "measurements.json", d / "manifest.json"] + [d / f["path"] for f in files_m]:
        p.chmod(0o444)
    for p in sorted(art.rglob("*"), reverse=True):
        if p.is_dir():
            p.chmod(0o555)
    art.chmod(0o555)
    res = val.validate(d)
    log("validate:\n" + val.report(res))
    if reg_conflict:
        log("REGISTRY: " + reg_conflict)
    return all(ok for _, _, ok, _ in res) and not reg_conflict, rec


# ---------------------------------------------------------------------------------------------------- CLI

def cmd_validate(target):
    d = Path(target)
    if not (d / "measurements.json").exists():
        d = STORE / target
    res = val.validate(d)
    print(val.report(res))
    return 0 if all(ok for _, _, ok, _ in res) else 1


def main(argv=None):
    ap = argparse.ArgumentParser(prog="lmark", description=__doc__.split("\n\n")[0])
    sub = ap.add_subparsers(dest="cmd", required=True)

    def common(p):
        p.add_argument("--task", required=True)
        p.add_argument("--system", required=True)
        p.add_argument("--stall-window", type=float, default=DEFAULT_STALL_S,
                       help="watchdog window in seconds (RFC-0003 section 8; default 1800)")
        p.add_argument("--rerun-of")
        p.add_argument("--no-new-session", action="store_true", help="do not pass --new-session to bwrap")
        p.add_argument("--allow-env-drift", action="store_true")
    common(sub.add_parser("prepare"))
    p = sub.add_parser("run")
    p.add_argument("run_id")
    p.add_argument("--delivery", choices=["auto", "a", "b"], default="auto",
                   help="a: initial message (path A); b: hc send with notes off (path B)")
    sub.add_parser("record").add_argument("run_id")
    p = sub.add_parser("go")
    common(p)
    p.add_argument("--delivery", choices=["auto", "a", "b"], default="auto")
    sub.add_parser("validate").add_argument("target")
    sub.add_parser("sandbox-check").add_argument("run_id")
    p = sub.add_parser("task-manifest")
    p.add_argument("--task", required=True)
    p.add_argument("--hidden-dir")
    a = ap.parse_args(argv)

    if a.cmd == "task-manifest":
        m, lock = taskmanifest.write(a.task, jailmod.default_toolchain(), a.hidden_dir)
        print(json.dumps(m, indent=1))
        return 0
    if a.cmd == "validate":
        return cmd_validate(a.target)
    if a.cmd == "sandbox-check":
        d = run_dir_of(a.run_id)
        st = load_state(d)
        res = sandbox_check(d, st, name_suffix=f"re{int(now()) % 100000}")
        print(json.dumps(res, indent=1))
        return 0 if res.get("passed") else 1
    if a.cmd == "prepare":
        rid = prepare(a.task, a.system, a.stall_window, a.rerun_of, not a.no_new_session, a.allow_env_drift)
        print(rid)
        return 0
    if a.cmd == "run":
        st = run(a.run_id, a.delivery)
        print(json.dumps({k: st.get(k) for k in ("end_state", "end_reason", "charged_to")}))
        return 0
    if a.cmd == "record":
        ok, _ = record(a.run_id)
        return 0 if ok else 1
    if a.cmd == "go":
        rid = prepare(a.task, a.system, a.stall_window, a.rerun_of, not a.no_new_session, a.allow_env_drift)
        run(rid, a.delivery)
        ok, rec = record(rid)
        t = rec["times"]
        print(json.dumps({"run": rid, "dir": str(STORE / rid), "end_state": t["end_state"],
                          "wall_s": t["wall_s"], "prompt_match": rec["prompt"]["match"], "valid": ok}))
        return 0 if ok else 1
    return 2


if __name__ == "__main__":
    sys.exit(main())
