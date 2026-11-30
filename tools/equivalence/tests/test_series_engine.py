import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import arm_runtime
import runtime
import series_engine

IDLE = {"running": 0.0, "waiting": 0.0}


def frozen(invocation="frozen-1", queue=None, **change):
    return {"invocation": invocation, "model": {"id": runtime.MODEL, "root": "/models/nvfp4",
                                                "max_model_len": 262144},
            "unit_environment": dict(runtime.ENGINE_ENV), "unit_launch": runtime.SCRIPT,
            "process_argv": arm_runtime.launch_argv(arm_runtime.FROZEN_ENV), "launch_sha256": {"a": "b"},
            "kv_capacity": "277,692 tokens, Maximum concurrency for 262,144 tokens per request: 1.06x",
            "effective_config_sha256": "f3c7", "patches": [{"path": "x.py", "sha256": "1"}],
            "queue": queue or dict(IDLE)} | change


def route(arm, invocation="route-1", queue=None, **change):
    env = arm_runtime.merged(arm["env"])
    return {"arm": arm["arm"], "unit": arm["unit"], "invocation": invocation, "booted": True,
            "process_argv": arm_runtime.launch_argv(env), "unit_environment": env,
            "effective_config_sha256": "0af8", "patches": [{"path": "x.py", "sha256": "1"}],
            "kv_capacity": "262,989 tokens, Maximum concurrency for 262,144 tokens per request: 1.00x",
            "launch_sha256": {"a": "b"}, "arm_file_sha256": arm["arm_file_sha256"],
            "queue": queue or dict(IDLE)} | change


