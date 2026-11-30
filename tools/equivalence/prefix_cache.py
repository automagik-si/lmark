#!/usr/bin/env python3
"""RFC-0059 section 2, route B: the long-context prefix-cache check, inside gpu-workbench.

Conv-tail backs only the tail of each conv-state allocation, so a later request can
reuse a cached prefix only where a tail was kept. This check compares the target
model's next-token distribution on the cached path with the same prompt sent cold,
at three junctions of the frozen 150,000-token prompt P (gate/1 `early-150000`):

  repeat         P + 33 forced tokens, sent again
  shared-prefix  P, after two requests that ran 33 different tokens past P: they
                 share exactly the 150,000-token prefix, and the hit stops at the
                 tail the second of them kept at that junction
  extension      P + 96 tokens the engine generated, as an agent's next turn does

Each cached request is scored against its cold twin with gate/3's six-bin KL (tau
1e-6, same validity guard). Pass: every cached request reports a prefix hit of at
least 100,000 tokens and every cold one none, top-1 agrees on at least 90% of
positions, and mean KL is at most 0.10 nats, gate/3's absolute bar. Five cold
150,000-token prefills. Each request's wall time is recorded, next to the 87 s a
cold 150,000-token prefill took in W58; nothing is judged on it.

Order (W59, lead ruling "plan ok", 2026-11-30). W58's order could not pass on any
launch, the frozen one included, for two reasons the engine's own code shows:

  - Sparse retention keeps a sliding-window tail only at a prompt's replay
    boundaries. The first request at a shared prefix that is not a prompt end
    reports 0: it only pins the junction, and the next sibling hits there. So an
    unscored `junction-pin` request now precedes `shared-prefix-cached`.
  - The KV pool holds about one such request. A cold twin sent between a request
    and its cached twin evicts the blocks the cached one needs. So every cold twin
    now runs before its pair's first request or after its cached one.

`tests/test_conv_tail_fix.py` replays this plan on the engine's managers, CPU only.
"""
import argparse
import json
import math
import os
from pathlib import Path
import secrets
import sys
import time
import urllib.error
import urllib.request

KEY = "early-150000"
FORCED = 33
GENERATED = 96
MIN_HIT = 100000
URL = "http://127.0.0.1:8000/v1/completions"
# W58: one cold 150,000-token prefill, for the wall times this check records. Not a bar.
COLD_PREFILL_SECONDS = 87
# In order. `salt` names the cache the request uses. `cold` requests must report 0 cached tokens: a salt's
# first request, and `junction-pin`, the first request at a junction no earlier prompt ended on.
PLAN = (
    {"name": "shared-prefix-cold", "salt": "cold-1", "prompt": "bare", "ids": "reference", "cold": True},
    {"name": "seed", "salt": "shared", "prompt": "forced", "ids": "reference", "cold": True},
    {"name": "repeat-cached", "salt": "shared", "prompt": "forced", "ids": "reference", "cold": False},
    {"name": "junction-pin", "salt": "shared", "prompt": "other", "ids": "top5", "cold": True},
    {"name": "shared-prefix-cached", "salt": "shared", "prompt": "bare", "ids": "reference", "cold": False},
    {"name": "generate", "salt": "turn", "prompt": "bare", "ids": None, "cold": True, "max_tokens": GENERATED},
    {"name": "extension-cached", "salt": "turn", "prompt": "generated", "ids": "top5", "cold": False},
    {"name": "extension-cold", "salt": "cold-2", "prompt": "generated", "ids": "extension-cached", "cold": True},
)
# (junction, cold request, cached request)
PAIRS = (("shared-prefix", "shared-prefix-cold", "shared-prefix-cached"),
         ("repeat", "seed", "repeat-cached"),
         ("extension", "extension-cold", "extension-cached"))


