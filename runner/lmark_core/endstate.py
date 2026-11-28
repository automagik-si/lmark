"""End-state classification (RFC-0003 section 7). Pure functions, so the rules are unit-tested on their own.

States: done, blocked, error, exited, stalled, infra-fail.
- done and blocked are always charged to the system.
- error, exited and stalled are charged to the system unless infra evidence exists (engine restart, failed engine
  health check, relay drop mid-stream, sandbox or host failure within the window before the end). With evidence
  the run ends as infra-fail, charged to infra, and end_reason keeps the observed state and the evidence lines.
  (RFC-0003's table says "charged to infra"; its ship test says a relay drop "ends the run as infra-fail". The
  runner follows the ship test, and the observed state stays readable in end_reason.)
- infra-fail is also what the runner itself detects: a prompt mismatch, a jail or launch failure, a vanished
  terminal.
"""

STATES = ("done", "blocked", "error", "exited", "stalled", "infra-fail")


def terminal_state(get):
    """The hc status string of an `hc get --json` result. hc get gives status as {app, state}; wait gives a string."""
    s = (get or {}).get("status")
    return s.get("state") if isinstance(s, dict) else s


def turn_ended(status, turn, turn0):
    """hc reports the end of an agent turn: done, blocked, error, or idle after the turn advanced."""
    if status in ("done", "blocked", "error"):
        return True
    return status == "idle" and (turn or 0) > (turn0 or 0)


def classify(observed, infra_evidence=(), runner_infra=None, exit_code=None, background_jobs=0):
    """(end_state, end_reason, charged_to).

    observed: one of done, blocked, error, exited, stalled (what hc, the process and the watchdog showed).
    infra_evidence: lines of mechanical infra evidence in the window before the end.
    runner_infra: a reason string when the runner itself saw an infra failure (prompt-mismatch, launch-failed ...).
    """
    if runner_infra:
        return "infra-fail", runner_infra, "infra"
    if observed not in ("done", "blocked", "error", "exited", "stalled"):
        return "infra-fail", f"unknown observed state {observed!r}", "infra"
    if observed == "done":
        if background_jobs:
            # Only reachable if the caller gave up waiting for jobs; recorded, not silently done.
            return "done", f"{background_jobs} background job(s) still listed at the end", "system"
        return "done", None, "system"
    if observed == "blocked":
        return "blocked", "omp waits for human input", "system"
    evidence = [str(x) for x in infra_evidence or () if str(x).strip()]
    base = observed if exit_code is None or observed != "exited" else f"exited (code {exit_code})"
    if evidence:
        return "infra-fail", base + "; infra evidence: " + " | ".join(evidence), "infra"
    reasons = {"error": "omp reported an error", "stalled": "no progress for the stall window"}
    return observed, reasons.get(observed, base), "system"
