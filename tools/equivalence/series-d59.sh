#!/bin/bash
# lmark 0.2 (D59, RFC-0059): N think-high task-1 runs, one at a time, on the route C launch with the conv-tail
# prefix-cache fix. That launch runs as the unit serve-agent for the whole series (the pinned runner reads only
# that unit); the frozen launch is restored and verified at the end, whatever happens in between.
#
#   series-d59.sh [N=5] [--dry-run]
#
# --dry-run runs the offline checks and prints every other command instead of running it.
set -u -o pipefail
D=/home/user/.local/share/lmark/lead
N=${1:-5}
DRY=${2:-}
REPO=${LMARK_TOOLS_REPO:-~/lmark}
WT=~/lmark/.claude/worktrees/series-02-D59
ROUTE=dspark-fit-c-fix-seqs4
SYSTEM=omp-19.2.1_inkling-2-mini_nvfp4-dspark_think-high
FIX=2129100c370562971ca4f37794e14de15fe875c83cdf575c497069b27e84d33b
RUNNER=e3f44992275e4eb5d85a352744e014e3a42a5660
PIN=7dfa8f372c29b374b61888fa4fbf996cbcae7dfb
BINARY=cd2b369bbff444a4784b7acc65daec4f6557eb81b0571a501236f9ec32c318ed
LOG=$D/series-d59-$(date -u +%Y%m%d).log
[ -n "$DRY" ] && LOG=$D/series-d59-dry-run.log
W=(python3 -B "$REPO/tools/equivalence/window-d.py")
R=
STARTED=

say() { echo "=== D59 $* at $(date -u +%FT%TZ)" | tee -a "$LOG"; }
run() { if [ -n "$DRY" ]; then echo "dry-run: $*" | tee -a "$LOG"; else "$@" 2>&1 | tee -a "$LOG"; fi; }
sha() { sha256sum < "$1" | cut -d' ' -f1; }
stop() { say "stopped: $*"; exit 1; }

finish() {
  code=$?
  if [ -n "$STARTED" ]; then
    say "restore the frozen serve-agent launch"
    run "${W[@]}" series-engine "$R" restore || { say "RESTORE FAILED: serve-agent needs the lead"; code=1; }
  fi
  say "series end, exit $code"
  exit $code
}

case "$N" in ''|*[!0-9]*|0) echo "usage: series-d59.sh [N=5] [--dry-run]"; exit 2;; esac
case "$DRY" in ''|--dry-run) ;; *) echo "usage: series-d59.sh [N=5] [--dry-run]"; exit 2;; esac

# Offline checks: the fix, the pinned runner worktree and its binary are the ones the gate and the report name.
say "series start, N=$N${DRY:+ (dry run)}; tools $(git -C "$REPO" rev-parse HEAD)"
[ "$(sha "$REPO/tools/equivalence/overlay/conv-tail-fix/lmark_conv_tail_fix.py")" = "$FIX" ] \
  || stop "the conv-tail fix in $REPO is not $FIX"
[ -z "$(git -C "$REPO" status --porcelain -- tools/equivalence)" ] || stop "tools/equivalence in $REPO has changes"
[ "$(git -C "$WT" rev-parse HEAD)" = "$PIN" ] || stop "$WT is not at $PIN"
[ "$(git -C "$WT" rev-parse HEAD~1)" = "$RUNNER" ] || stop "$WT is not one commit on top of the runner $RUNNER"
[ "$(git -C "$WT" diff --name-only HEAD~1 HEAD)" = "systems/$SYSTEM.json" ] \
  || stop "the commit on top of the runner adds more than systems/$SYSTEM.json"
[ -z "$(git -C "$WT" status --porcelain --untracked-files=all)" ] || stop "$WT has changes"
[ "$(sha "$WT/bin/lmark")" = "$BINARY" ] || stop "bin/lmark in $WT is not the recorded binary $BINARY"
mapfile -t LABELS < <("${W[@]}" series-labels "$ROUTE") || stop "no series labels"
printf '%s\n' "${LABELS[@]}" | grep -qx "conv_tail_fix=$FIX" || stop "the route launch does not declare the fix $FIX"
printf '%s\n' "${LABELS[@]}" | grep -qx "rfc0059_route=C" || stop "the route launch is not route C"
printf '%s\n' "${LABELS[@]}" | grep -qx "max_seqs=4" || stop "the route launch is not MAX_SEQS 4"
ARGS=()
for label in "${LABELS[@]}"; do ARGS+=(--label "$label"); done
say "labels: ${LABELS[*]}"

# W38 entry checks, then the frozen launch verified and idle as the baseline to restore.
trap finish EXIT
trap 'exit 130' INT TERM
if [ -n "$DRY" ]; then
  R=/models/results/d-series-d59.DRYRUN
  echo "dry-run: ${W[*]} stage series-d59" | tee -a "$LOG"
else
  R=$("${W[@]}" stage series-d59) || stop "could not stage the tools"
fi
say "series directory $R"
run "${W[@]}" series-entry "$R" || stop "entry checks failed: an owner terminal is working or an lmark run is live"
run "${W[@]}" series-engine "$R" enter || stop "serve-agent is not the idle frozen launch"

# One instance for the whole series, with a cold prefix cache.
STARTED=1
run "${W[@]}" series-engine "$R" start "$ROUTE" || stop "the route launch did not start as serve-agent"

cd "$WT" || stop "no $WT"
echo 10 > /proc/$$/autogroup 2>/dev/null
for i in $(seq 1 "$N"); do
  # Same invocation, argv, config, KV line and fix digest as at the start, and an idle queue.
  run "${W[@]}" series-engine "$R" verify "$ROUTE" "before-$i" || stop "serve-agent is not the series launch before run $i"
  shared=none
  hc ls --json 2>/dev/null | grep -q '"name":"w39-calibration-matrix"' && shared=w39-calibration-matrix
  say "run $i/$N start build_host_shared=$shared"
  run nice -n 10 bin/lmark go --task 01-viewer --system "$SYSTEM" --app-gate \
    --label nice=10 --label series=0.2-D59 "${ARGS[@]}" --label "build_host_shared=$shared"
  say "run $i/$N lmark go exit ${PIPESTATUS[0]}"
  run "${W[@]}" series-engine "$R" verify "$ROUTE" "after-$i" || stop "serve-agent is not the series launch after run $i"
done
say "all $N runs attempted"