def request(ids, salt, max_tokens=1, logprob_ids=None, top=None, min_tokens=0):
    """One greedy completion with gate/1's request settings; returns the choice and the usage."""
    import gate
    payload = {"model": gate.MODEL, "prompt": ids, "max_tokens": max_tokens, "temperature": 0, "seed": gate.SEED,
               "top_p": 1, "top_k": 0, "min_p": 0, "repetition_penalty": 1, "presence_penalty": 0,
               "frequency_penalty": 0, "stop": [], "stop_token_ids": [], "ignore_eos": False, "min_tokens": min_tokens,
               "add_special_tokens": False, "return_token_ids": True, "skip_special_tokens": False,
               "cache_salt": salt}
    if logprob_ids is not None:
        payload.update(logprobs=len(logprob_ids), logprob_token_ids=logprob_ids, return_tokens_as_token_ids=True)
    elif top:
        payload.update(logprobs=top, return_tokens_as_token_ids=True)
    client = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    call = urllib.request.Request(URL, json.dumps(payload).encode(), {"Content-Type": "application/json"})
    try:
        with client.open(call, timeout=900) as response:
            result = json.load(response)
    except urllib.error.HTTPError as exc:
        raise ValueError(f"vLLM returned {exc.code}: {exc.read(2000).decode(errors='replace')}") from exc
    (choice,) = result["choices"]
    if choice["prompt_token_ids"] != ids or result["usage"]["prompt_tokens"] != len(ids):
        raise ValueError("vLLM reported different input token IDs")
    return choice, result["usage"]


def cached_tokens(usage):
    return ((usage.get("prompt_tokens_details") or {}).get("cached_tokens")) or 0


def distribution(choice, ids=None):
    """The argmax and the log probabilities of five token IDs at the one generated position."""
    (argmax,) = choice["token_ids"]
    (row,) = choice["logprobs"]["top_logprobs"]
    found = {int(key.removeprefix("token_id:")): value for key, value in row.items()}
    if ids is None:
        ids = sorted(found, key=lambda token: (-found[token], token))[:5]
    if len(ids) != 5 or any(token not in found for token in ids):
        raise ValueError("the engine did not return the five requested token IDs")
    # vLLM's completion API maps -infinity to its OpenAI wire sentinel, as gate/1 records.
    return {"argmax": argmax, "ids": list(ids),
            "logprobs": [-math.inf if found[token] == -9999.0 else found[token] for token in ids]}


def score(rows):
    """gate/3's six-bin KL of each cached request against its cold twin, and the pass rule."""
    import gate2
    import gate3
    positions = []
    for junction, cold, cached in PAIRS:
        left, right = rows[cold], rows[cached]
        position = {"junction": junction, "cold": cold, "cached": cached, "ids": left["ids"],
                    "cold_argmax": left["argmax"], "cached_argmax": right["argmax"],
                    "cold_cached_tokens": left["cached_tokens"], "cached_tokens": right["cached_tokens"],
                    "prompt_tokens": right["prompt_tokens"], "cold_wall_seconds": left.get("wall_seconds"),
                    "cached_wall_seconds": right.get("wall_seconds")}
        if left["ids"] != right["ids"] or left["prompt_tokens"] != right["prompt_tokens"]:
            raise ValueError(f"{junction}: the two requests are not the same prompt and token IDs")
        try:
            value, cold_tail, cached_tail = gate3.coarse_kl(left["logprobs"], right["logprobs"], gate3.TAU)
            position.update(kl_nats=value, cold_residual=cold_tail, cached_residual=cached_tail)
        except ValueError as exc:
            position.update(kl_nats=math.inf, invalid=str(exc))
        positions.append(position)
    count = len(positions)
    matches = sum(row["cold_argmax"] == row["cached_argmax"] for row in positions)
    mean = math.fsum(row["kl_nats"] for row in positions) / count
    engaged = (all(row["cached_tokens"] >= MIN_HIT for row in positions)
               and all(rows[item["name"]]["cached_tokens"] == 0 for item in PLAN if item["cold"]))
    rules = {"top1": matches / count >= gate2.MIN_TOP1, "absolute": mean <= gate2.CEILING,
             "finite": all(math.isfinite(row["kl_nats"]) and "invalid" not in row for row in positions)}
    verdict = "inconclusive" if not engaged else "pass" if all(rules.values()) else "fail"
    return {"positions": positions, "top1_matches": matches, "top1_agreement": matches / count,
            "mean_kl_nats": mean, "max_kl_nats": max(row["kl_nats"] for row in positions),
            "cached_path_engaged": engaged, "rules": rules, "verdict": verdict,
            "settings": {"tau": gate3.TAU, "min_top1": gate2.MIN_TOP1, "ceiling_nats": gate2.CEILING,
                         "min_cached_tokens": MIN_HIT, "cold_prefill_seconds_w58": COLD_PREFILL_SECONDS}}


