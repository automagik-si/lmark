#!/usr/bin/env python3
"""Run the pre-registered patch 5 operation test within a guarded window."""
import argparse
import json
import os
from pathlib import Path

import torch

import gate
import gate2
import runtime
from gate3_coding import idle_stack
from conv_mix_capture import check_captures, collect, stop_if_requested
from conv_mix_synthetic import synthetic

OPS = runtime.PACKAGES / "vllm/models/inkling2/nvidia/ops"
OPS_SHA = {
    "sconv.py": "982ece524f9efde091793f3128376f4690a35347cf6d12a7daf89c3d1b70e3a4",
    "attn_res.py": "39f8392a06c76980ebf7b1981894451ecf74501fa5b43791c1e46cf185589981",
}


def main():
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=("cpu", "entry", "synthetic", "capture", "check-captures"))
    parser.add_argument("directory", type=Path, nargs="?")
    parser.add_argument("--source", type=Path)
    args = parser.parse_args()
    torch.set_num_threads(2)
    if args.action == "cpu":
        synthetic()
        print("CPU oracle checks passed")
        return
    output = args.directory
    if (output is None or output.parent != Path("/models/results") or not output.name.startswith("w50-pre-d.")
        or output.resolve() != output or output.stat().st_mode & 0o777 != 0o700):
        parser.error("expected a private W50 evidence directory")
    if args.action != "check-captures":
        stop_if_requested(output)
    if args.action in {"entry", "capture"}:
        if args.source is None:
            parser.error("--source is required for entry and capture")
        gate2.pinned(args.source / "manifest.json", gate2.MANIFEST_SHA)
        manifest = gate.read(args.source / "manifest.json")
    if args.action == "entry":
        for name, digest in OPS_SHA.items():
            gate2.pinned(OPS / name, digest)
        state = idle_stack(manifest)
        gate.write(output / "entry.json", state)
        print(json.dumps(state))
    elif args.action == "synthetic":
        from vllm.models.inkling2.nvidia.ops.conv_mix import conv_mix

        gate.write(output / "synthetic.json", synthetic(conv_mix, lambda: stop_if_requested(output)))
    elif args.action == "capture":
        collect(output, manifest)
    else:
        gate.write(output / "captured.json", check_captures(output))


if __name__ == "__main__":
    main()
