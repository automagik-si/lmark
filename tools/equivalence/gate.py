#!/usr/bin/env python3
"""RFC-0058 A | freeze, collect each arm, and score the frozen inputs."""
import argparse
import ast
import hashlib
import importlib.metadata
import json
import math
import os
from pathlib import Path
import re
import subprocess
import sys
import urllib.request

from offline import Interpreter

HERE = Path(__file__).resolve().parent
VERSION = "inkling-equivalence/1"
GROUPS = {"short": ("integer", "tool-args", "completion", "copy"),
          "8k": ("early-8192", "trace-8192"),
          "150k": ("early-150000", "trace-150000")}
MODEL = "thinkingmachines/Inkling-2-Mini"
ASSISTANT = "<|message_model|>"
TEXT = "<|content_text|>"
END = "<|end_message|>"
EOS = 200006
STEPS = 64
CAP = 2048
SEED = 17
AGREEMENT = 0.90
ERROR_LIMIT = 0.20
SHORT = {
    "integer": "Calculate 753 * 28 - 479. Reply only with the signed decimal integer.",
    "tool-args": 'Repair the JSON arguments {"start":"12","finish":18,} for the declared '
                 'reserve_bay function, keeping the values and adding bay "raven". '
                 "Invoke the function with the repaired arguments.",
    "completion": "Complete the Python function in one line after the blank.\n"
                  "def is_multiple_of_five(n):\n    return ____",
    "copy": "Copy this identifier verbatim, with no surrounding text: gate_X2-F17__mQ4",
}
TOOL = {"type": "function", "function": {
    "name": "reserve_bay", "description": "Reserve a bay for an integer half-open time interval.",
    "parameters": {"type": "object", "properties": {
        "bay": {"type": "string"}, "start": {"type": "integer"}, "finish": {"type": "integer"}},
        "required": ["bay", "start", "finish"], "additionalProperties": False}}}
TASKS = {
    "cents": ("parse_cents", "parse_cents(text)", "Convert signed decimal text to integer cents. "
              "Accept only ASCII digits, an optional leading + or -, and an optional decimal point "
              "followed by one or two digits. Require at least one digit before the point. Reject "
              "any invalid text with ValueError. Do integer arithmetic."),
    "intervals": ("merge_intervals", "merge_intervals(intervals)", "Return a new sorted list "
                  "of tuples representing the union of unsorted, non-empty integer half-open "
                  "intervals. Merge overlaps. Keep adjacent, non-overlapping intervals separate."),
    "csv": ("parse_row", "parse_row(text)", "Parse one CSV row into a list of strings. Use comma "
            "as the separator, preserve empty fields and whitespace, and interpret an empty row "
            "as one empty field. A quoted field starts with a double quote, may contain commas, "
            "and escapes a quote by doubling it. Reject a quote inside an unquoted field, an "
            "unmatched quote, or text after a closing quote before a comma or the end of the row "
            "with ValueError. Do not use the csv module."),
    "dependencies": ("sort_dependencies", "sort_dependencies(dependencies)", "Return a list of "
                     "all node names in topological order for a dict mapping each node to its "
                     "prerequisites. All names are strings, including any used only as a prerequisite. "
                     "At each step choose the lexically smallest available node. Raise ValueError "
                     "if there is a cycle."),
    "splice": ("splice_lines", "splice_lines(lines, offset, delete_count, replacement)",
               "Return a new list after replacing delete_count lines beginning at the zero-based "
               "offset with the replacement list. Offset may equal the length for insertion at the "
               "end. Reject a negative offset or count, or a range extending past the end, with "
               "ValueError. All line entries are strings."),
}


def sha(path):
    with Path(path).open("rb") as file:
        return hashlib.file_digest(file, "sha256").hexdigest()


def digest(data):
    return hashlib.sha256(data).hexdigest()


def stamp():
    from datetime import datetime, timezone
    return datetime.now(timezone.utc).isoformat(timespec="seconds")


def write(path, data):
    temporary = path.with_suffix(path.suffix + ".partial")
    temporary.write_text(json.dumps(data, ensure_ascii=False, allow_nan=False, indent=2) + "\n")
    temporary.replace(path)


def read(path):
    return json.loads(path.read_text())


