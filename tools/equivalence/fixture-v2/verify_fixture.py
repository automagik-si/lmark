"""Verify fixture bytes locally and optionally replay the pinned Inkling renderer."""
import argparse
import importlib.metadata
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent))

import gate
from detector import CAP, EOS, MIN_REPEATS, MIN_SPAN, WINDOW


def pin(path, expected):
    if gate.sha(path) != expected:
        raise ValueError(f"{path}: digest mismatch")


def verify(model_dir=None):
    path = HERE / "manifest.json"
    pin(path, (HERE / "manifest.sha256").read_text().strip())
    manifest = gate.read(path)
    if (manifest["fixture"] != "inkling-equivalence/2"
            or manifest["generation"]["max_output_tokens"] != CAP
            or manifest["generation"]["stop_token_ids"] != [EOS]
            or manifest["detector"] != {"window_tokens": WINDOW, "minimum_period": 1,
                                         "minimum_repeats": MIN_REPEATS, "minimum_span": MIN_SPAN}):
        raise ValueError("manifest and detector policy differ")

    for source, digest in manifest["source_sha256"].items():
        pin(HERE / source, digest)
    tasks = manifest["tasks"]
    seeds = [seed for task in tasks.values() for seed in task["seeds"]]
    if (len(tasks) != 8 or any(len(task["seeds"]) != 5 for task in tasks.values())
            or len(seeds) != len(set(seeds)) or not all(type(seed) is int and 0 <= seed < 2**31 for seed in seeds)):
        raise ValueError("expected 40 distinct seeds across eight tasks")

    template = tokenizer = None
    if model_dir is not None:
        for filename, digest in manifest["model_files_sha256"].items():
            pin(model_dir / filename, digest)
        for package, version in manifest["renderer_versions"].items():
            if importlib.metadata.version(package) != version:
                raise ValueError(f"{package}: expected pinned version {version}")
        template = (model_dir / "chat_template.jinja").read_text()
        tokenizer = gate.load_tokenizer(model_dir)

    for task, record in tasks.items():
        pin(HERE / "tests" / f"{task}.py", record["test_sha256"])
        if record["origin"] == "inkling-equivalence/1":
            pin(HERE.parent / "tests" / f"{task}.py", record["test_sha256"])
        frozen = gate.fixture(record["text"], record["ids"])
        if any(record[field] != value for field, value in frozen.items()):
            raise ValueError(f"{task}: frozen prompt bytes or IDs differ")
        if gate.digest(record["prompt"].encode()) != record["prompt_sha256"]:
            raise ValueError(f"{task}: user prompt digest differs")
        if tokenizer is not None and gate.render(tokenizer, template, record["prompt"]) != (
                record["text"], record["ids"]):
            raise ValueError(f"{task}: pinned renderer disagrees with committed prompt bytes or IDs")
    print(f"{manifest['fixture']}: {len(tasks)} tasks, {len(seeds)} slots per arm, SHA-256 {gate.sha(path)}")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--model-dir", type=Path)
    verify(parser.parse_args().model_dir)
