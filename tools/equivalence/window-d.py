#!/usr/bin/env python3
"""Run one RFC-0058 D window from the build host under the W38 owner and compute guards.

  window-d.py stage probe|<arm>|series-d59         stage the tools into a new private directory
  window-d.py probe <dir> --go-ahead <ref>         the no-timing probe window (D plan item 1)
  window-d.py diag <dir> --go-ahead <ref>          the DSpark short-context diagnostic (W56)
  window-d.py fit <dir> --go-ahead <ref>           the RFC-0059 route A and B probes
  window-d.py fitc <dir> --go-ahead <ref>          the RFC-0059 route C probes (A and B together)
  window-d.py <arm> <dir> --go-ahead <ref>         one arm, or one RFC-0059 route: launch, capacity proof, re-gate
                                                   (a route with the conv-tail fix first takes its fit readings)
  window-d.py series-entry <dir>                   the W38 entry checks for series-d59.sh: owner terminals, no lmark run
  window-d.py series-engine <dir> <action> <route> [tag]
                                                   series_engine.py on the workbench: enter, start, verify <tag>, restore
  window-d.py series-labels <route>                the run labels of a DSpark series, one `--label k=v` per line

Every window starts from the verified frozen launch, stops it, and ends by restoring and
verifying it (argv, six patch digests, config digest, 262144). Nothing here times a run.
"""
import argparse
import json
from pathlib import Path, PurePosixPath
import signal
import subprocess
import sys

from window import INCUS, OwnerEvents, checked_snapshot, herdr_boundary, read_json, say
from window2 import ROOT, WRAPPER, no_compute_processes, verify

HERE = Path(__file__).resolve().parent
RESULTS = PurePosixPath("/models/results")
SOURCE = ROOT / "inkling-equivalence-1"
PREVIOUS = ROOT / "inkling-equivalence-2"
JAIL = ROOT / "offline-root"
W53_PREFLIGHT_SHA = "3a4408beec2aab4d3ddc4e99cd74885de0ee1047957d36f93fc7e398b9095687"
PROBE_UNIT = "d-probe"
# Windows made of probes: the mode names the plan in arms/ that probe.py runs.
PLANS = {"probe": "probe-window", "diag": "dspark-diag-window", "fit": "dspark-fit-window",
         "fitc": "dspark-route-c-window"}
# Staged for series-d59.sh, which runs a route launch as serve-agent through series_engine.py. Not a window.
SERIES = "series-d59"
IDLE = {"running": 0.0, "waiting": 0.0}
LABEL = ("NVFP4 + SM89 patches; RFC-0058 A failed under gate/3, coding 3/4; "
         "D cleared via Patch 5 op-test + fixture-v2")
# RFC-0059 section 3: every DSpark-at-256k window, record and report adds this to the D label.
DSPARK_LABEL = "DSpark new system row; greedy check failed (W56)"


def label(mode, arm=None):
    if arm and arm.get("route"):
        # MAX_SEQS is part of the route C launch (RFC-0059 clarification), so its value is in the label.
        seqs = f"; MAX_SEQS={arm['env']['MAX_SEQS']}" if arm["route"] == "C" else ""
        # RFC-0059 amendment: the fix's own SHA-256 goes with every probe, gate and series record.
        fix = f"; conv_tail_fix={arm['overlay']['sha256']}" if arm.get("overlay") else ""
        return f"{LABEL}; {DSPARK_LABEL}; rfc0059_route={arm['route']}{seqs}{fix}"
    if mode == "fitc":
        return f"{LABEL}; {DSPARK_LABEL}; rfc0059_route=C"
    return f"{LABEL}; {DSPARK_LABEL}" if mode == "fit" else LABEL


def unit_of(arm):
    """serve-agent for an RFC-0058 arm; an RFC-0059 route runs as its own unit, with its own log."""
    return arm.get("unit", "serve-agent")


