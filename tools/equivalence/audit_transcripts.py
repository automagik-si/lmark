#!/usr/bin/env python3
"""Audit the frozen Q8 and NVFP4 coding transcripts without running either engine."""
import argparse
import json
from pathlib import Path

import gate
import gate2
import gate3
from gate2_run import MODEL_DIR
from gate3_coding import Q8_CODING_SHA

NVFP4_CODING_SHA = "ca9406d5d6a32ee475ffe57a8a9e160afd0878b50bc2f118bde142ebdf143b01"
THINKING = "<|content_thinking|>"
TASKS = ("csv", "cents")


def periodic_tail(ids):
    """Find the longest exact periodic suffix with at least three full repeats."""
    best = None
    for period in range(1, len(ids) // 3 + 1):
        start = len(ids) - 3 * period
        block = ids[-period:]
        if ids[start:-period] != block * 2:
            continue
        while start > 0 and ids[start - 1] == ids[start + period - 1]:
            start -= 1
        if best is None or start < best[0]:
            best = (start, period)
        if start == 0:
            break
    return best


def audit_row(tokenizer, record, row, specials, vocabulary):
    ids = row["tokens"]
    if not ids or len(ids) > gate2.CAP or any(type(i) is not int or i not in vocabulary for i in ids):
        raise ValueError("completion has invalid token IDs or length")
    if gate.EOS in ids[:-1]:
        raise ValueError("completion continues after EOS")
    stopped = ids[-1] == gate.EOS
    decoded = tokenizer.decode(ids, skip_special_tokens=False).removesuffix(specials[gate.EOS])
    if decoded != row["text"] or "\ufffd" in decoded:
        raise ValueError("completion text does not match the pinned tokenizer or has invalid Unicode")
    markers = [specials[i] for i in ids if i in specials]
    if row.get("finish_reason", "stop" if stopped else "length") != ("stop" if stopped else "length"):
        raise ValueError("finish reason disagrees with token sequence")
    result = {"tokens": len(ids), "markers": markers, "exit_status": row["exit_status"]}
    if stopped:
        final = [THINKING, gate.END, gate.ASSISTANT, gate.TEXT, gate.END, specials[gate.EOS]]
        if (markers != final or not decoded.startswith(THINKING) or not decoded.endswith(gate.END)
            or gate.parse_function(decoded, record["function"]) != row["source"]
            or row["passed"] is not True or row["exit_status"] != 0):
            raise ValueError("completed answer, parser and recorded test disagree")
        return result | {"diagnosis": "completed and passed"}
    loop = periodic_tail(ids)
    if (len(ids) != gate2.CAP or row.get("failure") != "completion hit the output cap"
        or row["source"] is not None or row["exit_status"] is not None or row["passed"] is not False
        or markers != [THINKING] or not decoded.startswith(THINKING) or loop is None):
        raise ValueError("capped answer lacks evidence for an uninterrupted thinking loop")
    start, period = loop
    return result | {"diagnosis": "thinking loop", "start_1based": start + 1, "period": period,
                     "full_cycles": (len(ids) - start) // period,
                     "partial_tokens": (len(ids) - start) % period,
                     "cycle_text": tokenizer.decode(ids[start:start + period])}


def audit(source):
    root = source.parent
    paths = (root / "inkling-equivalence-2/q8-coding.json", root / "inkling-equivalence-3/nvfp4-coding.json")
    digests = (Q8_CODING_SHA, NVFP4_CODING_SHA)
    gate2.pinned(source / "manifest.json", gate2.MANIFEST_SHA)
    manifest = gate.read(source / "manifest.json")
    tokenizer_record = manifest["tokenizer"]
    gate2.pinned(MODEL_DIR / "tokenizer.json", tokenizer_record["file_sha256"])
    template_path = MODEL_DIR / "chat_template.jinja"
    gate2.pinned(template_path, tokenizer_record["template_sha256"])
    tokenizer = gate.load_tokenizer(MODEL_DIR)
    specials = {i: tokenizer.convert_ids_to_tokens(i) for i in tokenizer.all_special_ids}
    vocabulary = set(tokenizer.get_vocab().values())
    template = template_path.read_text()
    if manifest["settings"]["stop_token_ids"] != [tokenizer.eos_token_id]:
        raise ValueError("frozen stop token differs from the tokenizer")

    coding = {}
    for arm, version, path, digest in zip(("q8", "nvfp4"), (gate2.VERSION, gate3.VERSION), paths, digests, strict=True):
        gate2.pinned(path, digest)
        evidence = gate.read(path)
        if (evidence["gate"] != version or evidence["arm"] != arm or evidence["status"] != "complete"
            or evidence["manifest_sha256"] != gate2.MANIFEST_SHA or evidence["cap"] != gate2.CAP):
            raise ValueError(f"{arm}: wrong fixture or incomplete run")
        coding[arm] = evidence["coding"]

    reports = {}
    for key in TASKS:
        function, signature, task = gate.TASKS[key]
        prompt = (f"Write the standalone Python function {signature}. {task} "
                  "Return only the function in your final answer, fenced as Python or bare. "
                  "Put any standard library imports inside the function.")
        record = manifest["coding"][key]
        text, prompt_ids = gate.render(tokenizer, template, prompt)
        rendered = gate.fixture(text, prompt_ids)
        if (any(value != record[k] for k, value in rendered.items())
            or function != record["function"] or not text.endswith(gate.END + gate.ASSISTANT)):
            raise ValueError(f"{key}: frozen prompt or assistant boundary disagrees with template")
        checked = {}
        for arm, rows in coding.items():
            row = rows[key]
            if row["test_sha256"] != record["test_sha256"]:
                raise ValueError(f"{key}/{arm}: wrong test digest")
            try:
                checked[arm] = audit_row(tokenizer, record, row, specials, vocabulary)
            except ValueError as exc:
                raise ValueError(f"{key}/{arm}: {exc}") from exc
        q8, nvfp4 = (coding[arm][key]["tokens"] for arm in ("q8", "nvfp4"))
        index = next(i for i, (q, n) in enumerate(zip(q8, nvfp4)) if q != n)
        first = {"position_1based": index + 1, "prompt_tokens": len(prompt_ids)}
        for arm, ids in (("q8", q8), ("nvfp4", nvfp4)):
            first[arm] = {"id": ids[index], "token": tokenizer.decode([ids[index]]),
                          "context": tokenizer.decode(ids[max(0, index - 12):index + 13])}
        reports[key] = {"first_difference": first, **checked}
    return reports


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("source", type=Path, help="private inkling-equivalence-1 evidence directory")
    print(json.dumps(audit(parser.parse_args().source), ensure_ascii=False, indent=2))
