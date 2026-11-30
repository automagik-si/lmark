import copy
import hashlib
import json
from pathlib import Path
import tempfile
import unittest
import unittest.mock
from unittest.mock import patch

import arm_runtime
import runtime

HERE = Path(__file__).resolve().parent.parent
ARM_NAMES = ("dspark", "kv-offload-cpu", "async-scheduling", "prefill-chunk-1280", "allreduce-pcie-ipc")
# RFC-0059 route launches: DSpark at 262,144, each changing only the variables its route names.
ROUTE_NAMES = ("dspark-fit-a-seqs4", "dspark-fit-a-seqs2", "dspark-fit-a-seqs1", "dspark-fit-b",
               "dspark-fit-c-seqs4", "dspark-fit-c-seqs2", "dspark-fit-c-seqs1")
# RFC-0059 amendment: route C at MAX_SEQS 4 with the conv-tail prefix-cache fix on PYTHONPATH.
FIXED = "dspark-fit-c-fix-seqs4"
FIXED_KV = "262,438 tokens, Maximum concurrency for 262,144 tokens per request: 1.00x"


def fix_lines(digest, workers=(3, 4), core=2, manager=True):
    """The fix's own lines in a launch log: installed in each process, used by each worker, built by the core."""
    rows = [f"(APIServer pid=1) INFO 11-30 04:00:01 [lmark_conv_tail_fix.py:152] lmark conv-tail fix {digest} "
            "installed in pid 1 from /models/overlays/x/lmark_conv_tail_fix.py",
            f"(EngineCore pid={core}) INFO 11-30 04:00:08 [lmark_conv_tail_fix.py:152] lmark conv-tail fix {digest} "
            f"installed in pid {core} from /models/overlays/x/lmark_conv_tail_fix.py"]
    for index, pid in enumerate(workers):
        rows.append(f"(Worker_TP{index}_EP{index} pid={pid}) INFO 11-30 04:00:14 [lmark_conv_tail_fix.py:140] lmark "
                    f"conv-tail fix {digest}: conv-state layers use ConvTailBoundaryManager in place of patch 6's "
                    "_ConvTailManager (boundary 64 tokens)")
    if manager:
        rows.append(f"(EngineCore pid={core}) INFO 11-30 04:00:21 [lmark_conv_tail_fix.py:90] lmark conv-tail fix "
                    f"{digest}: conv-state KV groups managed by ConvTailBoundaryManager, at most 25 blocks per "
                    "request (boundary every 64 tokens)")
    return "\n".join(rows) + "\n"
# The argv of the frozen launch, as the live unit and the gate/1 manifest record it.
FROZEN_ARGV = [
    "/models/engines/vllm/.venv/bin/python", "/models/engines/vllm/.venv/bin/vllm", "serve", "/models/nvfp4",
    "--served-model-name", "thinkingmachines/Inkling-2-Mini", "--host", "0.0.0.0", "--port", "8000",
    "--tensor-parallel-size", "2", "--enable-expert-parallel", "--reasoning-parser", "inkling",
    "--language-model-only", "--max-model-len", "262144", "--max-num-seqs", "16",
    "--max-num-batched-tokens", "1024", "--gpu-memory-utilization", "0.98",
    "--kv-cache-memory-bytes", "5600000000", "--no-async-scheduling", "--enable-auto-tool-choice",
    "--tool-call-parser", "inkling", "--enable-prompt-tokens-details"]
# runtime.py, gate.py and window.py are pinned by the frozen gate/1 manifest: an arm must never edit them.
FROZEN_SOURCES = {
    "gate.py": "24c1442b36a1bdddfebacc814bce4fb1b363921a4fa09b67cb6a9f98d2ed7374",
    "offline.py": "322b1d777cce6288e0b554e3522163f56dbf3dab041661ef3b3da2a4ed62b892",
    "reference.cpp": "26ef95038058ea384b2223a13e603975bd1e8027712387e4236cc0d597b3641b",
    "build-reference.sh": "31889c53443d8075e9ff3c01ab05cdc3572d0dc7dac1c5ebdece120786eeeacf",
    "runtime.py": "792ece2914de1bdcf960c9567866c94b8659bc925f3090236ec6769a30fc8713",
    "window.py": "1b93f67bec72b376613c4c007d0db885dada3f6ae6021da77b0118c459af17a4",
}


def worker(variables, zeroed=0):
    """One row of arm_runtime.worker_environment: what /proc shows of a GPU worker."""
    return {"process": "VLLM::Worker_TP", "environ_bytes": 1642, "zeroed_prefix_bytes": zeroed,
            "visible_names": sorted(key for key, value in variables.items() if value is not None),
            "variables": variables}


def serve_log(kv="266,485 tokens, Maximum concurrency for 262,144 tokens per request: 1.02x",
              speculative="None", kv_bytes=5600000000):
    return "\n".join((
        "(APIServer pid=1) INFO 11-30 04:00:00 [startup.py:96] non-default args: {'model': '/models/nvfp4', "
        f"'max_model_len': 262144, 'kv_cache_memory_bytes': {kv_bytes}, 'max_num_batched_tokens': 1280}}",
        "(EngineCore pid=2) INFO 11-30 04:00:09 [core.py:156] Initializing a V1 LLM engine (v0.34.1rc1) with "
        f"config: model='/models/nvfp4', speculative_config={speculative}, dtype=torch.bfloat16, "
        "max_seq_len=262144, kv_cache_dtype=auto, seed=0",
        "(Worker pid=3) INFO 11-30 04:00:12 [cuda_communicator.py:380] Using ['PYNCCL'] all-reduce backends "
        "(in dispatch order) for group 'tp:0'",
        f"(EngineCore pid=2) INFO 11-30 04:00:20 [kv_cache_utils.py:1218] GPU KV cache size: {kv}",
        "(EngineCore pid=2) INFO 11-30 04:00:20 [kv_cache_utils.py:908] kv cache group sizes "
        "(8, 8, 8, 8, 8, 8, 64, 64, 64, 64, 64, 64)",
        "INFO:     Application startup complete.")) + "\n"


