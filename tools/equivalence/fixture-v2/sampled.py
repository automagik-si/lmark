"""Fixture v2 request encoders and response validation."""
import json
import urllib.request

from detector import CAP, EOS, classify
from verify_fixture import HERE, gate, pin

MANIFEST_SHA = "9bd1bb31487e95f1ec76f6ce1b7e176dfb4278693b072fada5cb9be3d88b2d95"
VOCAB_SIZE = 200058
URL = "http://127.0.0.1:8000/v1/completions"


def fixture():
    path = HERE / "manifest.json"
    pin(path, MANIFEST_SHA)
    return gate.read(path)


def slots(manifest):
    for task, record in manifest["tasks"].items():
        for seed in record["seeds"]:
            yield task, seed, record


def q8_request(ids, seed, cap=CAP):
    return f"S {cap} {seed} {len(ids)} " + " ".join(map(str, ids)) + "\n"


def nvfp4_request(manifest, task, seed, ids):
    settings = manifest["generation"]
    return {
        "model": manifest["model"],
        "prompt": ids,
        "seed": seed,
        "n": 1,
        "stream": False,
        "max_tokens": settings["max_output_tokens"],
        "min_tokens": settings["min_output_tokens"],
        "temperature": settings["temperature"],
        "top_p": settings["top_p"],
        "top_k": settings["top_k"],
        "min_p": settings["min_p"],
        "repetition_penalty": settings["repetition_penalty"],
        "presence_penalty": settings["presence_penalty"],
        "frequency_penalty": settings["frequency_penalty"],
        "stop": settings["stop_strings"],
        "stop_token_ids": settings["stop_token_ids"],
        "ignore_eos": settings["ignore_eos"],
        "add_special_tokens": False,
        "return_token_ids": True,
        "skip_special_tokens": False,
        "cache_salt": f"{MANIFEST_SHA}:coding:{task}:{seed}",
    }


class NVFP4:
    def __init__(self):
        self.client = urllib.request.build_opener(urllib.request.ProxyHandler({}))

    def complete(self, payload):
        request = urllib.request.Request(URL, json.dumps(payload).encode(),
                                         {"Content-Type": "application/json"})
        with self.client.open(request, timeout=900) as response:
            return json.load(response)


def completion(tokens):
    if any(type(token) is not int or not 0 <= token < VOCAB_SIZE for token in tokens):
        raise ValueError("output contains a token outside the pinned vocabulary")
    return classify(tokens)


def nvfp4_tokens(reply, ids):
    (choice,) = reply["choices"]
    usage = reply["usage"]
    tokens = choice["token_ids"]
    if choice["prompt_token_ids"] != ids or usage["prompt_tokens"] != len(ids):
        raise ValueError("NVFP4 reported different input token IDs")
    if usage["completion_tokens"] != len(tokens):
        raise ValueError("NVFP4 completion count differs from the raw token IDs")
    completion(tokens)
    expected = "stop" if tokens[-1] == EOS else "length"
    if choice["finish_reason"] != expected or choice["stop_reason"] not in (None, EOS):
        raise ValueError("NVFP4 stop evidence differs from the raw token IDs")
    if expected == "length" and choice["stop_reason"] is not None:
        raise ValueError("NVFP4 returned a stop token for a capped completion")
    return tokens
