"""Prepare a private, version-checked Python package overlay."""
import ast
import json
import os
from pathlib import Path
import shutil

from runtime import PACKAGES, sha


def substitute(text, edits):
    for anchor, replacement in edits:
        if text.count(anchor) != 1:
            raise ValueError(f"unrecognized overlay anchor: {anchor.strip()}")
        text = text.replace(anchor, replacement, 1)
    return text


def edit(file, text):
    original = sha(file)
    ast.parse(text, filename=str(file))
    file.rename(file.with_suffix(".py.upstream"))
    file.write_text(text)
    return {"original": original, "instrumented": sha(file)}


def wrap_method(text, cls, name, label):
    tree = ast.parse(text)
    (owner,) = [node for node in tree.body if isinstance(node, ast.ClassDef) and node.name == cls]
    (method,) = [node for node in owner.body if isinstance(node, ast.FunctionDef) and node.name == name]
    body = method.body
    if ast.get_docstring(method) is not None:
        body = body[1:]
    lines = text.splitlines(keepends=True)
    start, end = body[0].lineno - 1, method.end_lineno
    lines[start:end] = ["        with w46_nvtx.range(" + label + "):\n",
                        *["    " + line if line.strip() else line for line in lines[start:end]]]
    return "".join(lines)


def prepare(output, manifest):
    overlay = output / "site"
    package = overlay / "vllm"
    # Each instrumented file is replaced in the overlay, preserving the installed file.
    shutil.copytree(PACKAGES / "vllm", package, symlinks=True, copy_function=os.link,
                    ignore=shutil.ignore_patterns("__pycache__"))
    for patch in manifest["builds"]["candidate"]["patches"]:
        if sha(overlay / patch["path"] if patch["path"].startswith("vllm/") else
               PACKAGES / patch["path"]) != patch["sha256"]:
            raise ValueError(f"SM89 patch changed: {patch['path']}")
    shutil.copyfile(Path(__file__).with_name("markers.py"), overlay / "w46_markers.py")
    files = {}
    core = "v1/engine/core.py"
    core_text = substitute((package / core).read_text(), [
        ("import msgspec\n", "import msgspec\nimport w46_markers as w46\nfrom torch.cuda import nvtx as w46_nvtx\n"),
        ("        self.scheduler.add_request(request)\n",
         "        w46.admit(request)\n        self.scheduler.add_request(request)\n"),
    ])
    start = core_text.index("    def step(self)")
    end = core_text.index("    def _wait_for_new_request", start)
    step = "    @w46_nvtx.range('w46-core-step')\n" + substitute(core_text[start:end], [
        ("\n        scheduler_output = self.scheduler.schedule(self._should_throttle_prefills())\n",
         "\n        with w46_nvtx.range('w46-schedule'):\n"
         "            scheduler_output = self.scheduler.schedule(self._should_throttle_prefills())\n"
         "        w46.scheduled(scheduler_output)\n"),
        ("            model_output = self._wait_for_output(future)\n"
         "            if model_output is None:\n"
         "                model_output = self.model_executor.sample_tokens(grammar_output)\n",
         "            with w46_nvtx.range('w46-model-result-wait'):\n"
         "                model_output = self._wait_for_output(future)\n"
         "            if model_output is None:\n"
         "                w46.next_sample()\n"
         "                with w46_nvtx.range('w46-sample-result-wait'):\n"
         "                    model_output = self.model_executor.sample_tokens(grammar_output)\n"),
        ("\n        engine_core_outputs = self.scheduler.update_from_output(\n"
         "            scheduler_output, model_output\n        )\n",
         "\n        with w46_nvtx.range('w46-scheduler-output'):\n"
         "            engine_core_outputs = self.scheduler.update_from_output(\n"
         "                scheduler_output, model_output\n            )\n"),
        ("\n        return engine_core_outputs, scheduler_output.total_num_scheduled_tokens > 0\n",
         "\n        w46.ready(engine_core_outputs)\n"
         "        return engine_core_outputs, scheduler_output.total_num_scheduled_tokens > 0\n"),
    ])
    files[core] = edit(package / core, core_text[:start] + step + core_text[end:])
    targets = {
        "v1/worker/gpu_worker.py": ("Worker", {
            "execute_model": "'w46-worker-model'",
            "sample_tokens": "'w46-worker-sampler'",
        }),
        "distributed/device_communicators/cuda_communicator.py": ("CudaCommunicator", {
            "all_reduce": "f'w46-all-reduce:{self.unique_name}:{input_.nbytes}'",
            "dispatch": "'w46-ep-dispatch'",
            "combine": "'w46-ep-combine'",
        }),
    }
    for path, (cls, methods) in targets.items():
        file = package / path
        original = file.read_text()
        marked = original
        for method, label in methods.items():
            marked = wrap_method(marked, cls, method, label)
        marked = marked.replace("import torch\n", "import torch\nfrom torch.cuda import nvtx as w46_nvtx\n", 1)
        files[path] = edit(file, marked)
    (output / "overlay.json").write_text(json.dumps(files, indent=2) + "\n")