class LaunchScript(unittest.TestCase):
    def test_frozen_sources_keep_their_gate1_digests(self):
        for name, digest in FROZEN_SOURCES.items():
            with self.subTest(name=name):
                self.assertEqual(hashlib.sha256((HERE / name).read_bytes()).hexdigest(), digest)

    def test_script_mirror_reproduces_the_frozen_argv_and_the_script_defaults(self):
        self.assertEqual(arm_runtime.launch_argv(arm_runtime.FROZEN_ENV), FROZEN_ARGV)
        self.assertEqual(arm_runtime.FROZEN_ENV, runtime.ENGINE_ENV)
        bare = arm_runtime.options(arm_runtime.launch_argv({}))
        self.assertEqual((bare["--max-model-len"], bare["--max-num-seqs"], bare["--max-num-batched-tokens"],
                          bare["--gpu-memory-utilization"], bare["--kv-cache-memory-bytes"]),
                         ("8448", "32", "1024", "0.98", "4700000000"))
        # SPEC=1 appends the drafter config after EXTRA, exactly as `set -- ... "$@"` does.
        speculative = arm_runtime.launch_argv(arm_runtime.merged({"SPEC": "1"}))
        self.assertEqual(speculative[:-2], FROZEN_ARGV)
        self.assertEqual(json.loads(speculative[-1]),
                         {"method": "dspark", "num_speculative_tokens": 7, "draft_sample_method": "probabilistic"})

    def test_argv_delta_names_removed_added_and_changed_flags(self):
        changed = FROZEN_ARGV[:FROZEN_ARGV.index("1024")] + ["2048"] + FROZEN_ARGV[FROZEN_ARGV.index("1024") + 1:]
        self.assertEqual(arm_runtime.argv_delta(FROZEN_ARGV, changed),
                         {"removed": {}, "added": {}, "changed": {"--max-num-batched-tokens": ["1024", "2048"]}})
        self.assertEqual(arm_runtime.argv_delta(FROZEN_ARGV, FROZEN_ARGV),
                         {"removed": {}, "added": {}, "changed": {}})
        with self.assertRaises(ValueError):
            arm_runtime.argv_delta(FROZEN_ARGV, ["python", *FROZEN_ARGV[1:]])
        with self.assertRaises(ValueError):
            arm_runtime.options([*FROZEN_ARGV, "--max-model-len", "8448"])


class ArmFiles(unittest.TestCase):
    def test_every_committed_arm_changes_exactly_its_declared_field(self):
        self.assertEqual({path.stem for path in arm_runtime.ARMS.glob("*.json")},
                         {*ARM_NAMES, *ROUTE_NAMES, FIXED, "probe-window", "dspark-diag-window",
                          "dspark-fit-window", "dspark-route-c-window", "dspark-route-c-fix-window",
                          "capacity-prompt"})
        fields = set()
        for name in ARM_NAMES:
            with self.subTest(arm=name):
                arm = arm_runtime.load_arm(name)
                fields.add(arm["field"])
                argv = arm_runtime.launch_argv(arm_runtime.merged(arm["env"]))
                self.assertEqual(arm_runtime.argv_delta(FROZEN_ARGV, argv), arm["argv_delta"])
                frozen = arm_runtime.options(FROZEN_ARGV)
                for flag in ("--max-model-len", "--kv-cache-memory-bytes", "--max-num-seqs"):
                    self.assertEqual(arm_runtime.options(argv)[flag], frozen[flag])
        self.assertEqual(len(fields), len(ARM_NAMES))
        self.assertEqual(arm_runtime.load_arm("allreduce-pcie-ipc")["argv_delta"],
                         {"removed": {}, "added": {}, "changed": {}})

    def test_a_malformed_arm_is_refused(self):
        good = json.loads((arm_runtime.ARMS / "prefill-chunk-1280.json").read_text())
        cases = {
            "second field": {"env": {"BATCH": "1280", "MAX_SEQS": "8"}},
            "undeclared delta": {"env": {"BATCH": "1344"}},
            "unknown class": {"class": "free"},
            "frozen value": {"env": {"MAX_LEN": "262144"},
                             "argv_delta": {"removed": {}, "added": {}, "changed": {}}},
            "script variable without argv change": {"env": {"GPU_UTIL": "0.98"},
                                                    "argv_delta": {"removed": {}, "added": {}, "changed": {}}},
            "extra key": {"note": "x"},
            "wrong name": {"arm": "other"},
        }
        with tempfile.TemporaryDirectory() as temporary:
            directory = Path(temporary)
            for label, change in cases.items():
                with self.subTest(case=label):
                    (directory / "prefill-chunk-1280.json").write_text(json.dumps(good | change))
                    with self.assertRaises(ValueError):
                        arm_runtime.load_arm("prefill-chunk-1280", directory)
            (directory / "prefill-chunk-1280.json").write_text(json.dumps(good))
            self.assertEqual(arm_runtime.load_arm("prefill-chunk-1280", directory)["field"],
                             "max_num_batched_tokens")
        for name in ("../x", "", "Arm", "a/b"):
            with self.assertRaises(ValueError):
                arm_runtime.load_arm(name)


