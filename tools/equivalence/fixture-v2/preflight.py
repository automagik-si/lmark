"""Verify fixture v2's sampled request paths on the workbench without inference."""
import argparse
import importlib.metadata
import json
from pathlib import Path
import subprocess
from types import SimpleNamespace

from detector import CAP, EOS
from sampled import MANIFEST_SHA, VOCAB_SIZE, fixture, nvfp4_request, nvfp4_tokens, q8_request, slots
from verify_fixture import gate, pin, verify
from offline import Interpreter

ROOT = Path("/models/results/w38-preflight.lhzNDQ")
SOURCE = ROOT / "inkling-equivalence-1"
JAIL = ROOT / "offline-root"
MODEL_DIR = Path("/models/nvfp4")
Q8_WEIGHTS = ROOT / "reference.gguf"
NVFP4_WEIGHTS = MODEL_DIR / "model-00001-of-00001.safetensors"


def verify_interpreter():
    interpreter = Interpreter(JAIL)
    version = interpreter.verify()
    status, stdout, stderr = interpreter.run("""
import os
import resource
assert os.getgroups() == []
limits = {
    'RLIMIT_CPU': (2, 3),
    'RLIMIT_AS': (256 << 20, 256 << 20),
    'RLIMIT_FSIZE': (64 << 10, 64 << 10),
    'RLIMIT_CORE': (0, 0),
}
for name, limit in limits.items():
    assert resource.getrlimit(getattr(resource, name)) == limit, name
print('resource limits verified')
""")
    if status != 0 or stdout.strip() != "resource limits verified" or stderr:
        raise ValueError(f"offline interpreter limits probe failed ({status}): {stderr}")
    return {"version": version, "uid_gid": 65534, "chroot": True, "resource_limits": True,
            "seccomp_socket_and_fork_denied": True}


def q8_probe(binary, requests):
    feed = "".join(item["q8_request"] for item in requests)
    reply = subprocess.check_output([binary, "sample-check"], input=feed + requests[0]["q8_request"],
                                    text=True, timeout=30)
    probes = [json.loads(line) for line in reply.splitlines()]
    if len(probes) != len(requests) + 1 or probes[-1] != probes[0]:
        raise ValueError("Q8 probe failed to reproduce a seeded request after the other 39 requests")
    distinct_draws = set()
    for item, probe in zip(requests, probes[:-1], strict=True):
        payload = item["nvfp4_request"]
        if (probe["limit"] != CAP or probe["seed"] != payload["seed"] or probe["ids"] != payload["prompt"]
                or probe["temperature"] != 1 or probe["top_p"] != 0.95
                or probe["stopped"] != [0, EOS] or probe["capped"] != [1]
                or len(probe["draws"]) != 32 or set(probe["draws"]) != {0, 1}):
            raise ValueError("Q8 probe did not verify the sampled request and stop policy")
        item["q8_probe"] = probe
        distinct_draws.add(tuple(probe["draws"]))
    if len(distinct_draws) != len(requests):
        raise ValueError("Q8 probe did not observe distinct seeded streams")


