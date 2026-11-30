import importlib.util
from pathlib import Path, PurePosixPath
import sys
import unittest
import unittest.mock

HERE = Path(__file__).resolve().parent.parent
spec = importlib.util.spec_from_file_location("window_d", HERE / "window-d.py")
window_d = importlib.util.module_from_spec(spec)
spec.loader.exec_module(window_d)


def scripts(stages):
    """Each stage's in-container program and arguments, without the incus and interpreter prefix."""
    rows = []
    for name, command in stages:
        tail = command[len(window_d.WRAPPER):] if command[:len(window_d.WRAPPER)] == window_d.WRAPPER else command
        rows.append((name, tail))
    return rows


class Stages(unittest.TestCase):
    def test_probe_window_runs_each_probe_once_and_ends_on_the_frozen_launch(self):
        directory = PurePosixPath("/models/results/d-probe.AbC123")
        names = window_d.probe_names()
        self.assertEqual(names, ["async-on", "dspark", "chunk-1280", "chunk-2048", "kv-offload",
                                 "allreduce-pcie-ipc", "dspark-8448", "frozen"])
        stages = scripts(window_d.probe_stages(directory, names))
        self.assertEqual([name for name, _ in stages], names)
        for name, tail in stages:
            self.assertEqual(tail, (f"{directory}/equivalence/probe.py", "--plan", "probe-window", name,
                                    str(directory)))

    def test_diagnostic_window_runs_both_launches_then_restores(self):
        directory = PurePosixPath("/models/results/d-diag.AbC123")
        plan = window_d.PLANS["diag"]
        names = window_d.probe_names(plan)
        self.assertEqual(names, ["nospec-8448", "dspark-8448", "frozen"])
        for name, tail in scripts(window_d.probe_stages(directory, names, plan)):
            self.assertEqual(tail, (f"{directory}/equivalence/probe.py", "--plan", "dspark-diag-window", name,
                                    str(directory)))
        self.assertEqual(window_d.check_directory("diag", directory), directory)
        with self.assertRaises(ValueError):
            window_d.check_directory("diag", PurePosixPath("/models/results/d-probe.AbC123"))

    def test_fit_window_probes_route_a_then_b_then_restores(self):
        directory = PurePosixPath("/models/results/d-fit.AbC123")
        plan = window_d.PLANS["fit"]
        names = window_d.probe_names(plan)
        self.assertEqual(names, ["a-seqs4", "a-seqs2", "a-seqs1", "b", "frozen"])
        for name, tail in scripts(window_d.probe_stages(directory, names, plan)):
            self.assertEqual(tail, (f"{directory}/equivalence/probe.py", "--plan", "dspark-fit-window", name,
                                    str(directory)))
        self.assertEqual(window_d.check_directory("fit", directory), directory)
        self.assertIn("DSpark new system row; greedy check failed (W56)", window_d.label("fit"))
        self.assertEqual(window_d.label("probe"), window_d.LABEL)

    def test_route_c_window_probes_largest_max_seqs_first_then_restores(self):
        directory = PurePosixPath("/models/results/d-fitc.AbC123")
        plan = window_d.PLANS["fitc"]
        names = window_d.probe_names(plan)
        self.assertEqual(names, ["c-seqs4", "c-seqs2", "c-seqs1", "frozen"])
        for name, tail in scripts(window_d.probe_stages(directory, names, plan)):
            self.assertEqual(tail, (f"{directory}/equivalence/probe.py", "--plan", "dspark-route-c-window", name,
                                    str(directory)))
        self.assertEqual(window_d.check_directory("fitc", directory), directory)
        # A route C window never runs in a directory staged for the A and B window, or the reverse.
        for mode, path in (("fitc", "/models/results/d-fit.AbC123"), ("fit", "/models/results/d-fitc.AbC123")):
            with self.assertRaises(ValueError):
                window_d.check_directory(mode, PurePosixPath(path))
        self.assertEqual(window_d.label("fitc"), f"{window_d.LABEL}; {window_d.DSPARK_LABEL}; rfc0059_route=C")

    def test_route_regate_runs_on_its_own_unit_without_the_greedy_check(self):
        for name, route in (("dspark-fit-a-seqs2", "A"), ("dspark-fit-b", "B"), ("dspark-fit-c-seqs2", "C")):
            with self.subTest(route=route):
                directory = PurePosixPath(f"/models/results/d-{name}.AbC123")
                arm = window_d.arm_file(name)
                stages = scripts(window_d.arm_stages(directory, arm))
                expected = ["arm-snapshot", "capacity", "gate3-seed", "gate3-candidate", "gate3-score",
                            "fixture-v2-seed", "fixture-v2-ready", "fixture-v2-nvfp4", "fixture-v2-score"]
                if route in "BC":
                    # The cheap check runs before the 40 slots. Route C takes route B's gate.
                    expected.insert(5, "prefix-cache")
                self.assertEqual([stage for stage, _ in stages], expected)
                by_name = dict(stages)
                tools = f"{directory}/equivalence"
                self.assertEqual(by_name["arm-snapshot"], (f"{tools}/arm_runtime.py", "snapshot", "--arm", name))
                self.assertEqual(by_name["capacity"],
                                 (f"{tools}/capacity.py", str(directory), "--log", "/models/logs/lmark-dspark.log"))
                if route in "BC":
                    self.assertEqual(by_name["prefix-cache"], (f"{tools}/prefix_cache.py", str(directory)))
                self.assertEqual(window_d.unit_of(arm), "lmark-dspark")
                seqs = "; MAX_SEQS=2" if route == "C" else ""
                self.assertTrue(window_d.label(name, arm).endswith(
                    f"DSpark new system row; greedy check failed (W56); rfc0059_route={route}{seqs}"))
                self.assertTrue(window_d.label(name, arm).startswith(window_d.LABEL))

    def test_the_fixed_launch_takes_its_fit_readings_first_and_carries_the_fix_digest(self):
        name = "dspark-fit-c-fix-seqs4"
        directory = PurePosixPath(f"/models/results/d-{name}.AbC123")
        arm = window_d.arm_file(name)
        digest = arm["overlay"]["sha256"]
        self.assertEqual(scripts(window_d.fit_stages(directory, arm)), [("fit-readings", (
            f"{directory}/equivalence/probe.py", "--plan", "dspark-route-c-fix-window", "--require-fit",
            "c-fix-seqs4", str(directory)))])
        # Then the same gate as route C, in the same order: gate/3 (a), the prefix-cache check, fixture-v2.
        old = window_d.arm_file("dspark-fit-c-seqs4")
        self.assertEqual([stage for stage, _ in window_d.arm_stages(directory, arm)],
                         [stage for stage, _ in window_d.arm_stages(directory, old)])
        self.assertEqual(window_d.fit_stages(directory, old), [])
        self.assertEqual(window_d.check_directory(name, directory), directory)
        self.assertTrue(window_d.label(name, arm).endswith(
            f"DSpark new system row; greedy check failed (W56); rfc0059_route=C; MAX_SEQS=4; "
            f"conv_tail_fix={digest}"))
        self.assertNotIn("conv_tail_fix", window_d.label("dspark-fit-c-seqs4", old))
        output = unittest.mock.Mock()
        with unittest.mock.patch("builtins.print", output):
            self.assertEqual(window_d.run(name, directory, "x", dry_run=True), 0)
        self.assertEqual([call.args[0] for call in output.call_args_list][:4],
                         ["ready", "fit-readings", "arm-launch", "arm-snapshot"])

    def test_arm_regate_follows_the_d_plan_order(self):
        directory = PurePosixPath("/models/results/d-prefill-chunk-1280.AbC123")
        stages = scripts(window_d.arm_stages(directory, window_d.arm_file("prefill-chunk-1280")))
        self.assertEqual([name for name, _ in stages],
                         ["arm-snapshot", "capacity", "gate3-seed", "gate3-candidate", "gate3-score",
                          "fixture-v2-seed", "fixture-v2-ready", "fixture-v2-nvfp4", "fixture-v2-score"])
        by_name = dict(stages)
        tools = f"{directory}/equivalence"
        self.assertEqual(by_name["arm-snapshot"],
                         (f"{tools}/arm_runtime.py", "snapshot", "--arm", "prefill-chunk-1280"))
        self.assertEqual(by_name["capacity"], (f"{tools}/capacity.py", str(directory)))
        self.assertEqual(by_name["gate3-candidate"],
                         (f"{tools}/gate.py", "--jail", "/models/results/w38-preflight.lhzNDQ/offline-root",
                          "candidate", f"{directory}/gate3"))
        source = "/models/results/w38-preflight.lhzNDQ/inkling-equivalence-1"
        self.assertEqual(by_name["gate3-score"],
                         (f"{tools}/gate3.py", source, "/models/results/w38-preflight.lhzNDQ/inkling-equivalence-2",
                          f"{directory}/gate3", "--arm-candidate", f"{directory}/gate3/candidate.json",
                          "--arm-snapshot", f"{directory}/arm-snapshot.json"))
        self.assertEqual(by_name["gate3-seed"][-2:], (source, f"{directory}/gate3"))
        for action in ("seed", "ready", "nvfp4", "score"):
            self.assertEqual(by_name[f"fixture-v2-{action}"],
                             (f"{tools}/fixture-v2/run.py", action, f"{directory}/fixture-v2",
                              window_d.W53_PREFLIGHT_SHA))

    def test_only_dspark_adds_the_greedy_token_match(self):
        for name in ("async-scheduling", "kv-offload-cpu", "allreduce-pcie-ipc", "prefill-chunk-1280"):
            self.assertNotIn("greedy-token-match", window_d.arm_file(name)["regate"])
        directory = PurePosixPath("/models/results/d-dspark.AbC123")
        stages = scripts(window_d.arm_stages(directory, window_d.arm_file("dspark")))
        self.assertEqual(stages[-1], ("greedy-speculative",
                                      (f"{directory}/equivalence/dspark_greedy.py", "speculative", str(directory))))

    def test_a_window_only_runs_in_the_directory_staged_for_it(self):
        ok = PurePosixPath("/models/results/d-probe.AbC123")
        self.assertEqual(window_d.check_directory("probe", ok), ok)
        for mode, path in (("probe", "/models/results/d-dspark.AbC123"), ("dspark", "/models/results/d-probe.AbC123"),
                           ("probe", "/models/results/w38-preflight.lhzNDQ"), ("probe", "/tmp/d-probe.x"),
                           ("probe", "/models/results/d-probe.x/sub")):
            with self.assertRaises(ValueError):
                window_d.check_directory(mode, PurePosixPath(path))
        with self.assertRaises(FileNotFoundError):
            window_d.arm_file("no-such-arm")

    def test_the_series_directory_is_staged_but_never_run_as_a_window(self):
        import series_engine
        directory = PurePosixPath("/models/results/d-series-d59.AbC123")
        self.assertEqual(window_d.check_directory(window_d.SERIES, directory), directory)
        self.assertTrue(directory.name.startswith(series_engine.PREFIX))
        self.assertNotIn(window_d.SERIES, window_d.PLANS)
        with unittest.mock.patch.object(sys, "argv", ["window-d.py", "series-d59", str(directory), "--go-ahead", "x"]):
            with self.assertRaises(SystemExit):
                window_d.main()

    def test_the_series_script_reaches_the_workbench_only_through_these_commands(self):
        directory = PurePosixPath("/models/results/d-series-d59.AbC123")
        route = "dspark-fit-c-fix-seqs4"
        tools = f"{directory}/equivalence/series_engine.py"
        cases = {("enter",): (tools, "enter", str(directory)),
                 ("start", route): (tools, "start", str(directory), "--arm", route),
                 ("verify", route, "before-1"): (tools, "verify", str(directory), "--arm", route, "--tag", "before-1"),
                 ("restore",): (tools, "restore", str(directory))}
        for arguments, expected in cases.items():
            command = window_d.series_command(directory, *arguments)
            self.assertEqual((command[:len(window_d.WRAPPER)], command[len(window_d.WRAPPER):]),
                             (window_d.WRAPPER, expected))
        refused = (("start",), ("verify", route), ("enter", route), ("stop",), ("start", "prefill-chunk-1280"),
                   ("restore", route, "x"))
        for arguments in refused:
            with self.subTest(arguments=arguments), self.assertRaises((ValueError, TypeError)):
                window_d.series_command(directory, *arguments)
        with self.assertRaises(ValueError):
            window_d.series_command(PurePosixPath("/models/results/d-fitc.AbC123"), "enter")

    def test_series_labels_carry_the_route_max_seqs_and_the_fix_digest_in_runner_form(self):
        labels = window_d.series_labels("dspark-fit-c-fix-seqs4")
        digest = window_d.arm_file("dspark-fit-c-fix-seqs4")["overlay"]["sha256"]
        self.assertEqual(labels, {"rfc0058_d": window_d.LABEL, "rfc0059": window_d.DSPARK_LABEL,
                                  "rfc0059_route": "C", "max_seqs": "4", "conv_tail_fix": digest})
        # The pinned runner's schema: label keys are lowercase (so MAX_SEQS travels as max_seqs).
        for key in labels:
            self.assertRegex(key, r"^[a-z0-9_.-]+$")
        self.assertEqual(window_d.series_labels("dspark-fit-b"), {
            "rfc0058_d": window_d.LABEL, "rfc0059": window_d.DSPARK_LABEL, "rfc0059_route": "B"})

    def test_label_is_the_mandatory_d_sentence(self):
        self.assertEqual(window_d.LABEL, "NVFP4 + SM89 patches; RFC-0058 A failed under gate/3, coding 3/4; "
                                         "D cleared via Patch 5 op-test + fixture-v2")


if __name__ == "__main__":
    unittest.main()
