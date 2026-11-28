"""`lmark validate`: each of the six checks passes on a good run dir and fails on the fault it exists for."""
import copy
import json
import tempfile
import unittest
from pathlib import Path

from helpers import base_record, finish, write_run
from lmark_core import validate

try:
    import jsonschema  # noqa: F401
    HAVE_JSONSCHEMA = True
except ImportError:
    HAVE_JSONSCHEMA = False


def results(d):
    return {n: (ok, probs) for n, _, ok, probs in validate.validate(d)}


class ValidateTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.root = Path(self.tmp.name)

    def tearDown(self):
        self.tmp.cleanup()

    def run_dir(self, rec, name="r", artifacts=None):
        return write_run(self.root / name, rec, artifacts)

    def test_good_record_passes_all_six(self):
        r = results(self.run_dir(finish(base_record())))
        expect = {1: HAVE_JSONSCHEMA, 2: True, 3: True, 4: True, 5: True, 6: True}
        self.assertEqual({n: ok for n, (ok, _) in r.items()}, expect, r)

    @unittest.skipUnless(HAVE_JSONSCHEMA, "jsonschema not installed")
    def test_1_schema_rejects_unknown_fields_and_bad_types(self):
        rec = finish(base_record())
        rec["usage"]["surprise"] = 1
        self.assertFalse(results(self.run_dir(rec, "a"))[1][0])
        rec = finish(base_record())
        rec["times"]["end_state"] = "finished"
        self.assertFalse(results(self.run_dir(rec, "b"))[1][0])
        rec = finish(base_record())
        del rec["telemetry"]["energy"]  # every key must be present, even when null
        self.assertFalse(results(self.run_dir(rec, "c"))[1][0])

    def test_2_manifest_catches_a_changed_artifact(self):
        d = self.run_dir(finish(base_record()))
        (d / "artifacts/a.txt").write_bytes(b"jello")
        ok, probs = results(d)[2]
        self.assertFalse(ok)
        self.assertIn("sha256 mismatch artifacts/a.txt", probs)

    def test_2_manifest_catches_a_missing_artifact_and_a_changed_manifest(self):
        d = self.run_dir(finish(base_record()))
        (d / "artifacts/a.txt").unlink()
        self.assertFalse(results(d)[2][0])
        d = self.run_dir(finish(base_record()), "m2")
        (d / "manifest.json").write_text(json.dumps({"run": "00-smoke/null/1", "files": []}))
        self.assertIn("manifest_sha256 does not match manifest.json", results(d)[2][1])

    def test_3_keys_catch_an_edited_field(self):
        rec = finish(base_record())
        rec["harness"]["thinking"] = "high"  # edited after the keys were computed
        rec["missing"] = [m for m in rec["missing"] if m["field"] != "harness.thinking"]
        ok, probs = results(self.run_dir(rec))[3]
        self.assertFalse(ok)
        self.assertTrue(any(p.startswith("system_key") for p in probs))

    def test_4_null_rule(self):
        rec = finish(base_record())
        rec["missing"] = [m for m in rec["missing"] if m["field"] != "usage.output"]
        ok, probs = results(self.run_dir(rec, "a"))[4]
        self.assertFalse(ok)
        self.assertIn("null without a missing entry: usage.output", probs)

    def test_4_parent_entry_covers_children(self):
        rec = finish(base_record())
        rec["missing"] = [m for m in rec["missing"] if not m["field"].startswith("telemetry")]
        rec["missing"].append({"field": "telemetry", "reason": "telemetry module not installed"})
        self.assertTrue(results(self.run_dir(rec))[4][0])

    def test_4_array_elements_use_dot_index_paths(self):
        rec = base_record()
        rec["served_by"] = [{"model": "m", "requests": None, "source": "s"}]
        rec = finish(rec)
        self.assertIn("served_by.0.requests", {m["field"] for m in rec["missing"]})
        self.assertTrue(results(self.run_dir(rec))[4][0])

    def test_5_bubblewrap_must_be_unofficial_and_labelled(self):
        rec = base_record()
        rec["environment"]["label"] = "jailed"
        self.assertFalse(results(self.run_dir(finish(rec), "a"))[5][0])
        rec = base_record()
        rec["run"]["official"] = True
        self.assertFalse(results(self.run_dir(finish(rec), "b"))[5][0])

    def test_6_official_needs_match_and_sandbox(self):
        rec = base_record()
        rec["environment"].update(isolation="sandbox", official=True, label="official")
        rec["run"]["official"] = True
        rec["prompt"]["match"] = False
        ok, probs = results(self.run_dir(finish(rec), "a"))[6]
        self.assertFalse(ok)
        self.assertIn("official run without prompt.match true", probs)
        rec = copy.deepcopy(rec)
        rec["prompt"]["match"] = True
        self.assertTrue(results(self.run_dir(finish(rec), "b"))[6][0])
        rec["environment"]["isolation"] = "none"
        self.assertFalse(results(self.run_dir(finish(rec), "c"))[6][0])

    def test_unreadable_record(self):
        d = self.root / "empty"
        d.mkdir()
        r = validate.validate(d)
        self.assertEqual(len(r), 1)
        self.assertFalse(r[0][2])


if __name__ == "__main__":
    unittest.main()
