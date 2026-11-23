"""Host-oracle comparison contract; no fixture command or model is executed."""
import types
import unittest
from unittest.mock import patch

import check_fixture_packs as packs


class ContractComparisonTests(unittest.TestCase):
    def contracts(self, expected, stdout):
        task = {"gradeCommand": ["fixture"], "cases": [{"input": {}, "expected": value} for value in expected]}
        result = types.SimpleNamespace(returncode=0, stdout=stdout)
        with patch.object(packs, "run", return_value=result):
            return packs.contracts(None, task)

    def test_equal_json_values_pass_and_different_values_fail(self):
        self.assertTrue(self.contracts([True, 1, {"a": [1.0, None, "x"]}], '[true, 1.0, {"a": [1, null, "x"]}]'))
        self.assertFalse(self.contracts([1], "[2]"))
        self.assertFalse(self.contracts([1], "[1, 1]"))
        self.assertFalse(self.contracts([1], "not json"))

    def test_booleans_never_match_numbers_as_in_the_app_grader(self):
        # internal/app/harness_grader.go compares decoded JSON with
        # reflect.DeepEqual, where true/false are never 1/0.
        for expected, stdout in [([True], "[1]"), ([False], "[0]"), ([1], "[true]"), ([0.0], "[false]"),
                                 ([{"ok": True}], '[{"ok": 1}]'), ([[0, "x"]], '[[false, "x"]]')]:
            with self.subTest(expected=expected, stdout=stdout):
                self.assertFalse(self.contracts(expected, stdout))


if __name__ == "__main__":
    unittest.main()