class RouteFiles(unittest.TestCase):
    def test_every_route_changes_exactly_the_variables_rfc0059_names(self):
        frozen = arm_runtime.options(FROZEN_ARGV)
        for name in ROUTE_NAMES:
            with self.subTest(route=name):
                arm = arm_runtime.load_arm(name)
                self.assertEqual((arm["rfc"], arm["field"], arm["unit"]), ("0059", "rfc0059_route", "lmark-dspark"))
                self.assertEqual(tuple(arm["env"]), arm_runtime.ROUTES[arm["route"]])
                self.assertEqual(arm["class"], "output-changing until shown lossless; new system row")
                argv = arm_runtime.options(arm_runtime.launch_argv(arm_runtime.merged(arm["env"])))
                self.assertEqual(json.loads(argv["--speculative-config"]),
                                 {"method": "dspark", "num_speculative_tokens": 7,
                                  "draft_sample_method": "probabilistic"})
                changed = {"--kv-cache-memory-bytes"} | ({"--max-num-seqs"} if arm["route"] in "AC" else set())
                self.assertEqual(set(arm["argv_delta"]["changed"]), changed)
                for flag in set(frozen) - changed:
                    self.assertEqual(argv[flag], frozen[flag])
                self.assertEqual([row["variable"] for row in arm["fields"]], list(arm["env"]))
                self.assertNotIn("greedy-token-match", arm["regate"])
        route_a = [arm_runtime.load_arm(name)["env"] for name in ROUTE_NAMES[:3]]
        self.assertEqual([env["MAX_SEQS"] for env in route_a], ["4", "2", "1"])
        self.assertEqual({env["KV_BYTES"] for env in route_a}, {"6000000000"})
        route_b = arm_runtime.load_arm("dspark-fit-b")
        self.assertEqual(route_b["env"], {"SPEC": "1", "INKLING_CONV_TAIL": "1", "KV_BYTES": "5140000000"})
        self.assertIn("prefix-cache-150k", route_b["regate"])
        self.assertEqual(arm_runtime.unit_of(route_b), "lmark-dspark")
        self.assertEqual(arm_runtime.log_of(route_b), runtime.LOG.with_name("lmark-dspark.log"))
        self.assertEqual((arm_runtime.unit_of(arm_runtime.load_arm("dspark")),
                          arm_runtime.log_of(arm_runtime.load_arm("dspark"))), (runtime.UNIT, runtime.LOG))

    def test_route_c_is_both_changes_at_once_and_takes_route_b_gate(self):
        route_b = arm_runtime.load_arm("dspark-fit-b")
        for name, seqs in zip(ROUTE_NAMES[4:], ("4", "2", "1")):
            with self.subTest(route=name):
                arm = arm_runtime.load_arm(name)
                self.assertEqual(arm["route"], "C")
                self.assertEqual(arm["env"], {"SPEC": "1", "INKLING_CONV_TAIL": "1", "MAX_SEQS": seqs,
                                              "KV_BYTES": "5140000000"})
                # Route B's variables with route A's MAX_SEQS, and nothing else.
                self.assertEqual({key: value for key, value in arm["env"].items() if key != "MAX_SEQS"},
                                 route_b["env"])
                self.assertEqual(arm["argv_delta"]["changed"], {
                    "--max-num-seqs": ["16", seqs], "--kv-cache-memory-bytes": ["5600000000", "5140000000"]})
                self.assertEqual(arm["argv_delta"]["added"], route_b["argv_delta"]["added"])
                self.assertEqual(arm["regate"], route_b["regate"])
        good = json.loads((arm_runtime.ARMS / "dspark-fit-c-seqs4.json").read_text())
        env = good["env"]
        cases = {
            "no MAX_SEQS": {"env": {key: value for key, value in env.items() if key != "MAX_SEQS"}},
            "frozen MAX_SEQS": {"env": env | {"MAX_SEQS": "16"}},
            "conv-tail off": {"env": env | {"INKLING_CONV_TAIL": "0"}},
            "route A's gate": {"regate": ["gate3a", "fixture-v2"]},
            "undeclared MAX_SEQS": {"env": env | {"MAX_SEQS": "8"}},
        }
        with tempfile.TemporaryDirectory() as temporary:
            directory = Path(temporary)
            for label, change in cases.items():
                with self.subTest(case=label):
                    (directory / "dspark-fit-c-seqs4.json").write_text(json.dumps(good | change))
                    with self.assertRaises(ValueError):
                        arm_runtime.load_arm("dspark-fit-c-seqs4", directory)

    def test_the_fixed_launch_is_route_c_plus_the_committed_overlay_and_nothing_else(self):
        arm, base = arm_runtime.load_arm(FIXED), arm_runtime.load_arm("dspark-fit-c-seqs4")
        fix = arm_runtime.overlay()
        module = arm_runtime.OVERLAY_SOURCE / "lmark_conv_tail_fix.py"
        self.assertEqual(fix["sha256"], hashlib.sha256(module.read_bytes()).hexdigest())
        self.assertEqual(sorted(fix["files"]), ["lmark_conv_tail_fix-1.dist-info/METADATA",
                                                "lmark_conv_tail_fix-1.dist-info/entry_points.txt",
                                                "lmark_conv_tail_fix.py"])
        # Its own directory, named after its digest, outside the engine's site-packages.
        self.assertEqual(fix["pythonpath"], f"/models/overlays/lmark-conv-tail-fix.{fix['sha256'][:16]}")
        self.assertNotIn(str(runtime.PACKAGES), fix["pythonpath"])
        self.assertEqual(arm["overlay"], fix)
        self.assertEqual(arm["env"], base["env"] | {"KV_BYTES": "5250000000", "PYTHONPATH": fix["pythonpath"]})
        self.assertEqual((arm["route"], arm["unit"], arm["regate"]), ("C", "lmark-dspark", base["regate"]))
        self.assertIn(fix["sha256"], arm["candidate"])
        # PYTHONPATH is not a launch-script variable: the argv differs from route C only in the KV budget.
        self.assertEqual(arm["argv_delta"]["changed"], {
            "--max-num-seqs": ["16", "4"], "--kv-cache-memory-bytes": ["5600000000", "5250000000"]})
        self.assertEqual(arm["argv_delta"]["added"], base["argv_delta"]["added"])
        self.assertNotIn("PYTHONPATH", arm_runtime.FROZEN_ENV)
        self.assertTrue(arm_runtime.fixed(arm["env"]) and not arm_runtime.fixed(base["env"]))
        good = json.loads((arm_runtime.ARMS / f"{FIXED}.json").read_text())
        env = good["env"]
        cases = {
            "another directory": {"env": env | {"PYTHONPATH": "/models/overlays/other"}},
            "the engine's site-packages": {"env": env | {"PYTHONPATH": str(runtime.PACKAGES)}},
            "no PYTHONPATH": {"env": {key: value for key, value in env.items() if key != "PYTHONPATH"}},
            "another module digest": {"overlay": good["overlay"] | {"sha256": "0" * 64}},
            "another file": {"overlay": good["overlay"] | {"files": good["overlay"]["files"] | {"x.pth": "0" * 64}}},
            "on route B": {"route": "B"},
            "PYTHONPATH without the overlay": {key: value for key, value in good.items() if key != "overlay"},
        }
        with tempfile.TemporaryDirectory() as temporary:
            directory = Path(temporary)
            for label, change in cases.items():
                with self.subTest(case=label):
                    changed = change if "arm" in change else good | change
                    (directory / f"{FIXED}.json").write_text(json.dumps(changed))
                    with self.assertRaises(ValueError):
                        arm_runtime.load_arm(FIXED, directory)
            (directory / f"{FIXED}.json").write_text(json.dumps(good))
            self.assertEqual(arm_runtime.load_arm(FIXED, directory)["overlay"], fix)

    def test_the_overlay_is_installed_once_and_never_overwritten(self):
        with tempfile.TemporaryDirectory() as temporary, patch.object(arm_runtime, "OVERLAY_ROOT", Path(temporary)):
            declared = arm_runtime.overlay()
            root = Path(declared["pythonpath"])
            self.assertEqual(root.parent, Path(temporary))
            self.assertEqual(arm_runtime.install_overlay(declared), declared["files"])
            module = root / "lmark_conv_tail_fix.py"
            self.assertEqual(module.read_bytes(), (arm_runtime.OVERLAY_SOURCE / "lmark_conv_tail_fix.py").read_bytes())
            self.assertEqual(module.stat().st_mode & 0o777, 0o444)
            stamp = module.stat().st_mtime_ns
            # A second launch finds it in place and only verifies it.
            self.assertEqual(arm_runtime.install_overlay(declared), declared["files"])
            self.assertEqual(module.stat().st_mtime_ns, stamp)
            # The engine's own bytecode cache is not part of the fix.
            (root / "__pycache__").mkdir()
            (root / "__pycache__" / "lmark_conv_tail_fix.cpython-312.pyc").write_bytes(b"x")
            self.assertEqual(arm_runtime.installed_overlay(declared), declared["files"])
            with self.assertRaisesRegex(ValueError, "not the one staged"):
                arm_runtime.install_overlay(declared | {"sha256": "0" * 64})
            (root / "sitecustomize.py").write_text("")
            with self.assertRaisesRegex(ValueError, "does not hold exactly"):
                arm_runtime.install_overlay(declared)
            (root / "sitecustomize.py").unlink()
            module.chmod(0o644)
            module.write_text("changed")
            with self.assertRaisesRegex(ValueError, "does not hold exactly"):
                arm_runtime.install_overlay(declared)
            self.assertEqual(module.read_text(), "changed")

    def test_the_fix_is_proven_by_its_own_lines_in_the_last_launch(self):
        declared = arm_runtime.overlay()
        digest = declared["sha256"]
        head = serve_log(FIXED_KV, kv_bytes=5250000000)
        proof = arm_runtime.fix_evidence(head + fix_lines(digest), declared)
        self.assertTrue(proof["proves_fix_loaded"])
        self.assertEqual((proof["workers_using_the_fix"], proof["engine_core_managing"]),
                         (["Worker_TP0_EP0", "Worker_TP1_EP1"], ["EngineCore"]))
        self.assertEqual([row["event"] for row in proof["lines"]],
                         ["installed", "installed", "layer-config", "layer-config", "manager"])
        refused = {"no line at all": head, "one worker only": head + fix_lines(digest, workers=(3,)),
                   "the engine core never built the manager": head + fix_lines(digest, manager=False),
                   "another digest": head + fix_lines("0" * 64),
                   "two digests": head + fix_lines(digest) + fix_lines("0" * 64),
                   # Lines of an earlier launch in the same log say nothing about this one.
                   "an earlier launch": head + fix_lines(digest) + head}
        for label, text in refused.items():
            with self.subTest(case=label):
                self.assertFalse(arm_runtime.fix_evidence(text, declared)["proves_fix_loaded"])

    def test_a_malformed_route_is_refused(self):
        good = json.loads((arm_runtime.ARMS / "dspark-fit-b.json").read_text())
        env = good["env"]
        cases = {
            "a variable the route does not name": {"env": env | {"BATCH": "1280"}},
            "another window": {"env": env | {"MAX_LEN": "8448"}},
            "no drafter": {"env": {key: value for key, value in env.items() if key != "SPEC"}},
            "conv-tail off": {"env": env | {"INKLING_CONV_TAIL": "0"}},
            "frozen KV budget": {"env": env | {"KV_BYTES": "5600000000"}},
            "undeclared KV budget": {"env": env | {"KV_BYTES": "5150000000"}},
            "route A variables under route B": {"route": "A"},
            "route C variables under route B": {"route": "C"},
            "unknown route": {"route": "Z"},
            "serve-agent as the unit": {"unit": "serve-agent"},
            "no prefix-cache check": {"regate": ["gate3a", "fixture-v2"]},
            "another class": {"class": "output-identical"},
            "fields out of step": {"fields": good["fields"][:2]},
            "extra key": {"note": "x"},
        }
        with tempfile.TemporaryDirectory() as temporary:
            directory = Path(temporary)
            for label, change in cases.items():
                with self.subTest(case=label):
                    (directory / "dspark-fit-b.json").write_text(json.dumps(good | change))
                    with self.assertRaises(ValueError):
                        arm_runtime.load_arm("dspark-fit-b", directory)
            (directory / "dspark-fit-b.json").write_text(json.dumps(good))
            self.assertEqual(arm_runtime.load_arm("dspark-fit-b", directory)["route"], "B")


