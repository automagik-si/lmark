#!/usr/bin/env bash
# Build the teacher-forcing and 8192-token protocol extension to the frozen adapter.
set -euo pipefail
umask 077
here=$(cd -- "$(dirname -- "$0")" && pwd)
headers=$1
output=$2
build=$(mktemp -d "$(dirname -- "$output")/adapter-source.XXXXXX")
(
  cd "$here"
  printf '%s  reference.cpp\n' 26ef95038058ea384b2223a13e603975bd1e8027712387e4236cc0d597b3641b | sha256sum --check
  patch --batch --fuzz=0 --output "$build/reference.cpp" reference.cpp < reference-gate2.patch
  cp build-reference.sh "$build/"
)
bash "$build/build-reference.sh" "$headers" "$output"
