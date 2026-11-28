"""system_key, config_key, time_key and task_version: what each key moves with and what it ignores."""
import copy
import unittest

from helpers import base_record
from lmark_core import keys
from lmark_core.jcs import sha256_key


def rec():
    r = base_record()
    r["run"]["model"] = "thinkingmachines/Inkling-2-Mini"
    r["harness"].update(name="omp", version="19.2.1", thinking="medium", argv=["omp", "--offline", "<prompt>"],
                        profile_files=[{"path": "agent.db", "sha256": "a" * 64, "bytes": 1}],
                        profile_sha256="b" * 64)
    r["serving"].update(engine="vllm", max_model_len=262144, max_num_batched_tokens=1024, async_scheduling=False,
                        prefix_caching=True, kv_dtype="bf16")
    r["hosts"]["build"].update(cpu="cpu-a", cpu_threads=24)
    r["environment"].update(toolchain_digest="sha256:" + "2" * 64)
    r["prompt"]["delivery"] = "initial-message"
    r["times"]["watchdog"] = {"stall_window_s": 1800, "fired": False, "fired_at": None, "longest_gap_s": 1.0,
                              "progress_sources": ["session.jsonl"]}
    return r


def changed(mutate):
    a = rec()
    b = copy.deepcopy(a)
    mutate(b)
    return [x != y for x, y in zip(keys.compute_keys(a), keys.compute_keys(b))]  # [system, config, time]


class KeyTests(unittest.TestCase):
    def test_format_and_determinism(self):
        k1, k2 = keys.compute_keys(rec()), keys.compute_keys(rec())
        self.assertEqual(k1, k2)
        for k in k1:
            self.assertRegex(k, r"^sha256:[0-9a-f]{64}$")

    def test_model_moves_system_key_only_when_roles_stay(self):
        self.assertEqual(changed(lambda r: r["run"].update(model="other/model")), [True, False, False])

    def test_thinking_moves_system_config_time(self):
        self.assertEqual(changed(lambda r: r["harness"].update(thinking="high")), [True, True, True])

    def test_run_specific_harness_fields_leave_system_key(self):
        self.assertEqual(changed(lambda r: r["harness"].update(argv=["omp", "x"])), [False, True, True])
        self.assertEqual(changed(lambda r: r["harness"].update(profile_files=[])), [False, False, False])

    def test_output_identical_serving_fields_leave_system_key(self):
        for f, v in (("max_num_batched_tokens", 2048), ("async_scheduling", True), ("prefix_caching", False)):
            with self.subTest(field=f):
                self.assertEqual(changed(lambda r: r["serving"].update({f: v})), [False, True, True])

    def test_output_changing_serving_field_moves_system_key(self):
        self.assertEqual(changed(lambda r: r["serving"].update(kv_dtype="fp8")), [True, True, True])

    def test_hosts_and_environment_move_only_time_key(self):
        self.assertEqual(changed(lambda r: r["hosts"]["build"].update(cpu_threads=8)), [False, False, True])
        self.assertEqual(changed(lambda r: r["environment"].update(toolchain_digest="sha256:" + "3" * 64)),
                         [False, False, True])
        self.assertEqual(changed(lambda r: r["environment"].update(limits={"cpu": 4, "memory": None, "disk": None,
                                                                           "processes": None})),
                         [False, False, True])

    def test_protocol_moves_only_time_key(self):
        self.assertEqual(changed(lambda r: r["prompt"].update(delivery="hc-send-notes-off")), [False, False, True])
        self.assertEqual(changed(lambda r: r["times"]["watchdog"].update(stall_window_s=60)), [False, False, True])

    def test_measured_outcomes_move_no_key(self):
        def m(r):
            r["times"].update(wall_s=12.5, end_state="done")
            r["usage"].update(output=999)
            r["run"].update(n=7, uid="abc", recorded_at="2026-11-28T00:00:00.000Z")
            r["environment"]["mounts"] = [{"kind": "rw", "source": "/elsewhere", "target": "/work"}]
        self.assertEqual(changed(m), [False, False, False])

    def test_task_version_moves_only_time_key(self):
        self.assertEqual(changed(lambda r: r["versions"].update(task_version="sha256:" + "9" * 64)),
                         [False, False, True])

    def test_task_version_inputs(self):
        m = {"prompt_sha256": "p", "starter_tree_sha256": "s", "environment": {"node": "22"},
             "hidden_set_sha256": "h", "id": "01-viewer"}
        v = keys.task_version(m)
        self.assertEqual(v, sha256_key({"prompt_sha256": "p", "starter_tree_sha256": "s",
                                        "environment": {"node": "22"}}))
        self.assertEqual(v, keys.task_version({**m, "hidden_set_sha256": "other"}))
        self.assertNotEqual(v, keys.task_version({**m, "prompt_sha256": "q"}))


if __name__ == "__main__":
    unittest.main()
