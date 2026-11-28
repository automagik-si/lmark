"""Where the collectors run and what they read. Every value can be overridden by an environment variable, so tests
and other inference hosts need no code change."""
import os
from pathlib import Path


def _env(name, default):
    v = os.environ.get(name)
    return v if v not in (None, "") else default


def _state_dir():
    base = os.environ.get("XDG_STATE_HOME") or os.path.join(os.path.expanduser("~"), ".local", "state")
    return Path(base) / "inkling-relay"


class Config:
    def __init__(self):
        # "incus": commands run in the container through incus exec; "local": run on this host (tests, or an engine
        # that runs here). Collectors always run outside the agent's sandbox either way.
        self.remote_mode = _env("LMARK_TELEMETRY_REMOTE", "incus")
        self.incus_target = _env("LMARK_INCUS_TARGET", "gpu-host-os:gpu-workbench")
        self.incus_project = _env("LMARK_INCUS_PROJECT", "arcak-svc")
        self.engine_host = _env("LMARK_ENGINE_HOST", "127.0.0.1")
        self.engine_port = int(_env("LMARK_ENGINE_PORT", "8000"))
        self.engine_log = _env("LMARK_ENGINE_LOG", "/models/logs/serve-agent.log")
        self.engine_unit = _env("LMARK_ENGINE_UNIT", "serve-agent")
        self.remote_python = _env("LMARK_REMOTE_PYTHON", "python3")
        self.nvidia_smi = _env("LMARK_NVIDIA_SMI", "nvidia-smi")
        self.scrape_every_s = float(_env("LMARK_SCRAPE_EVERY_S", "1.0"))
        self.scrape_full_every = int(_env("LMARK_SCRAPE_FULL_EVERY", "60"))
        self.gpu_every_ms = int(_env("LMARK_GPU_EVERY_MS", "1000"))
        self.baseline_s = float(_env("LMARK_BASELINE_S", "60"))
        self.relay_log = Path(_env("LMARK_RELAY_LOG", str(_state_dir() / "relay.jsonl")))
        self.relay_stats = Path(_env("LMARK_RELAY_STATS", str(_state_dir() / "relay.stats")))
        # Build-host kernel log (OOM kills of omp, the relay or the jail), read with journalctl. "off" disables it.
        self.host_kernel_log = _env("LMARK_HOST_KERNEL_LOG", "journalctl")
        self.python = _env("LMARK_HOST_PYTHON", "python3")

    def remote(self, argv):
        """argv to run `argv` where the engine lives."""
        if self.remote_mode == "local":
            return list(argv)
        return ["incus", "exec", "-T", self.incus_target, "--project", self.incus_project, "--"] + list(argv)

    def describe(self):
        return {"remote_mode": self.remote_mode, "incus_target": self.incus_target,
                "incus_project": self.incus_project, "engine": f"{self.engine_host}:{self.engine_port}",
                "engine_log": self.engine_log, "engine_unit": self.engine_unit,
                "scrape_every_s": self.scrape_every_s, "gpu_every_ms": self.gpu_every_ms,
                "relay_log": str(self.relay_log), "relay_stats": str(self.relay_stats)}


def load():
    return Config()
