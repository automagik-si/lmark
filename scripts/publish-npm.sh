#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
DIST_DIR="$ROOT_DIR/dist/npm"

DRY_RUN=0
OTP_FLAG=()
for arg in "$@"; do
  case "$arg" in
    --dry-run) DRY_RUN=1 ;;
    --otp=*) OTP_FLAG=("$arg") ;;
    *) echo "Usage: $0 [--dry-run] [--otp=123456]" >&2; exit 2 ;;
  esac
done

if [[ ! -d "$DIST_DIR/realism-bench" ]]; then
  echo "dist/npm not built yet — run ./scripts/build-npm.sh first." >&2
  exit 1
fi

if [[ "$DRY_RUN" -eq 0 ]]; then
  USER_NAME="$(npm whoami 2>/dev/null || true)"
  if [[ -z "$USER_NAME" ]]; then
    echo "Not logged in to registry.npmjs.org. Run: npm login" >&2
    exit 1
  fi
  echo "==> Publishing to npm as: $USER_NAME"
else
  echo "==> Dry-run publish check (no registry writes)"
fi

PACKAGES=(
  realism-bench-linux-x64
  realism-bench-linux-arm64
  realism-bench-darwin-arm64
  realism-bench-darwin-x64
  realism-bench
)

VERSION="$(node -p "require('$DIST_DIR/realism-bench/package.json').version")"

for dir in "${PACKAGES[@]}"; do
  pkg_name="$(node -p "require('$DIST_DIR/$dir/package.json').name")"
  if [[ "$DRY_RUN" -eq 0 ]] && npm view "${pkg_name}@${VERSION}" version >/dev/null 2>&1; then
    echo "==> Skipping ${pkg_name}@${VERSION} (already published)"
    continue
  fi
  echo "==> Publishing ${pkg_name}@${VERSION}"
  args=(publish --access public)
  if [[ "$DRY_RUN" -eq 1 ]]; then
    args+=(--dry-run)
  fi
  if [[ "${#OTP_FLAG[@]}" -gt 0 ]]; then
    args+=("${OTP_FLAG[@]}")
  fi
  (cd "$DIST_DIR/$dir" && npm "${args[@]}")
done

if [[ "$DRY_RUN" -eq 0 ]]; then
  MAIN_NAME="$(node -p "require('$DIST_DIR/realism-bench/package.json').name")"
  echo ""
  echo "==> Published! Anyone can now run: npx ${MAIN_NAME}"
fi
