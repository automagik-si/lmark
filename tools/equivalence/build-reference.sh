#!/usr/bin/env bash
# Inside gpu-workbench. Compile the adapter against the installed build's API.
set -euo pipefail
source_dir=$1
output=$2
base=/models/engines/llama-mainline
lib=$base/llama-b12774
cuda=$base/cudart-llama-b12774-bin-ubuntu-cuda-13.5-x64
here=$(cd -- "$(dirname -- "$0")" && pwd)
export LD_LIBRARY_PATH="$lib:$cuda"
"$lib/llama-server" --version 2>&1 | grep -F 'build 12774, commit 171527522'
g++ -std=c++17 -O2 -Wall -Wextra -Werror -I"$source_dir/include" -I"$source_dir/ggml/include" \
  "$here/reference.cpp" -L"$lib" -Wl,-rpath,"$lib:$cuda" \
  -l:libllama.so.1 -l:libggml.so.1 -l:libggml-base.so.1 -o "$output"