def nvfp4_probe(model_dir, requests):
    # Import the installed request protocol and scheduler only, without loading the engine.
    from vllm.config.model import ModelConfig
    from vllm.entrypoints.generate.base.protocol import RequestResponseMetadata
    from vllm.entrypoints.openai.completion.protocol import CompletionRequest
    from vllm.entrypoints.openai.completion.serving import OpenAIServingCompletion
    from vllm.entrypoints.serve.utils.api_utils import get_max_tokens
    from vllm.outputs import CompletionOutput, RequestOutput
    from vllm.sampling_params import SamplingType
    from vllm.v1.core.sched.utils import check_stop
    from vllm.v1.request import RequestStatus

    generation = gate.read(model_dir / "generation_config.json")
    config = SimpleNamespace(generation_config="auto", override_generation_config={},
                             try_get_generation_config=lambda: dict(generation))
    defaults = ModelConfig.get_diff_sampling_param(config)
    for item in requests:
        payload = item["nvfp4_request"]
        request = CompletionRequest.model_validate_json(json.dumps(payload))
        cap = get_max_tokens(262144, request.max_tokens, len(payload["prompt"]), defaults)
        params = request.to_sampling_params(cap, defaults)
        params.update_from_generation_config(generation, EOS)
        effective = {field: getattr(params, field) for field in (
            "seed", "n", "max_tokens", "min_tokens", "temperature", "top_p", "top_k", "min_p",
            "repetition_penalty", "presence_penalty", "frequency_penalty", "stop", "stop_token_ids",
            "ignore_eos", "skip_special_tokens")}
        if (effective != {field: payload[field] for field in effective}
                or params.sampling_type != SamplingType.RANDOM_SEED or params.eos_token_id != EOS
                or params.repetition_detection is not None or params.thinking_token_budget is not None
                or request.prompt != payload["prompt"] or request.add_special_tokens
                or not request.return_token_ids or request.cache_salt != payload["cache_salt"]):
            raise ValueError(f"NVFP4 protocol changed the effective fixture settings: {effective}")
        item["nvfp4_effective"] = effective

    outcomes = (([1, EOS], RequestStatus.FINISHED_STOPPED, "stop"),
                ([1] * (CAP - 1) + [EOS], RequestStatus.FINISHED_STOPPED, "stop"),
                ([1] * CAP, RequestStatus.FINISHED_LENGTH_CAPPED, "length"))
    serving = SimpleNamespace(enable_prompt_tokens_details=True, enable_per_request_metrics=False,
                              system_fingerprint=None, _raise_if_error=lambda *_: None)
    for tokens, expected_status, finish in outcomes:
        synthetic = SimpleNamespace(pooling_params=None, sampling_params=params,
                                    output_token_ids=tokens, num_output_tokens=len(tokens),
                                    num_tokens=len(tokens) + len(request.prompt), max_tokens=CAP,
                                    stop_reason=None)
        if not check_stop(synthetic, 262144) or synthetic.status != expected_status:
            raise ValueError("NVFP4 scheduler EOS or cap handling differs from the fixture")
        output = CompletionOutput(0, "", tokens, None, None, finish_reason=finish,
                                  stop_reason=synthetic.stop_reason)
        result = RequestOutput("probe", None, request.prompt, None, [output], True, num_cached_tokens=0)
        reply = OpenAIServingCompletion.request_output_to_completion_response(
            serving, [result], request, "probe", 0, request.model, None, RequestResponseMetadata(request_id="probe"))
        if nvfp4_tokens(json.loads(reply.model_dump_json()), request.prompt) != tokens:
            raise ValueError("NVFP4 completion serialization changed the raw token sequence")


def preflight(output, main_commit):
    manifest = fixture()
    verify(MODEL_DIR)
    pin(SOURCE / "manifest.json", manifest["prior_manifest_sha256"])
    baseline = gate.read(SOURCE / "manifest.json")["builds"]
    binary = output / "reference-sampled"
    vocabulary = output / "q8-vocab.txt"
    pin(vocabulary, manifest["reference_vocabulary_sha256"])
    mapping = gate.verify_vocabulary(gate.load_tokenizer(MODEL_DIR), MODEL_DIR, vocabulary)
    if mapping["size"] != VOCAB_SIZE:
        raise ValueError("fixture vocabulary size differs from the adapters")
    weights = {path: digest for digest, path in
               (line.split(maxsplit=1) for line in (output / "weights.sha256").read_text().splitlines())}
    expected = {str(Q8_WEIGHTS): baseline["reference"]["gguf_sha256"],
                str(NVFP4_WEIGHTS): baseline["parent_checkpoint"]["shared_parent_weight_lfs_sha256"]}
    if weights != expected:
        raise ValueError("workbench weights differ from the pinned parent checkpoint or GGUF")
    libraries = {path: digest for path, digest in baseline["workbench_digests"].items()
                 if path.startswith("/models/engines/llama-mainline/")}
    for path, digest in libraries.items():
        pin(Path(path), digest)
    installed = importlib.metadata.version("vllm")
    if installed != baseline["candidate"]["engine_version"]:
        raise ValueError("installed vLLM differs from gate/1")
    version = verify_interpreter()
    requests = [{"task": task, "seed": seed, "q8_request": q8_request(record["ids"], seed),
                 "nvfp4_request": nvfp4_request(manifest, task, seed, record["ids"])}
                for task, seed, record in slots(manifest)]
    q8_probe(binary, requests)
    nvfp4_probe(MODEL_DIR, requests)
    evidence = {"utc": gate.stamp(), "main_commit": main_commit, "manifest_sha256": MANIFEST_SHA,
                "weights_sha256": weights, "vocabulary": mapping, "cpython": version,
                "checkpoint": baseline["parent_checkpoint"], "sampling": manifest["generation"],
                "renderer_versions": manifest["renderer_versions"],
                "q8": baseline["reference"] | {"adapter_sha256": gate.sha(binary),
                                              "launch": [str(binary), "serve", str(Q8_WEIGHTS)],
                                              "linked_build_digests": libraries},
                "nvfp4": {"engine_version": installed}, "requests": requests}
    path = output / "preflight.json"
    with path.open("x"):
        pass
    gate.write(path, evidence)
    print(f"Verified {len(requests)} sampled requests per adapter. Preflight SHA-256 {gate.sha(path)}")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("directory", type=Path)
    parser.add_argument("main_commit")
    args = parser.parse_args()
    preflight(args.directory, args.main_commit)