class LogReading(unittest.TestCase):
    def test_reads_only_the_last_launch(self):
        earlier = serve_log("277,692 tokens, Maximum concurrency for 262,144 tokens per request: 1.06x")
        refused = "\n".join(serve_log().splitlines()[:2]) + (
            "\n(EngineCore pid=2) ERROR ValueError: To serve at least one request with the model's max seq len "
            "(262144), (5.74 GiB KV cache is needed, which is larger than the available KV cache memory "
            "(5.22 GiB). Based on the available memory, the estimated maximum model length is 237696.\n"
            "(APIServer pid=1) RuntimeError: EngineCore failed to start.\n")
        evidence = arm_runtime.launch_evidence(earlier + refused)
        self.assertEqual(evidence["kv_capacity"], "")
        self.assertIn("speculative_config=None", evidence["settings"])
        lines = arm_runtime.refusal(refused)
        self.assertEqual(len(lines), 2)
        self.assertIn("estimated maximum model length is 237696", lines[0])
        self.assertEqual(arm_runtime.launch_evidence(earlier)["all_reduce"],
                         ["Using ['PYNCCL'] all-reduce backends (in dispatch order) for group 'tp:0'"])

    def test_capacity_line(self):
        self.assertEqual(
            arm_runtime.capacity("277,692 tokens, Maximum concurrency for 262,144 tokens per request: 1.06x"),
            {"tokens": 277692, "max_model_len": 262144, "concurrency": 1.06})
        with self.assertRaises(ValueError):
            arm_runtime.capacity("")

    def test_startup_outcomes(self):
        with tempfile.TemporaryDirectory() as temporary:
            log = Path(temporary) / "serve.log"
            log.write_text("old launch\nINFO:     Application startup complete.\n")
            offset = log.stat().st_size
            with log.open("a") as file:
                file.write(serve_log())
            with patch.object(arm_runtime.subprocess, "run") as run:
                run.return_value.returncode = 0
                outcome, text = arm_runtime.wait_startup(log, offset, "unit", limit=5, quiet=0.05)
                self.assertEqual(outcome, "ready")
                self.assertNotIn("old launch", text)
                with log.open("a") as file:
                    file.write("RuntimeError: EngineCore failed to start.\n")
                offset = log.stat().st_size - len("RuntimeError: EngineCore failed to start.\n")
                self.assertEqual(arm_runtime.wait_startup(log, offset, "unit", limit=5, quiet=0.05)[0], "failed")
                offset = log.stat().st_size
                run.return_value.returncode = 3
                self.assertEqual(arm_runtime.wait_startup(log, offset, "unit", limit=5, quiet=0.05, idle=0.05)[0],
                                 "exited")
                run.return_value.returncode = 0
                self.assertEqual(arm_runtime.wait_startup(log, offset, "unit", limit=0.2, quiet=0.05, idle=0.05)[0],
                                 "timeout")

    def test_card_memory_keeps_the_peak_per_card(self):
        memory = arm_runtime.CardMemory.__new__(arm_runtime.CardMemory)
        memory.peak, memory.samples = {}, 0
        for line in ("0, 15100\n", "1, 15090\n", "Unable to query\n", "0, 15648\n", "1, 15000\n"):
            memory.record(line)
        self.assertEqual((memory.peak, memory.samples), ({"0": 15648, "1": 15090}, 4))


