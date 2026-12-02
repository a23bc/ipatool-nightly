from pathlib import Path
import sys
import tempfile
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "scripts"))
from apply_gui_session import apply
from check_updates import recipe_digest


class GUISessionTests(unittest.TestCase):
    def test_upstream_drift_fails_before_writing(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            (root / "cmd").mkdir()
            target = root / "cmd/common.go"
            target.write_text("upstream changed")
            with self.assertRaisesRegex(ValueError, "integration point changed"):
                apply(root)
            self.assertEqual(target.read_text(), "upstream changed")
            self.assertFalse((root / "internal").exists())

    def test_encryption_patch_changes_trigger_a_new_nightly(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            (root / ".github/workflows").mkdir(parents=True)
            (root / ".github/workflows/nightly.yml").write_text("workflow")
            (root / "patches/gui-session").mkdir(parents=True)
            target = root / "patches/gui-session/store.go"
            target.write_text("version one")
            before = recipe_digest(root)
            target.write_text("version two")
            self.assertNotEqual(recipe_digest(root), before)
