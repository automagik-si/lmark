"""Classify completed Inkling coding transcripts from their exact token IDs."""
from dataclasses import dataclass

CAP = 8192
EOS = 200006
WINDOW = 1024
MIN_REPEATS = 8
MIN_SPAN = 64


@dataclass(frozen=True)
class Completion:
    kind: str
    period: int | None = None
    start_token: int | None = None


def classify(tokens: list[int], cap: int = CAP) -> Completion:
    if (not 1 <= len(tokens) <= cap or EOS in tokens[:-1]
            or any(type(token) is not int or token < 0 for token in tokens)):
        raise ValueError("malformed coding token sequence")
    stopped = tokens[-1] == EOS
    if not stopped and len(tokens) != cap:
        raise ValueError("completion ended before the cap without EOS")

    # Exclude EOS from the observation window. It still counts towards the cap.
    end = len(tokens) - int(stopped)
    window_start = max(0, end - WINDOW)
    for period in range(1, (end - window_start) // MIN_REPEATS + 1):
        span = max(MIN_SPAN, MIN_REPEATS * period)
        if end - window_start < span:
            continue
        if all(tokens[i] == tokens[i - period] for i in range(end - span + period, end)):
            # Extend this period backwards for reporting, after it qualifies in the window.
            start = end - span
            while start > 0 and tokens[start - 1] == tokens[start - 1 + period]:
                start -= 1
            return Completion("loop" if stopped else "cap", period, start + 1)
    return Completion("complete" if stopped else "cap")
