import importlib.util
import io
import pathlib
import unittest
from unittest import mock

SCRIPT = pathlib.Path(__file__).resolve().parent / "bugfix_property_inventory.py"
SPEC = importlib.util.spec_from_file_location("bugfix_property_inventory", SCRIPT)
inventory = importlib.util.module_from_spec(SPEC)
assert SPEC and SPEC.loader
SPEC.loader.exec_module(inventory)


class BugfixPropertyInventoryTest(unittest.TestCase):
    def test_fix_subject_requires_a_fix_signal(self):
        self.assertTrue(inventory.is_fix_subject("fix(runtime): reject workspace symlink escapes"))
        self.assertTrue(inventory.is_fix_subject("Fix model capability cache status loading"))
        self.assertFalse(inventory.is_fix_subject("feat(runtime): prefix fixture output"))
        self.assertFalse(inventory.is_fix_subject("refactor: simplify prefix handling"))

    def test_test_file_recognizes_each_repo_test_shape(self):
        for path in [
            "internal/runtime/example_test.go",
            "web/src/App.test.tsx",
            "web/src/index-css.test.ts",
            "scripts/example_test.py",
            "web/e2e/runtime.spec.ts",
        ]:
            with self.subTest(path=path):
                self.assertTrue(inventory.is_test_file(path))
        self.assertFalse(inventory.is_test_file("internal/runtime/runtime.go"))

    def test_change_kind_separates_behavior_from_repository_maintenance(self):
        cases = [
            (("internal/fgs/scan.go",), "behavioral-code"),
            (("cmd/pentest-provider-bridge/main.go",), "behavioral-code"),
            (("web/src/pages/FindingsPage.tsx",), "behavioral-code"),
            (("scripts/run-juice-shop-live.py",), "automation"),
            (("web/package.json", "web/package-lock.json"), "dependency"),
            (("README.zh-CN.md",), "documentation"),
            (("internal/daemon/webfs/dist/index.html",), "generated-artifact"),
            ((".gitignore",), "repository-maintenance"),
        ]
        for files, want in cases:
            with self.subTest(files=files):
                self.assertEqual(inventory.change_kind(files), want)

    def test_invariant_classes_cover_the_behavioral_gap_clusters(self):
        cases = [
            ("fix(fgs): 记录 mailbox discovery 水位", ("internal/fgs/scan.go",), "mailbox-scan"),
            ("fix(session): require continuation authority for provider events", ("internal/session/provider_event.go",), "continuation-authority"),
            ("fix(runtime): redact secrets and bootstrap sandbox access", ("internal/runtime/runtime.go",), "secret-redaction"),
            ("fix(daemon): reject foreign Origin to block DNS-rebinding RCE", ("internal/daemon/server_auth.go",), "origin-trust"),
            ("fix(runtime): reject workspace symlink escapes", ("internal/runner/runner.go",), "workspace-containment"),
            ("fix(blackboard): report snapshot rollback failures", ("internal/blackboardv2/continuity.go",), "snapshot-transaction"),
            ("fix(runtime): return codex sqlite discovery errors", ("internal/runtime/codex_session.go",), "runtime-discovery"),
            ("fix(provider-bridge): wait without closing pipe readers", ("cmd/pentest-provider-bridge/main.go",), "provider-process-lifecycle"),
            ("fix(web): keep steer request id generation pure", ("web/src/pages/TaskDetailPage.tsx",), "ui-state"),
        ]
        for subject, files, want in cases:
            with self.subTest(subject=subject):
                self.assertEqual(inventory.invariant_class(subject, files, "behavioral-code"), want)

    def test_nonbehavioral_changes_do_not_claim_a_behavioral_invariant(self):
        self.assertEqual(
            inventory.invariant_class("fix(docs): correct spelling", ("AGENTS.md",), "documentation"),
            "not-behavioral",
        )

    def test_tsv_output_marks_the_inventory_as_generated(self):
        output = io.StringIO()
        inventory.write_tsv([], output)
        lines = output.getvalue().splitlines()
        self.assertIn("Code generated", lines[0])
        self.assertIn("Do not edit", lines[0])
        self.assertEqual(lines[1], "commit\tdate\tcoverage\tchange_kind\theuristic_class\tsubject\tfiles")

    def test_file_listing_does_not_depend_on_git_rename_configuration(self):
        with mock.patch.object(inventory, "git_lines") as git_lines:
            git_lines.side_effect = [
                ["abcdef\x012026-01-01\x01fix: rename a file"],
                ["old.py", "new.py"],
            ]
            commits = inventory.iter_fix_commits("main")
        self.assertEqual(commits[0].files, ("old.py", "new.py"))
        self.assertIn("--find-renames=50%", git_lines.call_args_list[1].args)


if __name__ == "__main__":
    unittest.main()
