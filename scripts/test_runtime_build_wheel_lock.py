import importlib.util
from pathlib import Path
import tempfile
import unittest
import zipfile

spec = importlib.util.spec_from_file_location("runtime_builder_wheel_lock", Path(__file__).with_name("runtime-build.py"))
builder = importlib.util.module_from_spec(spec)
spec.loader.exec_module(builder)


class WheelLockTests(unittest.TestCase):
    def test_vendored_nested_dist_info_does_not_make_wheel_ambiguous(self):
        # Real wheels (for example setuptools >= 71) ship vendored packages
        # together with their own nested *.dist-info/METADATA files.
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            wheelhouse = root / "wheelhouse"
            wheelhouse.mkdir()
            wheel_path = wheelhouse / "outer-1.2.3-py3-none-any.whl"
            with zipfile.ZipFile(wheel_path, "w") as wheel:
                wheel.writestr("outer/__init__.py", "")
                wheel.writestr("outer/_vendor/inner-9.9.dist-info/METADATA", "Metadata-Version: 2.1\nName: inner\nVersion: 9.9\n")
                wheel.writestr("outer-1.2.3.dist-info/METADATA", "Metadata-Version: 2.1\nName: outer\nVersion: 1.2.3\n")
            lock = root / "requirements.lock"
            builder.wheel_lock(wheelhouse, lock)
            lines = lock.read_text().splitlines()
            self.assertEqual(lines[1:], ["outer==1.2.3 --hash=sha256:" + builder.sha(wheel_path)])

    def test_wheel_with_only_nested_metadata_is_still_rejected(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            wheelhouse = root / "wheelhouse"
            wheelhouse.mkdir()
            with zipfile.ZipFile(wheelhouse / "outer-1.2.3-py3-none-any.whl", "w") as wheel:
                wheel.writestr("outer/_vendor/inner-9.9.dist-info/METADATA", "Metadata-Version: 2.1\nName: inner\nVersion: 9.9\n")
            with self.assertRaisesRegex(ValueError, "ambiguous"):
                builder.wheel_lock(wheelhouse, root / "requirements.lock")


if __name__ == "__main__":
    unittest.main()