def tool(directory, script, *args):
    return (*WRAPPER, str(directory / "equivalence" / script), *map(str, args))


def probe_names(plan="probe-window"):
    probes = json.loads((HERE / "arms" / f"{plan}.json").read_text())["probes"]
    names = [probe["name"] for probe in probes]
    if probes[-1]["kind"] != "frozen" or len(set(names)) != len(names):
        raise ValueError("the probe window must end on the frozen launch")
    return names


def arm_file(name):
    arm = json.loads((HERE / "arms" / f"{name}.json").read_text())
    if arm["arm"] != name:
        raise ValueError(f"arms/{name}.json declares another arm")
    return arm


def probe_stages(directory, names, plan="probe-window"):
    """One in-container command per probe, in the window's order; the last restores the frozen launch."""
    return [(name, tool(directory, "probe.py", "--plan", plan, name, directory)) for name in names]


FIT_PLAN = "dspark-route-c-fix-window"


def fit_stages(directory, arm):
    """RFC-0059 section 1 before the gate, in the same window: the fixed launch as d-probe, its fit readings
    (KV line, the 262,080-token request, peak card memory, the five W56 prompts), then stopped. A launch that
    does not fit ends the window."""
    if not arm.get("overlay"):
        return []
    (name,) = [probe["name"] for probe in json.loads((HERE / "arms" / f"{FIT_PLAN}.json").read_text())["probes"]
               if probe.get("arm") == arm["arm"]]
    return [("fit-readings", tool(directory, "probe.py", "--plan", FIT_PLAN, "--require-fit", name, directory))]


def arm_stages(directory, arm):
    """The re-gate of one arm after its launch: the commands of D plan item 3, in order."""
    gate3 = directory / "gate3"
    fixture = directory / "fixture-v2"
    seed = 'install -d -m 700 "$2" && cp -p "$1/manifest.json" "$1/manifest.sha256" "$1/reference.json" "$2/"'
    own_log = () if unit_of(arm) == "serve-agent" else ("--log", f"/models/logs/{unit_of(arm)}.log")
    stages = [
        ("arm-snapshot", tool(directory, "arm_runtime.py", "snapshot", "--arm", arm["arm"])),
        ("capacity", tool(directory, "capacity.py", directory, *own_log)),
        ("gate3-seed", (*INCUS, "sh", "-c", seed, "sh", str(SOURCE), str(gate3))),
        ("gate3-candidate", tool(directory, "gate.py", "--jail", JAIL, "candidate", gate3)),
        ("gate3-score", tool(directory, "gate3.py", SOURCE, PREVIOUS, gate3,
                             "--arm-candidate", gate3 / "candidate.json",
                             "--arm-snapshot", directory / "arm-snapshot.json")),
        # Route B only, before the 40 slots: a failed check closes the route without spending them.
        *([("prefix-cache", tool(directory, "prefix_cache.py", directory))]
          if "prefix-cache-150k" in arm["regate"] else []),
        ("fixture-v2-seed", tool(directory, "fixture-v2/run.py", "seed", fixture, W53_PREFLIGHT_SHA)),
        ("fixture-v2-ready", tool(directory, "fixture-v2/run.py", "ready", fixture, W53_PREFLIGHT_SHA)),
        ("fixture-v2-nvfp4", tool(directory, "fixture-v2/run.py", "nvfp4", fixture, W53_PREFLIGHT_SHA)),
        ("fixture-v2-score", tool(directory, "fixture-v2/run.py", "score", fixture, W53_PREFLIGHT_SHA)),
    ]
    if "greedy-token-match" in arm["regate"]:
        stages.append(("greedy-speculative", tool(directory, "dspark_greedy.py", "speculative", directory)))
    return stages


SERIES_ACTIONS = ("enter", "start", "verify", "restore")