def encode(tokenizer, text):
    return tokenizer.encode(text, add_special_tokens=False)


def render(tokenizer, template, question, tools=None):
    text = tokenizer.apply_chat_template(
        [{"role": "user", "content": question}], chat_template=template,
        tools=tools, reasoning_effort="high", tokenize=False, add_generation_prompt=True,
    )
    if not text.endswith(ASSISTANT):
        text += ASSISTANT
    if "Thinking effort level: 0.9" not in text:
        raise ValueError("rendered prompt lacks high effort")
    return text, encode(tokenizer, text)


def long_prompt(tokenizer, template, size, scenario):
    preamble = "Read the C fragment and answer its final question.\n\n"
    if scenario == "early":
        target = "static const unsigned lantern_quota = 347u;\n"
        query = "What exact numeric literal, including suffix, declares lantern_quota?"
    else:
        target = "static unsigned lantern_capacity(unsigned n) { return 13u * n + 47u; }\n"
        query = "For the final expression lantern_capacity(5u), give the defining return expression."
    lines = [f"static const unsigned ledger_entry_{i:05d} = {(i * 37 + 109) % 9973}u;\n"
             for i in range(size // 6 + 2)]

    def body(count, padding=0):
        split = 0 if scenario == "early" else count // 2
        source = "".join(lines[:split]) + target + "".join(lines[split:count])
        if padding:
            source += "//" + " z" * padding + "\n"
        if scenario == "trace":
            source += "unsigned last_lantern = lantern_capacity(5u);\n"
        return render(tokenizer, template, preamble + source + "\n" + query)

    lo, hi = 0, len(lines)
    while lo + 1 < hi:
        mid = (lo + hi) // 2
        if len(body(mid)[1]) <= size:
            lo = mid
        else:
            hi = mid
    text, ids = body(lo)
    deficit = size - len(ids)
    if deficit == 0:
        return text, ids
    # A padding comment contributes roughly one token per " z". Try one fewer
    # declaration when the remaining gap is smaller than the comment prefix.
    for count in (lo, lo - 1):
        center = size - len(body(count)[1])
        for padding in range(max(1, center - 6), center + 2):
            text, ids = body(count, padding)
            if len(ids) == size:
                return text, ids
    raise ValueError(f"could not render {scenario} at exactly {size} tokens")


def fixture(text, ids):
    packed = json.dumps(ids, separators=(",", ":")).encode()
    return {"text": text, "utf8_sha256": digest(text.encode()), "ids": ids,
            "ids_sha256": digest(packed), "count": len(ids)}


def load_tokenizer(model_dir):
    from transformers import AutoTokenizer
    tokenizer = AutoTokenizer.from_pretrained(model_dir, local_files_only=True)
    if tokenizer.eos_token_id != EOS or tokenizer.decode([EOS]) != "<|content_model_end_sampling|>":
        raise ValueError("unexpected Inkling EOS")
    return tokenizer


def verify_vocabulary(tokenizer, model_dir, vocabulary):
    config = read(model_dir / "config.json")["text_config"]
    token_map = tokenizer.get_vocab()
    raw = vocabulary.read_text().splitlines()
    if raw[-1] != f"end-vocabulary {EOS}":
        raise ValueError("reference EOS differs from the checkpoint")
    entries = raw[:-1]
    if len(entries) != config["unpadded_vocab_size"] or len(token_map) != len(entries):
        raise ValueError(f"vocabulary lengths differ: GGUF {len(entries)}, HF {len(token_map)}")
    for token, token_id in token_map.items():
        piece = bytes.fromhex(entries[token_id]).decode()
        if piece != token:
            raise ValueError(f"vocabulary mismatch at ID {token_id}: GGUF {piece!r}, HF {token!r}")
    return {"size": len(entries), "reference_id_map_sha256": sha(vocabulary)}


def freeze(directory, model_dir, evidence, vocabulary):
    tokenizer = load_tokenizer(model_dir)
    mapping = verify_vocabulary(tokenizer, model_dir, vocabulary)
    template_file = model_dir / "chat_template.jinja"
    template = template_file.read_text()
    prompts = {key: fixture(*render(tokenizer, template, prompt, [TOOL] if key == "tool-args" else None))
               for key, prompt in SHORT.items()}
    for size in (8192, 150000):
        for scenario in ("early", "trace"):
            prompts[f"{scenario}-{size}"] = fixture(*long_prompt(tokenizer, template, size, scenario))
    coding = {}
    for key, (name, signature, task) in TASKS.items():
        prompt = (f"Write the standalone Python function {signature}. {task} "
                  "Return only the function in your final answer, fenced as Python or bare. "
                  "Put any standard library imports inside the function.")
        coding[key] = {**fixture(*render(tokenizer, template, prompt)), "function": name,
                       "test_sha256": sha(HERE / "tests" / f"{key}.py")}
    source_files = ("gate.py", "offline.py", "reference.cpp", "build-reference.sh", "runtime.py", "window.py")
    manifest = {
        "fixture": VERSION, "frozen_utc": stamp(), "generator": VERSION,
        "builds": read(evidence), "source_sha256": {name: sha(HERE / name) for name in source_files},
        "tokenizer": {"file_sha256": sha(model_dir / "tokenizer.json"),
                      "template_sha256": sha(template_file), "eos": EOS,
                      "special_tokens": read(model_dir / "special_tokens_map.json"),
                      "id_mapping": mapping,
                      "assistant_prefix": ASSISTANT,
                      "versions": {p: importlib.metadata.version(p)
                                   for p in ("transformers", "tokenizers", "jinja2")}},
        "settings": {"reasoning_effort": "high", "seed": SEED, "temperature": 0,
                     "tie_break": "lowest token ID", "steps": STEPS, "top_k_scored": 5,
                     "coding_cap": CAP, "min_top1": AGREEMENT, "max_mean_abs_nats": ERROR_LIMIT,
                     "stop_token_ids": [EOS], "coding_parser": "python-ast/1"},
        "groups": GROUPS, "prompts": prompts, "coding": coding,
    }
    directory.mkdir(mode=0o700, parents=True)
    write(directory / "manifest.json", manifest)
    (directory / "manifest.sha256").write_text(sha(directory / "manifest.json") + "\n")


def load_manifest(directory):
    path = directory / "manifest.json"
    file_sha = sha(path)
    if (directory / "manifest.sha256").read_text().strip() != file_sha:
        raise ValueError("frozen manifest digest mismatch")
    manifest = read(path)
    if manifest["fixture"] != VERSION or manifest["groups"] != {k: list(v) for k, v in GROUPS.items()}:
        raise ValueError("wrong fixture revision or prompt groups")
    for key, record in (manifest["prompts"] | manifest["coding"]).items():
        if fixture(record["text"], record["ids"]) != {
            field: record[field] for field in ("text", "utf8_sha256", "ids", "ids_sha256", "count")
        }:
            raise ValueError(f"{key}: invalid fixture digest")
    if set(manifest["prompts"]) != {key for group in GROUPS.values() for key in group}:
        raise ValueError("incomplete prompt fixture")
    for key in GROUPS["8k"] + GROUPS["150k"]:
        if manifest["prompts"][key]["count"] != int(key.split("-")[1]):
            raise ValueError(f"{key}: wrong frozen length")
    for name, value in manifest["source_sha256"].items():
        if sha(HERE / name) != value:
            raise ValueError(f"{name}: source differs from the frozen fixture")
    if set(manifest["coding"]) != set(TASKS):
        raise ValueError("incomplete coding fixture")
    return file_sha, manifest


class VLLM:
    def __init__(self, cache_salt):
        self.client = urllib.request.build_opener(urllib.request.ProxyHandler({}))
        self.cache_salt = cache_salt

    def complete(self, ids, limit, requested_ids=None):
        payload = {"model": MODEL, "prompt": ids, "max_tokens": limit, "temperature": 0,
                   "seed": SEED, "top_p": 1, "top_k": 0, "min_p": 0, "repetition_penalty": 1,
                   "presence_penalty": 0, "frequency_penalty": 0, "stop": [],
                   "stop_token_ids": [], "ignore_eos": False, "min_tokens": 0,
                   "add_special_tokens": False, "return_token_ids": True,
                   "skip_special_tokens": False, "cache_salt": self.cache_salt}
        if requested_ids is not None:
            payload.update(logprobs=len(requested_ids), logprob_token_ids=requested_ids,
                           return_tokens_as_token_ids=True)
        request = urllib.request.Request(
            "http://127.0.0.1:8000/v1/completions", data=json.dumps(payload).encode(),
            headers={"Content-Type": "application/json"},
        )
        try:
            with self.client.open(request, timeout=900) as response:
                result = json.load(response)
        except urllib.error.HTTPError as exc:
            raise ValueError(f"vLLM returned {exc.code}: {exc.read(2000).decode(errors='replace')}") from exc
        (choice,) = result["choices"]
        if choice["prompt_token_ids"] != ids or result["usage"]["prompt_tokens"] != len(ids):
            raise ValueError("vLLM reported different input token IDs")
        return choice

    def position(self, ids, reference_ids):
        choice = self.complete(ids, 1, reference_ids)
        (argmax,) = choice["token_ids"]
        (row,) = choice["logprobs"]["top_logprobs"]
        values = {}
        for token in reference_ids:
            value = row[f"token_id:{token}"]
            # vLLM's completion API maps -infinity to its OpenAI wire sentinel.
            # A finite value clamped this far would also exceed the bound.
            values[str(token)] = "-inf" if value == -9999.0 else value
        return {"argmax": argmax, "logprobs": values}


def get_reply(pipe):
    line = pipe.stdout.readline()
    if not line:
        raise ValueError("reference adapter closed its output; see reference-engine.log")
    return json.loads(line)


def reference_request(pipe, ids, mode, cap):
    pipe.stdin.write(f"{mode} {cap} {len(ids)} " + " ".join(map(str, ids)) + "\n")
    pipe.stdin.flush()
    if mode == "C":
        return get_reply(pipe)["tokens"]
    rows = []
    for _ in range(cap):
        row = get_reply(pipe)
        rows.append(row)
        if row["argmax"] == EOS:
            break
    if get_reply(pipe)["tokens"] != [row["argmax"] for row in rows]:
        raise ValueError("reference token IDs differ from recorded argmaxes")
    return rows


def validate_reference(rows):
    if not 1 <= len(rows) <= STEPS or (len(rows) < STEPS and rows[-1]["argmax"] != EOS):
        raise ValueError("reference continuation is incomplete")
    if any(row["argmax"] == EOS for row in rows[:-1]):
        raise ValueError("reference continuation runs past EOS")
    for row in rows:
        top = row["top5"]
        if (len(top) != 5 or len({token for token, _ in top}) != 5
            or top != sorted(top, key=lambda item: (-item[1], item[0]))
            or row["argmax"] != top[0][0]
            or any(type(token) is not int or token < 0 or not math.isfinite(lp) or lp > 0 for token, lp in top)):
            raise ValueError("invalid reference top five")


def parse_function(raw, name):
    if TEXT in raw:
        raw = raw.rsplit(TEXT, 1)[1].split(END, 1)[0]
    raw = raw.strip()
    fence = re.fullmatch(r"```(?:python|py)?[ \t]*\n(.*?)\n[ \t]*```", raw, re.DOTALL)
    code = (fence[1] if fence else raw).strip() + "\n"
    tree = ast.parse(code)
    if (len(tree.body) != 1 or not isinstance(tree.body[0], ast.FunctionDef)
        or tree.body[0].name != name or tree.body[0].decorator_list):
        raise ValueError(f"expected standalone def {name}")
    return code


def coding_result(interpreter, tokenizer, record, key, tokens):
    output = tokenizer.decode(tokens, skip_special_tokens=False).removesuffix(
        "<|content_model_end_sampling|>")
    result = {"tokens": tokens, "text": output, "source": None, "test_sha256": record["test_sha256"],
              "exit_status": None, "stdout": "", "stderr": "", "passed": False}
    if not tokens or len(tokens) > CAP or EOS in tokens[:-1]:
        raise ValueError(f"{key}: malformed coding token sequence")
    if tokens[-1] != EOS:
        result["failure"] = "completion hit the output cap" if len(tokens) == CAP else "no EOS"
        return result
    try:
        result["source"] = parse_function(output, record["function"])
    except (SyntaxError, ValueError) as exc:
        result["failure"] = str(exc)
        return result
    test = HERE / "tests" / f"{key}.py"
    if sha(test) != record["test_sha256"]:
        raise ValueError(f"{key}: frozen test digest mismatch")
    run = interpreter.check(result["source"], test.read_text(), record["function"])
    return result | run


def collect(args):
    manifest_sha, manifest = load_manifest(args.directory)
    arm_path = args.directory / f"{args.action}.json"
    if arm_path.exists():
        raise ValueError(f"will not overwrite {arm_path}")
    result = {"arm": args.action, "status": "incomplete", "manifest_sha256": manifest_sha,
              "utc_start": stamp(), "prompts": {}, "coding": {}}
    write(arm_path, result)
    tokenizer = load_tokenizer(args.model_dir)
    if sha(args.model_dir / "tokenizer.json") != manifest["tokenizer"]["file_sha256"]:
        raise ValueError("wrong tokenizer for frozen manifest")
    interpreter = Interpreter(args.jail)
    interpreter.verify()
    engine = None
    engine_log = None

    def check_stop():
        if (args.directory / "operator-stop").is_file():
            raise ValueError("operator stopped the window at a request boundary")

    try:
        check_stop()
        if args.action == "reference":
            engine_log = (args.directory / "reference-engine.log").open("x")
            engine = subprocess.Popen([args.reference_binary, "serve", args.reference_weights],
                                      stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=engine_log,
                                      text=True)
            ready = engine.stdout.readline().strip()
            if not ready.startswith("ready ") or int(ready.split()[1]) < 150000 + STEPS:
                raise ValueError("reference did not establish 150k context capacity")
            result["context_capacity"] = int(ready.split()[1])
        else:
            reference = read(args.directory / "reference.json")
            if reference["status"] != "complete" or reference["manifest_sha256"] != manifest_sha:
                raise ValueError("complete frozen reference required before candidate collection")

        for key, prompt in manifest["prompts"].items():
            check_stop()
            ids = prompt["ids"]
            print(f"{stamp()} {args.action} {key} ({len(ids)} tokens)", flush=True)
            if engine:
                rows = reference_request(engine, ids, "D", STEPS)
                validate_reference(rows)
            else:
                forced = list(ids)
                rows = []
                result["prompts"][key] = rows
                client = VLLM(f"{manifest_sha}:{key}")
                for row in reference["prompts"][key]:
                    check_stop()
                    matched = client.position(forced, [token for token, _ in row["top5"]])
                    rows.append(matched)
                    forced.append(row["argmax"])
                    write(arm_path, result)
            result["prompts"][key] = rows
            write(arm_path, result)

        for key, record in manifest["coding"].items():
            check_stop()
            print(f"{stamp()} {args.action} coding {key}", flush=True)
            if engine:
                tokens = reference_request(engine, record["ids"], "C", CAP)
            else:
                tokens = VLLM(f"{manifest_sha}:coding:{key}").complete(record["ids"], CAP)["token_ids"]
            result["coding"][key] = coding_result(interpreter, tokenizer, record, key, tokens)
            write(arm_path, result)

        if engine:
            engine.stdin.close()
            if engine.wait(timeout=30) != 0:
                raise ValueError("reference engine failed at shutdown")
        result["status"] = "complete"
    except (ValueError, OSError, KeyError, TypeError, subprocess.SubprocessError) as exc:
        result["error"] = str(exc)
        raise
    finally:
        result["utc_end"] = stamp()
        write(arm_path, result)
        if engine and engine.poll() is None:
            engine.terminate()
            engine.wait(timeout=30)
        if engine_log:
            engine_log.close()


def compare(directory):
    manifest_sha, manifest = load_manifest(directory)
    report = {"fixture": VERSION, "manifest_sha256": manifest_sha, "verdict": "inconclusive"}
    try:
        reference = read(directory / "reference.json")
        candidate = read(directory / "candidate.json")
        report["reference"], report["candidate"] = reference, candidate
        for arm in (reference, candidate):
            if (arm["manifest_sha256"] != manifest_sha or arm["status"] != "complete"
                or set(arm["prompts"]) != set(manifest["prompts"])
                or set(arm["coding"]) != set(manifest["coding"])):
                raise ValueError("missing observations or arm belongs to a different manifest")
            for key, outcome in arm["coding"].items():
                if outcome["test_sha256"] != manifest["coding"][key]["test_sha256"]:
                    raise ValueError(f"{key}: mismatched coding test")
        all_deltas = []
        groups = {}
        prompts = {}
        for group, keys in GROUPS.items():
            group_rows = []
            for key in keys:
                ref_rows = reference["prompts"][key]
                nv_rows = candidate["prompts"][key]
                validate_reference(ref_rows)
                if len(nv_rows) != len(ref_rows):
                    raise ValueError(f"{key}: missing candidate positions")
                rows = []
                for i, (ref, nv) in enumerate(zip(ref_rows, nv_rows, strict=True), 1):
                    ids = {str(token) for token, _ in ref["top5"]}
                    if set(nv["logprobs"]) != ids or type(nv["argmax"]) is not int or nv["argmax"] < 0:
                        raise ValueError(f"{key}/{i}: candidate did not return all five requested IDs")
                    deltas = []
                    for token, ref_lp in ref["top5"]:
                        nv_lp = nv["logprobs"][str(token)]
                        if nv_lp == "-inf":
                            delta = math.inf
                        elif not isinstance(nv_lp, (float, int)) or not math.isfinite(nv_lp) or nv_lp > 0:
                            raise ValueError(f"{key}/{i}/{token}: invalid candidate logprob")
                        else:
                            delta = abs(nv_lp - ref_lp)
                        all_deltas.append((delta, key, i, token, ref_lp, nv_lp))
                        deltas.append(delta)
                    rows.append((ref["argmax"] == nv["argmax"], deltas))
                prompts[key] = totals(rows)
                group_rows.extend(rows)
            groups[group] = totals(group_rows)
        report["prompts"], report["groups"] = prompts, groups
        report["largest_discrepancies"] = [
            {"abs_nats": finite(delta), "prompt": key, "position": i, "id": token,
             "reference_logprob": r, "candidate_logprob": c}
            for delta, key, i, token, r, c in sorted(all_deltas, reverse=True)[:20]
        ]
        report["coding"] = {arm["arm"]: sum(outcome["passed"] for outcome in arm["coding"].values())
                            for arm in (reference, candidate)}
        if report["coding"]["reference"] != len(TASKS):
            report["reason"] = "reference failed to qualify one or more coding tasks"
        elif all(row["pass"] for row in groups.values()) and report["coding"]["candidate"] == len(TASKS):
            report["verdict"] = "pass"
        else:
            report["verdict"] = "differs"
    except (ValueError, OSError, KeyError, TypeError) as exc:
        report["reason"] = str(exc)
    write(directory / "result.json", report)
    print(json.dumps({k: v for k, v in report.items() if k not in ("reference", "candidate")}, indent=2))
    return {"pass": 0, "differs": 1, "inconclusive": 2}[report["verdict"]]


def finite(value):
    return value if math.isfinite(value) else "+inf"


def totals(rows):
    count = len(rows)
    agree = sum(match for match, _ in rows)
    error = math.fsum(delta for _, deltas in rows for delta in deltas)
    mean = error / (5 * count)
    return {"positions": count, "top1_matches": agree, "top1_agreement": agree / count,
            "absolute_error_nats": finite(error), "mean_absolute_error_nats": finite(mean),
            "pass": agree / count >= AGREEMENT and mean <= ERROR_LIMIT}


def main():
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=["freeze", "reference", "candidate", "compare"])
    parser.add_argument("directory", type=Path)
    parser.add_argument("--model-dir", type=Path, default=Path("/models/nvfp4"))
    parser.add_argument("--evidence", type=Path)
    parser.add_argument("--vocabulary", type=Path)
    parser.add_argument("--jail", type=Path)
    parser.add_argument("--reference-binary", type=Path)
    parser.add_argument("--reference-weights", type=Path)
    args = parser.parse_args()
    if args.action == "freeze":
        freeze(args.directory, args.model_dir, args.evidence, args.vocabulary)
    elif args.action == "compare":
        return compare(args.directory)
    else:
        collect(args)
    return 0


if __name__ == "__main__":
    sys.exit(main())