class ArmSnapshot(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.log = Path(self.temporary.name) / "serve-agent.log"
        self.log.write_text(serve_log())
        self.arm = arm_runtime.load_arm("prefill-chunk-1280")
        self.env = arm_runtime.merged(self.arm["env"])
        self.models = {"data": [{"id": runtime.MODEL, "root": "/models/nvfp4", "max_model_len": 262144}]}
        self.argv = arm_runtime.launch_argv(self.env)
        self.environment = {}
        self.workers = None

    def snapshot(self, arm=None):
        def get(path):
            return {"/health": "", "/v1/models": json.dumps(self.models),
                    "/metrics": "vllm:num_requests_running{engine=\"0\"} 0.0\n"
                                "vllm:num_requests_waiting{engine=\"0\"} 0.0\n"}[path]

        state = ({"InvocationID": "abc", "MainPID": "1"}, self.argv,
                 [f"{key}={value}" for key, value in self.env.items()], self.environment)
        self.units = []

        def unit_state(unit):
            self.units.append(unit)
            return state

        def workers(unit, keys):
            self.assertEqual(unit, self.units[-1])
            return ({pid: worker(dict(keys)) for pid in ("11", "12")} if self.workers is None else self.workers)

        with (patch.object(arm_runtime, "unit_state", side_effect=unit_state),
              patch.object(arm_runtime, "worker_environment", side_effect=workers),
              patch.object(runtime, "get", side_effect=get), patch.object(runtime, "LOG", self.log),
              patch.object(runtime, "sha", return_value=arm_runtime.SCRIPT_SHA)):
            return arm_runtime.snapshot(arm or self.arm)

    def test_a_declared_arm_passes_capacity_proof_one_and_two(self):
        state = self.snapshot()
        self.assertEqual(state["kv_capacity_parsed"], {"tokens": 266485, "max_model_len": 262144,
                                                       "concurrency": 1.02})
        self.assertEqual(state["argv_delta"], self.arm["argv_delta"])
        self.assertEqual(state["frozen_argv"], FROZEN_ARGV)
        self.assertEqual(state["queue"], {"running": 0.0, "waiting": 0.0})
        self.assertEqual(state["arm_file_sha256"],
                         hashlib.sha256((arm_runtime.ARMS / "prefill-chunk-1280.json").read_bytes()).hexdigest())

    def test_any_other_argv_difference_fails(self):
        for argv in (FROZEN_ARGV, [*self.argv, "--async-scheduling"],
                     arm_runtime.launch_argv(arm_runtime.merged({"BATCH": "1344"}))):
            with self.subTest(argv=argv[-3:]):
                self.argv = argv
                with self.assertRaisesRegex(ValueError, "exactly max_num_batched_tokens"):
                    self.snapshot()

    def test_unit_environment_must_be_frozen_plus_the_field(self):
        self.env = self.env | {"GPU_UTIL": "0.98"}
        with self.assertRaisesRegex(ValueError, "unit environment"):
            self.snapshot()

    def test_capacity_below_one_full_request_fails(self):
        for line in ("237,705 tokens, Maximum concurrency for 262,144 tokens per request: 0.91x",
                     "35,156 tokens, Maximum concurrency for 8,448 tokens per request: 4.16x"):
            with self.subTest(line=line):
                self.log.write_text(serve_log(line))
                with self.assertRaisesRegex(ValueError, "KV capacity"):
                    self.snapshot()

    def test_model_length_kv_budget_and_drafter_are_checked(self):
        self.models["data"][0]["max_model_len"] = 8448
        with self.assertRaisesRegex(ValueError, "262144 tokens"):
            self.snapshot()
        self.models["data"][0]["max_model_len"] = 262144
        self.log.write_text(serve_log(kv_bytes=5700000000))
        with self.assertRaisesRegex(ValueError, "KV byte budget"):
            self.snapshot()
        self.log.write_text(serve_log(speculative="SpeculativeConfig(method='dspark')"))
        with self.assertRaisesRegex(ValueError, "speculative config"):
            self.snapshot()

    def test_dspark_arm_requires_an_active_drafter(self):
        arm = arm_runtime.load_arm("dspark")
        self.env = arm_runtime.merged(arm["env"])
        self.argv = arm_runtime.launch_argv(self.env)
        with self.assertRaisesRegex(ValueError, "speculative config"):
            self.snapshot(arm)
        self.log.write_text(serve_log(speculative="SpeculativeConfig(method='dspark')"))
        self.assertEqual(self.snapshot(arm)["field"], "speculative_config")

    def test_environment_only_arm_must_reach_the_engine_process(self):
        arm = arm_runtime.load_arm("allreduce-pcie-ipc")
        self.env = arm_runtime.merged(arm["env"])
        self.argv = copy.copy(FROZEN_ARGV)
        with self.assertRaisesRegex(ValueError, "did not reach the engine"):
            self.snapshot(arm)
        self.environment = {"VLLM_ALLREDUCE_USE_FLASHINFER_PCIE_IPC": "1"}
        self.assertEqual(self.snapshot(arm)["process_environment"], self.environment)

    def route(self, name="dspark-fit-b"):
        arm = arm_runtime.load_arm(name)
        self.env = arm_runtime.merged(arm["env"])
        self.argv = arm_runtime.launch_argv(self.env)
        self.environment = {"INKLING_CONV_TAIL": "1"} if arm["route"] in "BC" else {}
        self.workers = None
        self.route_log = self.log.with_name("lmark-dspark.log")
        self.route_log.write_text(serve_log(
            "262,989 tokens, Maximum concurrency for 262,144 tokens per request: 1.00x",
            speculative="SpeculativeConfig(method='dspark')", kv_bytes=int(arm["env"]["KV_BYTES"])))
        return arm

    def test_a_route_is_read_from_its_own_unit_and_log(self):
        arm = self.route()
        state = self.snapshot(arm)
        self.assertEqual(self.units, ["lmark-dspark"])
        self.assertEqual((state["unit"], state["route"], state["rfc"], state["field"]),
                         ("lmark-dspark", "B", "0059", "rfc0059_route"))
        self.assertEqual(state["process_environment"], {"INKLING_CONV_TAIL": "1"})
        self.assertEqual(state["unit_environment"]["KV_BYTES"], "5140000000")
        self.assertEqual(state["kv_capacity_parsed"]["tokens"], 262989)
        self.assertEqual(state["argv_delta"]["changed"], {"--kv-cache-memory-bytes": ["5600000000", "5140000000"]})
        # gate3.py --arm-snapshot needs every one of these.
        for key in ("arm", "field", "baseline", "candidate", "class", "arm_file_sha256", "invocation",
                    "process_argv", "effective_config_sha256", "kv_capacity"):
            self.assertTrue(state[key], key)

    def test_a_route_is_held_to_its_declared_launch(self):
        arm = self.route()
        self.environment = {}
        with self.assertRaisesRegex(ValueError, "did not reach the engine"):
            self.snapshot(arm)
        arm = self.route()
        self.route_log.write_text(serve_log(speculative="SpeculativeConfig(method='dspark')"))
        with self.assertRaisesRegex(ValueError, "KV byte budget"):
            self.snapshot(arm)
        arm = self.route()
        self.route_log.write_text(serve_log(kv_bytes=5140000000))
        with self.assertRaisesRegex(ValueError, "speculative config"):
            self.snapshot(arm)
        arm = self.route()
        self.route_log.write_text(serve_log(
            "241,088 tokens, Maximum concurrency for 262,144 tokens per request: 0.92x",
            speculative="SpeculativeConfig(method='dspark')", kv_bytes=5140000000))
        with self.assertRaisesRegex(ValueError, "KV capacity"):
            self.snapshot(arm)
        arm = self.route()
        self.argv = arm_runtime.launch_argv(arm_runtime.merged(arm_runtime.load_arm("dspark-fit-a-seqs2")["env"]))
        with self.assertRaisesRegex(ValueError, "lmark-dspark argv does not differ .* exactly rfc0059_route"):
            self.snapshot(arm)
        arm = self.route("dspark-fit-a-seqs2")
        self.route_log.write_text(serve_log(
            "262,712 tokens, Maximum concurrency for 262,144 tokens per request: 1.00x",
            speculative="SpeculativeConfig(method='dspark')", kv_bytes=6000000000))
        self.assertEqual(self.snapshot(arm)["argv_delta"]["changed"]["--max-num-seqs"], ["16", "2"])

    def test_route_c_is_read_in_every_gpu_worker(self):
        arm = self.route("dspark-fit-c-seqs2")
        state = self.snapshot(arm)
        self.assertEqual((state["route"], state["unit"]), ("C", "lmark-dspark"))
        self.assertEqual({pid: row["variables"] for pid, row in state["worker_environment"].items()},
                         {"11": {"INKLING_CONV_TAIL": "1"}, "12": {"INKLING_CONV_TAIL": "1"}})
        self.assertEqual(state["argv_delta"]["changed"]["--max-num-seqs"], ["16", "2"])
        self.assertEqual(state["conv_tail_layout"], {
            "kv_tokens": 262989, "kv_tokens_with_conv_tail": 262989, "boots_without_conv_tail": False,
            "kv_tokens_without_conv_tail": 225056, "proves_conv_tail": True})
        # vLLM zeroes a worker's inherited environment block: not visible there is not a contradiction.
        arm = self.route("dspark-fit-c-seqs2")
        self.workers = {"11": worker({"INKLING_CONV_TAIL": None}, zeroed=1232),
                        "12": worker({"INKLING_CONV_TAIL": None}, zeroed=1232)}
        self.assertEqual(self.snapshot(arm)["worker_environment"]["12"]["zeroed_prefix_bytes"], 1232)
        refused = ({}, {"11": worker({"INKLING_CONV_TAIL": "1"}), "12": worker({"INKLING_CONV_TAIL": "0"}, 1232)},
                   {"11": worker({"INKLING_CONV_TAIL": "1"}), "12": worker({"INKLING_CONV_TAIL": None})})
        for workers in refused:
            arm = self.route("dspark-fit-c-seqs2")
            self.workers = workers
            with self.assertRaisesRegex(ValueError, "a GPU worker contradicts"):
                self.snapshot(arm)
        # The KV line has to be the conv-tail layout: any other capacity is not this launch.
        arm = self.route("dspark-fit-c-seqs2")
        self.route_log.write_text(serve_log(
            "262,712 tokens, Maximum concurrency for 262,144 tokens per request: 1.00x",
            speculative="SpeculativeConfig(method='dspark')", kv_bytes=5140000000))
        with self.assertRaisesRegex(ValueError, "not the conv-tail layout"):
            self.snapshot(arm)
        # A route without a pass-through variable reads no worker.
        arm = self.route("dspark-fit-a-seqs2")
        self.route_log.write_text(serve_log(
            "262,712 tokens, Maximum concurrency for 262,144 tokens per request: 1.00x",
            speculative="SpeculativeConfig(method='dspark')", kv_bytes=6000000000))
        self.workers = {}
        self.assertEqual(self.snapshot(arm)["worker_environment"], {})

    def fixed_route(self, kv=FIXED_KV, lines=None):
        arm = arm_runtime.load_arm(FIXED)
        self.env = arm_runtime.merged(arm["env"])
        self.argv = arm_runtime.launch_argv(self.env)
        self.environment = {"INKLING_CONV_TAIL": "1", "PYTHONPATH": arm["overlay"]["pythonpath"]}
        self.workers = None
        self.route_log = self.log.with_name("lmark-dspark.log")
        self.route_log.write_text(serve_log(kv, speculative="SpeculativeConfig(method='dspark')", kv_bytes=5250000000)
                                  + (fix_lines(arm["overlay"]["sha256"]) if lines is None else lines))
        return arm

    def test_the_fixed_launch_is_held_to_the_fix_in_the_log_the_kv_line_and_on_disk(self):
        with patch.object(arm_runtime, "installed_overlay", side_effect=lambda declared: declared["files"]):
            arm = self.fixed_route()
            state = self.snapshot(arm)
            self.assertEqual(state["process_environment"], {"INKLING_CONV_TAIL": "1",
                                                            "PYTHONPATH": arm["overlay"]["pythonpath"]})
            self.assertEqual(state["overlay"], arm_runtime.overlay())
            self.assertEqual((state["conv_tail_fix"]["sha256"], state["conv_tail_fix"]["proves_fix_loaded"],
                              state["conv_tail_fix"]["installed_files"]),
                             (arm["overlay"]["sha256"], True, arm["overlay"]["files"]))
            # 4,450 pages: 262,438 tokens with the fix's 25 blocks per conv group, 268,602 with patch 6's 8.
            self.assertEqual(state["conv_tail_layout"], {
                "kv_tokens": 262438, "kv_tokens_with_conv_tail": 262438, "boots_without_conv_tail": False,
                "kv_tokens_without_conv_tail": 229860, "proves_conv_tail": True,
                "kv_tokens_without_the_fix": 268602, "proves_conv_tail_fix": True})
            # Patch 6's unfixed manager at the same budget reads as more tokens: not this launch.
            arm = self.fixed_route("268,602 tokens, Maximum concurrency for 262,144 tokens per request: 1.02x")
            with self.assertRaisesRegex(ValueError, "not the conv-tail layout"):
                self.snapshot(arm)
            arm = self.fixed_route(lines="")
            with self.assertRaisesRegex(ValueError, "conv-tail fix is not proven"):
                self.snapshot(arm)
            arm = self.fixed_route()
            self.environment = {"INKLING_CONV_TAIL": "1"}
            with self.assertRaisesRegex(ValueError, "did not reach the engine"):
                self.snapshot(arm)
        arm = self.fixed_route()
        with (patch.object(arm_runtime, "installed_overlay", side_effect=ValueError("does not hold exactly")),
              self.assertRaisesRegex(ValueError, "does not hold exactly")):
            self.snapshot(arm)

    def test_the_frozen_launch_is_proven_untouched_by_the_fix(self):
        imports = {"fix_module_found": False, "general_plugins": [], "overlay_on_sys_path": [],
                   "patch6_file": "/x/sconv_swa_attn.py", "manager_bases": ["DFlashSlidingWindowManager"],
                   "layer_config": "SingleTypeKVCacheManager.layer_config", "layer_config_is_the_engines": True,
                   "dflash_layer_config_wrapped": False,
                   "retention": "DFlashSlidingWindowManager.reachable_block_mask",
                   "hit": "_ConvTailManager.find_longest_cache_hit"}
        unit_env = [f"{key}={value}" for key, value in arm_runtime.FROZEN_ENV.items()]

        def proof(environment=None, unit=unit_env, log="", found=imports):
            calls = []

            def run(command, **kwargs):
                calls.append((command, kwargs))
                return unittest.mock.Mock(stdout="warning\n" + json.dumps(found) + "\n")

            self.log.write_text(serve_log() + log)
            state = ({"InvocationID": "frozen-1"}, FROZEN_ARGV, unit, environment or {"PATH": "/bin"})
            with (patch.object(arm_runtime, "unit_state", return_value=state),
                  patch.object(arm_runtime, "patches", return_value=[{"path": "x.py", "sha256": "1"}]),
                  patch.object(runtime, "sha", return_value="2"), patch.object(runtime, "LOG", self.log),
                  patch.object(arm_runtime.subprocess, "run", side_effect=run)):
                result = arm_runtime.frozen_proof()
            (command, kwargs), = calls
            # The engine's own Python, in the frozen unit's environment, on CPU: no PYTHONPATH, no conv-tail.
            self.assertEqual(command[0], FROZEN_ARGV[0])
            self.assertEqual(kwargs["env"]["CUDA_VISIBLE_DEVICES"], "")
            self.assertFalse({"PYTHONPATH", "INKLING_CONV_TAIL"} & set(kwargs["env"]))
            return result

        self.assertTrue(proof()["untouched"])
        digest = arm_runtime.overlay()["sha256"]
        cases = {"PYTHONPATH in the process": {"environment": {"PYTHONPATH": "/models/overlays/x"}},
                 "PYTHONPATH on the unit": {"unit": [*unit_env, "PYTHONPATH=/models/overlays/x"]},
                 "a fix line in the frozen launch log": {"log": fix_lines(digest)},
                 "the fix is importable": {"found": imports | {"fix_module_found": True}},
                 "the plugin is registered": {"found": imports | {"general_plugins": ["lmark_conv_tail_fix"]}},
                 "the layer config is wrapped": {"found": imports | {"dflash_layer_config_wrapped": True}},
                 "another manager": {"found": imports | {"manager_bases": ["ConvTailBoundaryManager"]}}}
        for label, change in cases.items():
            with self.subTest(case=label):
                self.assertFalse(proof(**change)["untouched"])

    def test_worker_environment_is_read_from_each_compute_process_of_the_unit(self):
        proc = Path(self.temporary.name) / "proc"
        for pid, value, group in (("21", b"1", "d-probe"), ("22", b"1", "d-probe")):
            (proc / pid).mkdir(parents=True)
            (proc / pid / "cgroup").write_text(f"0::/system.slice/{group}.service\n")
            (proc / pid / "environ").write_bytes(b"PATH=/bin\0INKLING_CONV_TAIL=" + value + b"\0KV_BYTES=5\0")

        def shell(*argv):
            return "/system.slice/d-probe.service" if argv[0] == "systemctl" else "22\n21\n21"

        for pid in ("21", "22"):
            (proc / pid / "comm").write_text("VLLM::Worker_TP\n")
        expected = {"INKLING_CONV_TAIL": "1"}
        with patch.object(runtime, "shell", side_effect=shell):
            rows = arm_runtime.worker_environment("d-probe", expected, proc)
            self.assertEqual(rows["21"], {"process": "VLLM::Worker_TP", "environ_bytes": 41,
                                          "zeroed_prefix_bytes": 0,
                                          "visible_names": ["INKLING_CONV_TAIL", "KV_BYTES", "PATH"],
                                          "variables": {"INKLING_CONV_TAIL": "1"}})
            self.assertEqual(list(rows), ["21", "22"])
            self.assertTrue(arm_runtime.workers_agree(rows, expected))
            # As vLLM leaves a worker: the inherited block zeroed, only later additions visible.
            (proc / "22" / "environ").write_bytes(b"\0" * 30 + b"OMP_NUM_THREADS=1\0")
            rows = arm_runtime.worker_environment("d-probe", expected, proc)
            self.assertEqual((rows["22"]["zeroed_prefix_bytes"], rows["22"]["visible_names"],
                              rows["22"]["variables"]), (30, ["OMP_NUM_THREADS"], {"INKLING_CONV_TAIL": None}))
            self.assertTrue(arm_runtime.workers_agree(rows, expected))
            # A readable block without the variable, or another value, is a contradiction.
            (proc / "22" / "environ").write_bytes(b"PATH=/bin\0")
            self.assertFalse(arm_runtime.workers_agree(
                arm_runtime.worker_environment("d-probe", expected, proc), expected))
            (proc / "22" / "environ").write_bytes(b"\0" * 30 + b"INKLING_CONV_TAIL=0\0")
            self.assertFalse(arm_runtime.workers_agree(
                arm_runtime.worker_environment("d-probe", expected, proc), expected))
            self.assertFalse(arm_runtime.workers_agree({}, expected))
            (proc / "22" / "cgroup").write_text("0::/system.slice/serve-agent.service\n")
            with self.assertRaisesRegex(ValueError, "22 does not belong to d-probe"):
                arm_runtime.worker_environment("d-probe", ("INKLING_CONV_TAIL",), proc)

    def test_a_route_launch_needs_both_units_stopped(self):
        arm = arm_runtime.load_arm("dspark-fit-b")
        for live in ("serve-agent", "lmark-dspark"):
            with self.subTest(live=live):
                def run(command, **_):
                    return unittest.mock.Mock(returncode=0 if command[-1] == live else 3)

                with (patch.object(arm_runtime.subprocess, "run", side_effect=run),
                      patch.object(arm_runtime, "start") as start):
                    with self.assertRaisesRegex(ValueError, f"{live} is active"):
                        arm_runtime.launch(arm, {})
                    start.assert_not_called()

    def test_arm_stack_keeps_the_gate1_patches_and_launch_files(self):
        patches = [{"path": "vllm/x.py", "sha256": "a", "original_sha256": "b"}]
        sha = {path: arm_runtime.SCRIPT_SHA for path in
               (runtime.SCRIPT, "/models/run/env.sh", "/models/run/try-serve.sh")}
        manifest = {"builds": {"candidate": {
            "patches": patches, "launch_sha256": sha, "unit_launch": runtime.SCRIPT,
            "model": self.models["data"][0], "process_argv": FROZEN_ARGV}}}
        state = self.snapshot()
        with patch.object(arm_runtime, "snapshot", side_effect=lambda arm: dict(state)):
            with patch.object(arm_runtime, "patches", return_value=patches):
                self.assertEqual(arm_runtime.arm_stack(manifest, self.arm)["patches"], patches)
            with patch.object(arm_runtime, "patches", return_value=[]):
                with self.assertRaisesRegex(ValueError, "patches"):
                    arm_runtime.arm_stack(manifest, self.arm)
            manifest["builds"]["candidate"]["process_argv"] = FROZEN_ARGV[:-1]
            with patch.object(arm_runtime, "patches", return_value=patches):
                with self.assertRaisesRegex(ValueError, "frozen argv"):
                    arm_runtime.arm_stack(manifest, self.arm)


if __name__ == "__main__":
    unittest.main()