def series_command(directory, action, route=None, tag=None):
    """One series_engine.py action in the staged series directory."""
    check_directory(SERIES, directory)
    if action not in SERIES_ACTIONS or (action in ("start", "verify")) != bool(route) or (action == "verify") != bool(tag):
        raise ValueError("series-engine <dir> enter | start <route> | verify <route> <tag> | restore")
    arm = arm_file(route) if route else None
    if arm is not None and "route" not in arm:
        raise ValueError(f"{route} is not an RFC-0059 route launch")
    return tool(directory, "series_engine.py", action, directory, *(("--arm", route) if route else ()),
                *(("--tag", tag) if tag else ()))


def series_labels(route):
    """What every run of a DSpark series carries, as the pinned runner takes it: lowercase keys, key=value."""
    arm = arm_file(route)
    labels = {"rfc0058_d": LABEL, "rfc0059": DSPARK_LABEL, "rfc0059_route": arm["route"]}
    if arm["route"] == "C":
        labels["max_seqs"] = arm["env"]["MAX_SEQS"]
    if arm.get("overlay"):
        labels["conv_tail_fix"] = arm["overlay"]["sha256"]
    return labels


def check_directory(mode, directory):
    if directory.parent != RESULTS or not directory.name.startswith(f"d-{mode}."):
        raise ValueError(f"use the private workbench directory staged for this window: {RESULTS}/d-{mode}.<id>")
    return directory


def stage(mode):
    """Copy the committed tools into a new mode-700 workbench directory. Requires a clean tools tree."""
    if mode not in PLANS and mode != SERIES:
        arm_file(mode)
    repo = subprocess.check_output(("git", "-C", str(HERE), "rev-parse", "--show-toplevel"), text=True).strip()
    dirty = subprocess.check_output(("git", "-C", repo, "status", "--porcelain", "--", "tools/equivalence"),
                                    text=True).strip()
    if dirty:
        raise ValueError("commit tools/equivalence before staging it")
    commit = subprocess.check_output(("git", "-C", repo, "rev-parse", "HEAD"), text=True).strip()
    files = subprocess.check_output(("git", "-C", str(HERE), "ls-files", "-z"), text=True).rstrip("\0").split("\0")
    path = PurePosixPath(subprocess.check_output(
        (*INCUS, "mktemp", "-d", f"{RESULTS}/d-{mode}.XXXXXX"), text=True, timeout=30).strip())
    check_directory(mode, path)
    bundle = subprocess.check_output(("tar", "-C", str(HERE), "-cf", "-", *files), timeout=60)
    subprocess.run((*INCUS, "sh", "-c", 'install -d -m 700 "$1/equivalence" && tar -xf - -C "$1/equivalence"',
                    "sh", str(path)), input=bundle, check=True, timeout=60)
    put(path / "staged.json", json.dumps({"commit": commit, "mode": mode, "files": len(files)}) + "\n")
    print(path)
    return path


def put(path, text):
    """Write a new private file inside the container; never overwrite."""
    subprocess.run((*INCUS, "sh", "-c", 'umask 077; set -C; cat > "$1"', "sh", str(path)),
                   input=text.encode(), check=True, timeout=30)


def active(unit):
    return subprocess.run((*INCUS, "systemctl", "is-active", "--quiet", unit), timeout=15).returncode == 0


class Guards(OwnerEvents):
    """The W38 owner guard, with a stop file in every directory a stage reads one from."""

    def __init__(self, directory):
        self.directories = (directory, directory / "gate3", directory / "fixture-v2")
        super().__init__(directory / "operator-stop")

    def request_stop(self, reason):
        first = not self.stop.is_set()
        super().request_stop(reason)
        if first and self.live.is_set():
            subprocess.run((*INCUS, "sh", "-c", 'for d in "$@"; do [ -d "$d" ] && touch "$d/operator-stop"; done; :',
                            "sh", *map(str, self.directories[1:])), timeout=30)