class SeriesEngine(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.directory = Path(self.temporary.name)
        self.arm = series_engine.series_arm("dspark-fit-c-seqs4")
        self.events = []
        self.proof = {"untouched": True, "fix_lines_in_the_launch_log": 0}

    def read(self, name):
        return json.loads((self.directory / f"{name}.json").read_text())

    def test_the_route_launch_runs_as_the_unit_the_runner_reads(self):
        self.assertEqual((self.arm["unit"], arm_runtime.unit_of(self.arm), arm_runtime.log_of(self.arm)),
                         ("serve-agent", runtime.UNIT, runtime.LOG))
        self.assertEqual(self.arm["env"], {"SPEC": "1", "INKLING_CONV_TAIL": "1", "MAX_SEQS": "4",
                                           "KV_BYTES": "5140000000"})
        # The launch file itself still declares its own unit: only the series runs it as serve-agent.
        self.assertEqual(arm_runtime.load_arm("dspark-fit-c-seqs4")["unit"], "lmark-dspark")
        with self.assertRaisesRegex(ValueError, "not an RFC-0059 route launch"):
            series_engine.series_arm("prefill-chunk-1280")

    def start(self, live=None, launched=None):
        series_engine.save(self.directory, "series-entry", {"stack": frozen()})
        with (patch.object(arm_runtime, "frozen_manifest", return_value={}),
              patch.object(arm_runtime, "frozen_stack", return_value=live or frozen()),
              patch.object(arm_runtime, "stop", side_effect=lambda unit: self.events.append(("stop", unit))),
              patch.object(arm_runtime, "launch", side_effect=lambda arm, _: self.events.append(
                  ("launch", arm["unit"], arm["arm"])) or (launched or route(arm)))):
            return series_engine.start(self.directory, self.arm)

    def test_start_replaces_only_the_idle_frozen_launch_it_entered_on(self):
        state = self.start()
        self.assertEqual(self.events, [("stop", "serve-agent"), ("launch", "serve-agent", "dspark-fit-c-seqs4")])
        self.assertEqual((state["invocation"], self.read("series-launch")["stack"]["invocation"]),
                         ("route-1", "route-1"))
        for label, live in (("restarted since entry", frozen("frozen-2")),
                            ("busy", frozen(queue={"running": 1.0, "waiting": 0.0}))):
            with self.subTest(case=label):
                self.temporary.cleanup()
                self.temporary = tempfile.TemporaryDirectory()
                self.directory = Path(self.temporary.name)
                self.events = []
                with self.assertRaisesRegex(ValueError, "not the idle frozen launch"):
                    self.start(live=live)
                self.assertEqual(self.events, [])

    def test_a_launch_that_does_not_boot_is_recorded(self):
        state = self.start(launched={"arm": "dspark-fit-c-seqs4", "booted": False, "outcome": "failed"})
        self.assertFalse(state["booted"])
        self.assertFalse(self.read("series-launch")["stack"]["booted"])

    def verify(self, state, tag="before-1"):
        with (patch.object(arm_runtime, "frozen_manifest", return_value={}),
              patch.object(arm_runtime, "arm_stack", return_value=state)):
            return series_engine.verify(self.directory, self.arm, tag)

    def test_every_run_boundary_checks_invocation_and_argv_and_records_the_queue(self):
        self.start()
        record = self.verify(route(self.arm))
        self.assertEqual((record["ok"], record["changed"], record["invocation"]), (True, [], "route-1"))
        self.assertEqual(self.read("verify-before-1")["process_argv"][-2], "--speculative-config")
        with self.assertRaisesRegex(ValueError, r"not the series launch any more: \['invocation'\]"):
            self.verify(route(self.arm, "route-2"), "after-1")
        self.assertEqual(self.read("verify-after-1")["ok"], False)
        other = route(arm_runtime.load_arm("dspark-fit-c-seqs2"))
        with self.assertRaisesRegex(ValueError, "process_argv"):
            self.verify(other | {"invocation": "route-1"}, "before-2")
        # The owner's terminals share the launch during the series: a busy queue is recorded, not a failure.
        busy = self.verify(route(self.arm, queue={"running": 0.0, "waiting": 1.0}), "after-2")
        self.assertEqual((busy["ok"], busy["queue_idle"], record["queue_idle"]), (True, False, True))
        # A tag is used once: a verification never overwrites another.
        with self.assertRaises(FileExistsError):
            self.verify(route(self.arm))
        with self.assertRaisesRegex(ValueError, "invalid tag"):
            self.verify(route(self.arm), "../x")

    def restore(self, live, restored=None, is_active=True):
        states = iter([live] if restored is None else [live, restored])

        def stack(_):
            state = next(states)
            if isinstance(state, Exception):
                raise state
            return state

        with (patch.object(arm_runtime, "frozen_manifest", return_value={}),
              patch.object(arm_runtime, "frozen_stack", side_effect=stack),
              patch.object(series_engine, "active", return_value=is_active),
              patch.object(arm_runtime, "frozen_proof", side_effect=lambda: dict(self.proof)),
              patch.object(arm_runtime, "stop", side_effect=lambda unit: self.events.append(("stop", unit))),
              patch.object(runtime, "restore", side_effect=lambda: self.events.append(("restore",)))):
            return series_engine.restore(self.directory)

    def test_a_fixed_launch_is_held_to_the_fix_digest_at_every_run_boundary(self):
        self.arm = series_engine.series_arm("dspark-fit-c-fix-seqs4")
        fix = self.arm["overlay"]
        self.assertEqual((self.arm["unit"], self.arm["env"]["PYTHONPATH"], self.arm["env"]["KV_BYTES"]),
                         ("serve-agent", fix["pythonpath"], "5250000000"))
        proof = {"sha256": fix["sha256"], "installed_files": fix["files"], "proves_fix_loaded": True}
        launched = route(self.arm, overlay=fix, conv_tail_fix=proof)
        self.start(launched=launched)
        record = self.verify(launched)
        self.assertEqual((record["ok"], record["conv_tail_fix_sha256"], record["conv_tail_fix_files"]),
                         (True, fix["sha256"], fix["files"]))
        self.assertEqual(self.read("verify-before-1")["conv_tail_fix_sha256"], fix["sha256"])
        changed = proof | {"installed_files": fix["files"] | {"lmark_conv_tail_fix.py": "0" * 64}}
        with self.assertRaisesRegex(ValueError, r"not the series launch any more: \['conv_tail_fix'\]"):
            self.verify(route(self.arm, overlay=fix, conv_tail_fix=changed), "after-1")
        with self.assertRaisesRegex(ValueError, "conv_tail_fix_sha256"):
            self.verify(route(self.arm, overlay=fix), "before-2")

    def test_restore_stops_the_route_launch_and_holds_the_frozen_launch_to_the_entry(self):
        self.start()
        self.events = []
        record = self.restore(ValueError("serve-agent launch differs from the authorized launch"), frozen("frozen-2"))
        self.assertEqual(self.events, [("stop", "serve-agent"), ("restore",)])
        self.assertEqual((record["ok"], record["restarted"], record["stack"]["invocation"],
                          record["entry_invocation"]), (True, True, "frozen-2", "frozen-1"))
        # Called again, for example by the exit trap: the frozen launch is live, nothing is restarted.
        self.events = []
        again = self.restore(frozen("frozen-2"))
        self.assertEqual((self.events, again["restarted"], again["ok"]), ([], False, True))
        self.assertTrue((self.directory / "series-restore-again.json").exists())
        # serve-agent down (the route launch did not boot): start the frozen launch without a stop.
        self.events = []
        self.restore(frozen("frozen-3"), is_active=False)
        self.assertEqual(self.events, [("restore",)])
        self.events = []
        with self.assertRaisesRegex(ValueError, r"differs from the entry baseline: \['kv_capacity'\]"):
            self.restore(frozen("frozen-4", kv_capacity="other"))
        # The restored launch must also be unable to load the fix.
        self.assertTrue(again["frozen_proof"]["untouched"])
        self.proof = {"untouched": False, "fix_lines_in_the_launch_log": 5}
        with self.assertRaisesRegex(ValueError, r"differs from the entry baseline: \['frozen_proof'\]"):
            self.restore(frozen("frozen-2"))

    def test_the_tool_only_runs_in_the_series_directory(self):
        for path in ("/models/results/d-fitc.AbC123", "/tmp/d-series-d59.x", "/models/results/d-series-d59.x/sub"):
            with self.subTest(path=path), patch.object(series_engine.sys, "argv", ["series_engine.py", "enter", path]):
                with self.assertRaises(SystemExit):
                    series_engine.main()


if __name__ == "__main__":
    unittest.main()
