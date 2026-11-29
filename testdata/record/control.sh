#!/usr/bin/env bash
# Run on the build host with Herdr access and current bin/lmark binaries.
set -euo pipefail
umask 077
repo=$(git rev-parse --show-toplevel)
cd "$repo"
out=$(realpath "$1")
test -d "$out"
export LMARK_REPO="$repo" LMARK_RUN_STORE="$out/runs" LMARK_JAIL_ROOT="$out/jails"
export LMARK_VERIFIER_ROOT="$out/verifier" LMARK_GUARD_TERMINALS=none
export LMARK_WATCH_TERMINALS=
lmark="$repo/bin/lmark"
mock="$repo/testdata/record/mock.py"
common=(--task 01-viewer --system null --guard none --allow-env-drift)

"$lmark" go "${common[@]}" --skip-app-gate >"$out/off.log"
"$lmark" go "${common[@]}" --record --skip-app-gate >"$out/zero.log"
zero=01-viewer/null/2
for n in 1 2; do
    "$lmark" verify "$zero" >"$out/zero-verify-$n.json"
done
cmp "$out/zero-verify-1.json" "$out/zero-verify-2.json"

coproc MOCK { exec python3 "$mock" upstream; }
mock_pid=$MOCK_PID
trap 'kill "$mock_pid" 2>/dev/null || true' EXIT
read -r -t 10 port <&"${MOCK[0]}"
export LMARK_W14_PORT="$port" LMARK_W14_REAL_RELAY="$repo/bin/lmark-relay"
cat >"$out/lmark-relay-mock" <<'RELAY'
#!/usr/bin/env bash
set -euo pipefail
test "${!#}" = --null-agent
args=("$@")
unset 'args[-1]'
exec "$LMARK_W14_REAL_RELAY" "${args[@]}" --upstream-tcp "127.0.0.1:$LMARK_W14_PORT"
RELAY
chmod 0700 "$out/lmark-relay-mock"
export LMARK_RELAY_BIN="$out/lmark-relay-mock"
"$lmark" prepare "${common[@]}" --record >"$out/multi.log"
multi=$(tail -n 1 "$out/multi.log")
state="$LMARK_RUN_STORE/$multi/artifacts/runner/state.json"
read -r jail relay < <(python3 - "$state" <<'PY'
import json, sys
with open(sys.argv[1]) as f:
    state = json.load(f)
print(state["jail_root"], state["relay"]["port"])
PY
)
cp "$mock" "$jail/home/tmp/record-mock.py"
"$lmark" jail-exec "$multi" -- /usr/bin/python3 /tmp/record-mock.py client "$relay" \
    "$LMARK_RUN_STORE/$multi/artifacts/record" "$LMARK_VERIFIER_ROOT" >"$out/client.log"
grep -Fqx 'mock client passed' < <(tr -d '\r' <"$out/client.log")
"$lmark" jail-exec "$multi" -- /usr/bin/python3 /tmp/record-mock.py app >"$out/app.log"
"$lmark" run "$multi" --record --guard none --skip-app-gate >>"$out/multi.log"
"$lmark" record "$multi" >>"$out/multi.log"
for n in 1 2; do
    "$lmark" verify "$multi" >"$out/multi-verify-$n.json"
done
cmp "$out/multi-verify-1.json" "$out/multi-verify-2.json"
"$lmark" preview --addr 127.0.0.1 "$multi" >"$out/preview.log"
"$lmark" preview --stop "$multi" >>"$out/preview.log"
"$lmark" preview --addr 127.0.0.1 "$multi" >>"$out/preview.log"
"$lmark" preview --stop "$multi" >>"$out/preview.log"
"$lmark" verify "$multi" >"$out/multi-post-preview.json"
cmp "$out/multi-verify-1.json" "$out/multi-post-preview.json"
python3 -B "$repo/testdata/record/check.py" "$out" "$zero" "$multi" "$lmark"

unset LMARK_RELAY_BIN
"$lmark" prepare "${common[@]}" --record >"$out/loss.log"
lost=$(tail -n 1 "$out/loss.log")
"$lmark" run "$lost" --record --guard none --skip-app-gate >>"$out/loss.log"
python3 - "$LMARK_RUN_STORE/$lost/artifacts/record" <<'PYLOSS'
import json, sys
from pathlib import Path
folder = Path(sys.argv[1])
path, = folder.glob("relay-*.jsonl")
lines = path.read_bytes().splitlines(keepends=True)
index = next(i for i, line in enumerate(lines) if json.loads(line)["kind"] == "request_open")
path.rename(path.with_suffix(".original.tmp"))
path.write_bytes(b"".join(lines[:index] + lines[index+1:]))
PYLOSS
"$lmark" record "$lost" >>"$out/loss.log"
set +e
"$lmark" verify "$lost" >"$out/loss-verify.json"
code=$?
set -e
test "$code" -eq 1
python3 - "$out/loss-verify.json" <<'PYLOSS'
import json, sys
with open(sys.argv[1]) as f:
    result = json.load(f)
assert "authentic_incomplete_capture: relay_producer_count_mismatch" in result["reasons"]
assert "authentic_incomplete_capture: unmatched_request_terminal" in result["reasons"]
assert "bad_signature" not in result["reasons"]
print(json.dumps({"tamper": "lost producer event before sealing", "exit": 1, "reasons": result["reasons"]}))
PYLOSS