def collect(output, prompt, reference, send=request, nonce=None):
    """Send the seven requests in order, saving after each; return the scored result."""
    import gate
    import gate2
    path = output / "prefix-cache.json"
    with path.open("x"):
        pass
    nonce = nonce or secrets.token_hex(8)
    forced = prompt + [row["argmax"] for row in reference[:FORCED]]
    reference_ids = {"bare": [token for token, _ in reference[0]["top5"]],
                     "forced": [token for token, _ in reference[FORCED]["top5"]]}
    # As long as `forced` and different from its first token on: the two share exactly the prompt.
    turn = next(token for token in reference_ids["bare"] if token != forced[len(prompt)])
    prompts = {"bare": prompt, "forced": forced, "other": prompt + [turn] + forced[len(prompt) + 1:]}
    result = {"check": "RFC-0059 section 2 prefix-cache check", "prompt": KEY, "prompt_tokens": len(prompt),
              "forced_tokens": FORCED, "generated_tokens": GENERATED, "utc_start": gate.stamp(),
              "status": "incomplete", "requests": {}}
    rows = result["requests"]
    gate.write(path, gate2.json_values(result))
    try:
        for item in PLAN:
            if (output / "operator-stop").exists():
                raise ValueError("operator stopped the window at a request boundary")
            name = item["name"]
            salt = f"rfc0059-prefix:{item['salt']}:{nonce}"
            row = rows[name] = {"cache_salt": salt, "cold": item["cold"], "utc_start": gate.stamp()}
            gate.write(path, gate2.json_values(result))
            ids = prompts[item["prompt"]]
            started = time.monotonic()
            if item["ids"] is None:
                # min_tokens holds EOS back: the turn only has to be 96 tokens the engine decoded itself.
                choice, usage = send(ids, salt, max_tokens=item["max_tokens"], min_tokens=item["max_tokens"])
                tokens = choice["token_ids"]
                if len(tokens) != GENERATED or gate.EOS in tokens:
                    raise ValueError(f"the generated turn is not {GENERATED} tokens without EOS")
                prompts["generated"] = prompt + tokens
                row.update(tokens=tokens, finish_reason=choice["finish_reason"])
            else:
                wanted = (None if item["ids"] == "top5" else rows[item["ids"]]["ids"] if item["ids"] in rows
                          else reference_ids[item["prompt"]])
                choice, usage = send(ids, salt, logprob_ids=wanted, top=5)
                row.update(distribution(choice, wanted))
            row.update(prompt_tokens=usage["prompt_tokens"], cached_tokens=cached_tokens(usage),
                       wall_seconds=round(time.monotonic() - started, 3), utc_end=gate.stamp())
            gate.write(path, gate2.json_values(result))
            print(f"{row['utc_end']} prefix-cache {name} prompt={row['prompt_tokens']} "
                  f"cached={row['cached_tokens']} wall={row['wall_seconds']}s", flush=True)
        result.update(score(rows), status="complete")
    except Exception as exc:
        result["error"] = f"{type(exc).__name__}: {exc}"[:2000]
        raise
    finally:
        result["utc_end"] = gate.stamp()
        gate.write(path, gate2.json_values(result))
    return result


def route_of(output):
    """The RFC-0059 route launch a window directory belongs to."""
    import arm_runtime
    if output.parent != Path("/models/results") or not output.name.startswith("d-") or "." not in output.name:
        raise ValueError("use the private <d-ARM.id> window directory on the workbench")
    arm = arm_runtime.load_arm(output.name.split(".", 1)[0].removeprefix("d-"))
    if "prefix-cache-150k" not in arm["regate"]:
        raise ValueError(f"{arm['arm']} does not declare the prefix-cache check")
    return arm


def main():
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("output", type=Path, help="the route's private window directory")
    args = parser.parse_args()
    output = args.output.resolve()
    try:
        arm = route_of(output)
    except ValueError as exc:
        parser.error(str(exc))
    import arm_runtime
    import gate2
    manifest, reference, _ = gate2.frozen(arm_runtime.SOURCE)
    arm_runtime.idle_arm_stack(manifest, arm)
    result = collect(output, manifest["prompts"][KEY]["ids"], reference["prompts"][KEY])
    print(json.dumps({key: result[key] for key in ("verdict", "rules", "top1_matches", "mean_kl_nats",
                                                    "max_kl_nats", "cached_path_engaged")}
                     | {"cached_tokens": {row["junction"]: row["cached_tokens"] for row in result["positions"]},
                        "wall_seconds": {name: row.get("wall_seconds") for name, row in result["requests"].items()}},
                     indent=2, default=str))
    return {"pass": 0, "fail": 1}.get(result["verdict"], 2)


if __name__ == "__main__":
    sys.exit(main())
