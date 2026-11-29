"""Conservative bounds for fixed-task Bernoulli means and paired differences."""
import math


def _kl(observed: float, candidate: float) -> float:
    success = observed * math.log(observed / candidate) if observed else 0.0
    failure = ((1 - observed) * math.log((1 - observed) / (1 - candidate))
               if observed < 1 else 0.0)
    return success + failure


def upper_bound(successes: int, trials: int, *, alpha: float) -> float:
    if not 0 <= successes <= trials or trials < 1 or not 0 < alpha < 1:
        raise ValueError("invalid Bernoulli count or tail probability")
    if successes == trials:
        return 1.0
    if successes == 0:
        return -math.expm1(math.log(alpha) / trials)
    observed = successes / trials
    lo, hi = observed, 1.0
    threshold = -math.log(alpha) / trials
    for _ in range(52):
        middle = (lo + hi) / 2
        if middle in (lo, hi):
            break
        if _kl(observed, middle) < threshold:
            lo = middle
        else:
            hi = middle
    return hi


def lower_bound(successes: int, trials: int, *, alpha: float) -> float:
    return 1 - upper_bound(trials - successes, trials, alpha=alpha)


def rate_interval(successes: int, trials: int) -> tuple[float, float]:
    return (lower_bound(successes, trials, alpha=0.025),
            upper_bound(successes, trials, alpha=0.025))


def paired_adverse_upper(adverse: int, favorable: int, trials: int) -> float:
    if adverse < 0 or favorable < 0 or adverse + favorable > trials:
        raise ValueError("invalid paired discordance counts")
    # Four one-sided bounds jointly cover the two binding adverse differences.
    return (upper_bound(adverse, trials, alpha=0.0125)
            - lower_bound(favorable, trials, alpha=0.0125))
