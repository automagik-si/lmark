#!/usr/bin/env python3
"""The null agent (RFC-0003 section 12). Runs in the jail in place of omp, with omp's argv shape.

It takes the positional message (the last argument that is not a flag value), writes the received bytes to
<session-dir>/received-message.txt and a one-message session.jsonl in omp's format (so the runner's byte check reads
it exactly like an omp session), writes nothing to the workspace, and exits 0.
"""
import json
import os
import sys
import time
import uuid

VALUE_FLAGS = {"--profile", "--model", "--thinking", "--session-dir", "--approval-mode", "--cwd", "--mode",
               "--config", "--add-dir", "--smol", "--slow", "--plan", "--tools", "--max-time", "--max-cost"}


def main(argv):
    session_dir, message, i = None, None, 0
    while i < len(argv):
        a = argv[i]
        if a in VALUE_FLAGS:
            if a == "--session-dir" and i + 1 < len(argv):
                session_dir = argv[i + 1]
            i += 2
            continue
        if not a.startswith("--"):
            message = a
        i += 1
    if session_dir is None:
        print("null agent: no --session-dir", file=sys.stderr)
        return 2
    now = time.time()
    ts = time.strftime("%Y-%m-%dT%H:%M:%S", time.gmtime(now)) + f".{int((now % 1) * 1000):03d}Z"
    os.makedirs(session_dir, exist_ok=True)
    sid = str(uuid.uuid4())
    if message is not None:
        with open(os.path.join(session_dir, "received-message.txt"), "wb") as f:
            f.write(message.encode("utf-8", "surrogateescape"))
    events = [{"type": "session", "version": 3, "id": sid, "timestamp": ts, "cwd": os.getcwd(),
               "agent": "lmark-null-agent"}]
    if message is not None:
        events.append({"type": "message", "id": "u1", "parentId": None, "timestamp": ts,
                       "message": {"role": "user", "content": [{"type": "text", "text": message}],
                                   "timestamp": int(now * 1000)}})
    name = time.strftime("%Y-%m-%dT%H-%M-%S", time.gmtime(now)) + f"_{sid}.jsonl"
    with open(os.path.join(session_dir, name), "w") as f:
        for e in events:
            f.write(json.dumps(e, ensure_ascii=False) + "\n")
    print(f"null agent: received {0 if message is None else len(message.encode())} bytes; exiting 0")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
