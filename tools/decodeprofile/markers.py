"""Engine-only marks. No CUDA synchronization is introduced."""
import json
import os
from pathlib import Path
import re
from time import perf_counter_ns

from torch.cuda import nvtx

OUTPUT = Path(os.environ["W46_OUTPUT"])
NAME = re.compile(r"cmpl-(w46-(?:8192|150000)-(?:before|trace|after))-")
active = None
position = 0
prompt_tokens = 0


def event(kind, **fields):
    now = perf_counter_ns()
    nvtx.mark(f"{kind}:{active}:{position}")
    with (OUTPUT / f"{active}.engine.jsonl").open("a") as stream:
        stream.write(json.dumps({"event": kind, "position": position, "ns": now, **fields}) + "\n")


def admit(request):
    global active, position, prompt_tokens
    match = NAME.match(request.request_id)
    if match:
        if active is not None:
            raise ValueError("overlapping W46 requests")
        active, position, prompt_tokens = match[1], 0, request.num_prompt_tokens
        event("w46-admit", prompt_tokens=prompt_tokens)


def scheduled(scheduler_output):
    if active is None:
        return
    assert len(scheduler_output.num_scheduled_tokens) == 1
    new = scheduler_output.scheduled_new_reqs
    cached = scheduler_output.scheduled_cached_reqs
    if new:
        (request,) = new
        request_id, computed = request.req_id, request.num_computed_tokens
    else:
        (request_id,) = cached.req_ids
        (computed,) = cached.num_computed_tokens
    assert NAME.match(request_id)[1] == active
    count = scheduler_output.num_scheduled_tokens[request_id]
    if position:
        assert count == 1 and computed + count == prompt_tokens + position
    event("w46-scheduled", computed=computed, context=computed + count)


def next_sample():
    if active is not None and position == 0:
        # This is the worker forward-to-sampler handoff; CUDA work can still
        # be running. Resolve the device boundary separately from the trace.
        nvtx.mark(f"w46-prefill-handoff:{active}:0")


def ready(outputs):
    global active, position
    if active is None:
        return
    for group in outputs.values():
        for output in group.outputs:
            assert NAME.match(output.request_id)[1] == active
            if output.new_token_ids:
                (token,) = output.new_token_ids
                position += 1
                event("w46-token-ready", token=token)
            if output.finished:
                active = None
                return
