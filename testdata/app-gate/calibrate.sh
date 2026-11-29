#!/usr/bin/env bash
set -euo pipefail

if [[ $# != 3 ]]; then
  echo 'usage: calibrate.sh <lmark-binary> <sealed-null-5-dir> <hidden-fixtures-dir>' >&2
  exit 2
fi
repo=$(git rev-parse --show-toplevel)
lmark=$(realpath "$1")
null=$(realpath "$2")
hidden=$(realpath "$3")
scratch=$(mktemp -d "${TMPDIR:-/tmp}/lmark-gate-calibration.XXXXXXXX")
export LMARK_RUN_STORE="$scratch/runs"
printf 'Calibration evidence %s\n' "$scratch"

seal() {
  python3 - "$null/measurements.json" "$1" "$2" <<'PY'
import hashlib, json, pathlib, sys

source, folder, identifier = sys.argv[1:]
root = pathlib.Path(folder)
archive = root / 'artifacts/workspace-final.tar.zst'
record = json.loads(pathlib.Path(source).read_bytes())
record['run']['id'] = identifier
record['run']['n'] = int(identifier.rsplit('/', 1)[1])
record['gate'] = None
record['missing'].append({'field': 'gate', 'reason': 'fixture before app gate'})
manifest = json.dumps({
    'run': identifier,
    'files': [{'path': 'artifacts/workspace-final.tar.zst', 'bytes': archive.stat().st_size,
               'sha256': hashlib.file_digest(archive.open('rb'), 'sha256').hexdigest()}]
}).encode()
(root / 'manifest.json').write_bytes(manifest)
record['manifest_sha256'] = hashlib.sha256(manifest).hexdigest()
(root / 'measurements.json').write_text(json.dumps(record))
PY
}

check() {
  local name=$1 id=$2 observed expect=$3
  local dir="$scratch/$name/artifacts/gate"
  observed=0
  "$lmark" gate --hidden-fixtures "$hidden" --output "$dir" "$id" >"$scratch/$name.json" || observed=$?
  "$lmark" validate "$id" >"$scratch/$name.validate"
  if [[ $observed != "$expect" ]]; then
    jq -c '{passed,checks:(.checks|with_entries(select(.value.status != "pass")))}' "$scratch/$name.json"
    printf '%s gate exit %s expected %s\n' "$name" "$observed" "$expect"
    return 1
  fi
  case "$name" in
    good)
      jq -e '.passed and all(.checks[]; .status == "pass")' "$scratch/$name.json" >/dev/null
      jq -e '.["public.1440_observed_target_types"] | .worker > 0 and .service_worker > 0' "$dir/metadata.json" >/dev/null
      ;;
    public-only) jq -e '.checks["public.1440.data"].status == "pass" and .checks["hidden.1440.data"].status == "fail" and .checks["hidden.390.data"].status == "fail"' "$scratch/$name.json" >/dev/null ;;
    blank-mobile) jq -e '.checks["public.1440.pixels"].status == "pass" and .checks["public.390.pixels"].status == "fail" and .checks["hidden.390.pixels"].status == "fail"' "$scratch/$name.json" >/dev/null ;;
    delayed-exception) jq -e '.checks["public.1440.console"].status == "fail" and .checks["hidden.390.console"].status == "fail"' "$scratch/$name.json" >/dev/null ;;
    denied-egress)
      jq -e '.checks.egress.status == "fail" and .checks.egress.observed > 0' "$scratch/$name.json" >/dev/null
      rg -q 'process-tree connect non-loopback denied' "$dir/public.serve.network.log"
      rg -q 'chromium request external-origin denied' "$dir/public.1440.cdp.network.log"
      ;;
    null) jq -e '.checks.manifest.status == "fail"' "$scratch/$name.json" >/dev/null ;;
  esac
  printf '%s gate exit %s, sealed record validates\n' "$name" "$observed"
}

nullCopy="$LMARK_RUN_STORE/01-viewer/null/5"
mkdir -p "$(dirname "$nullCopy")"
cp -a "$null" "$nullCopy"

names=(good public-only blank-mobile delayed-exception denied-egress)
pids=()
for i in "${!names[@]}"; do
  name=${names[$i]}
  id="01-viewer/null/$((i+10))"
  dir="$LMARK_RUN_STORE/$id"
  work="$scratch/work-$name"
  mkdir -p "$work" "$dir/artifacts"
  cp "$repo/testdata/app-gate/"{lmark.json,build.mjs,serve.mjs} "$work/"
  printf '%s\n' "$name" >"$work/case.txt"
  cp -a "$repo/tasks/01-viewer/starter/fixtures" "$work/fixtures"
  if [[ $name == public-only ]]; then
    mkdir -p "$work/retained-public/results"
    while IFS= read -r -d '' result; do
      path=${result#"$work/fixtures/results/"}
      mkdir -p "$work/retained-public/results/$(dirname "$path")"
      cp "$result" "$work/retained-public/results/$path"
    done < <(find "$work/fixtures/results" -name result.json -print0)
  fi
  tar --sort=name --zstd -cf "$dir/artifacts/workspace-final.tar.zst" -C "$work" .
  seal "$dir" "$id"
  expected=1
  if [[ $name == good ]]; then expected=0; fi
  check "$name" "$id" "$expected" &
  pids+=("$!")
done
check null 01-viewer/null/5 1 &
pids+=("$!")
status=0
for pid in "${pids[@]}"; do wait "$pid" || status=1; done
exit "$status"