def boundary(guards):
    herdr_boundary()
    terminals = read_json(("hc", "ls", "--json"))["terminals"]
    series = [row["address"] for row in terminals if row["state"] == "live" and "/" not in row["address"]
              and (row.get("name") or "").startswith("series-")]
    if series:
        raise ValueError(f"a timed series terminal is live: {series}")
    if guards.stop.is_set():
        raise ValueError("owner guard interrupted the window")


def run(mode, directory, go_ahead, dry_run=False):
    arm = None if mode in PLANS else arm_file(mode)
    stages = (probe_stages(directory, probe_names(PLANS[mode]), PLANS[mode]) if arm is None
              else arm_stages(directory, arm))
    before_launch = fit_stages(directory, arm) if arm else []
    runtime_tool = lambda *args: tool(directory, "arm_runtime.py", *args)  # noqa: E731
    baseline = (tool(directory, "dspark_greedy.py", "baseline", directory)
                if arm and "greedy-token-match" in arm["regate"] else None)
    if dry_run:
        for name, command in ([("ready", runtime_tool("ready", "--output", directory))]
                              + ([("greedy-baseline", baseline)] if baseline else []) + before_launch
                              + ([("arm-launch", runtime_tool("launch", "--arm", arm["arm"]))] if arm else [])
                              + stages + [("restore", runtime_tool("restore"))]):
            print(name, " ".join(command))
        return 0
    mode_bits = subprocess.check_output((*INCUS, "stat", "-c", "%a", str(directory)), text=True, timeout=30)
    if mode_bits.strip() != "700":
        raise ValueError("the window directory must have mode 700")
    guards = Guards(directory)
    original = None
    stopped = False
    outcome = {"window": mode, "label": label(mode, arm), "go_ahead": go_ahead, "stages": {}}

    def restore():
        for unit in {PROBE_UNIT, unit_of(arm or {})} - {"serve-agent"}:
            if active(unit):
                subprocess.run((*INCUS, "systemctl", "stop", unit), check=True, timeout=105)
        if active("serve-agent"):
            try:
                return checked_snapshot(runtime_tool("snapshot"), require_idle=False)
            except subprocess.CalledProcessError:
                # serve-agent is running an arm, or is unhealthy: stop it and start the frozen launch.
                say("serve-agent is not the frozen launch; stopping it")
                subprocess.run((*INCUS, "systemctl", "stop", "serve-agent"), check=True, timeout=105)
        no_compute_processes()
        say("restoring the frozen serve-agent launch")
        return checked_snapshot(runtime_tool("restore"), require_idle=False)

    def signal_stop(signum, _frame):
        guards.request_stop(f"operator signal {signum}")

    signal.signal(signal.SIGTERM, signal_stop)
    signal.signal(signal.SIGINT, signal_stop)
    code = 1
    try:
        for address, ready in guards.ready.items():
            if not ready.wait(timeout=15):
                raise ValueError(f"no initial owner status from {address}")
        boundary(guards)
        original = checked_snapshot(runtime_tool("ready", "--output", directory))
        guards.live.set()
        boundary(guards)
        say("window start;", mode, "; lead go-ahead", go_ahead, "; label:", outcome["label"])
        if baseline:
            # Lead ruling 6: the frozen launch must reproduce W48's greedy rows before any DSpark request.
            say("stage greedy-baseline (frozen launch)")
            if subprocess.run(baseline).returncode != 0:
                raise ValueError("the frozen launch did not reproduce W48: no DSpark request is sent")
            boundary(guards)
        stopped = True
        subprocess.run((*INCUS, "systemctl", "stop", "serve-agent"), check=True, timeout=105)
        no_compute_processes()
        boundary(guards)
        for name, command in before_launch:
            no_compute_processes()
            say("stage", name)
            outcome["stages"][name] = subprocess.run(command).returncode
            if outcome["stages"][name] != 0:
                raise ValueError(f"stage {name} exited {outcome['stages'][name]}: the launch does not fit")
            boundary(guards)
        if arm:
            say("stage arm-launch", arm["arm"], arm["field"], arm["baseline"], "->", arm["candidate"])
            launch = subprocess.run(runtime_tool("launch", "--arm", arm["arm"]), stdout=subprocess.PIPE)
            put(directory / "arm-launch.json", launch.stdout.decode())
            if launch.returncode != 0:
                outcome["stages"]["arm-launch"] = launch.returncode
                raise ValueError("the arm did not boot: recorded as a capacity failure, nothing is timed")
        for name, command in stages:
            boundary(guards)
            if arm is None:
                no_compute_processes()
            say("stage", name)
            done = subprocess.run(command, stdout=subprocess.PIPE if name in ("arm-snapshot", "fixture-v2-score")
                                  else None)
            outcome["stages"][name] = done.returncode
            if name == "arm-snapshot" and done.returncode == 0:
                put(directory / "arm-snapshot.json", done.stdout.decode())
            if name == "fixture-v2-score" and done.returncode == 0:
                verdict = json.loads(done.stdout)["verdict"]
                say("fixture-v2 verdict", verdict)
                outcome["fixture_v2"] = verdict
                if verdict != "pass":
                    raise ValueError("fixture-v2 did not pass on the arm")
            # A probe that records a refusal exits 0; any other failure ends the window and restores.
            if done.returncode != 0:
                raise ValueError(f"stage {name} exited {done.returncode}")
        boundary(guards)
        code = 0
    except (ValueError, OSError, subprocess.SubprocessError) as exc:
        outcome["stopped_by"] = str(exc)
        say("window stopped:", str(exc))
    finally:
        try:
            if original:
                final = restore() if stopped else checked_snapshot(runtime_tool("snapshot"), require_idle=False)
                if original["invocation"] == final["invocation"]:
                    if stopped:
                        raise ValueError("serve-agent kept its invocation across a stop")
                    say("original serve-agent invocation stayed active")
                else:
                    verify(original, final)
                if not guards.stop.is_set() and final["queue"] != IDLE:
                    raise ValueError("serve-agent queue was busy at the end of the window")
                outcome["restored_invocation"] = final["invocation"]
        finally:
            say("window outcome", json.dumps(outcome, separators=(",", ":")))
            if guards.live.is_set():
                say("window end")
            guards.close()
    return code


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("mode", help="stage, probe, diag, fit, or an arm name from arms/")
    parser.add_argument("directory", help="the staged private directory, or the mode to stage")
    parser.add_argument("rest", nargs="*", help="for series-engine: the action, the route launch and a tag")
    parser.add_argument("--go-ahead", help="reference to the lead's explicit GPU approval")
    parser.add_argument("--dry-run", action="store_true", help="print the stages and run nothing")
    args = parser.parse_args()
    if args.mode == "stage":
        stage(args.directory)
        return 0
    if args.mode == SERIES:
        parser.error("the series is started by series-d59.sh, not as a window")
    if args.mode == "series-labels":
        for key, value in series_labels(args.directory).items():
            print(f"{key}={value}")
        return 0
    if args.mode == "series-entry":
        check_directory(SERIES, PurePosixPath(args.directory))
        herdr_boundary()
        return 0
    if args.mode == "series-engine":
        command = series_command(PurePosixPath(args.directory), *args.rest)
        if args.dry_run:
            print(" ".join(command))
            return 0
        return subprocess.run(command).returncode
    if not args.go_ahead and not args.dry_run:
        parser.error("a window needs --go-ahead with the lead's approval")
    try:
        directory = check_directory(args.mode, PurePosixPath(args.directory))
    except ValueError as exc:
        parser.error(str(exc))
    return run(args.mode, directory, args.go_ahead, args.dry_run)


if __name__ == "__main__":
    sys.exit(main())
