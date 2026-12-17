import plistlib
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path


class ArchiveSDKTests(unittest.TestCase):
    def test_require_device_sdk_without_raising_minimum(self):
        script = Path(__file__).resolve().parents[1] / 'check_archive_sdk.py'
        self.assertTrue(script.exists())
        with tempfile.TemporaryDirectory() as root:
            app = Path(root) / 'Products/Applications/WeirdStats.app'
            app.mkdir(parents=True)
            for sdk, minimum, ok in [('iphoneos26.2', '17.0', False), ('iphonesimulator27.2', '17.0', False),
                                     ('iphoneos27.2', '27.0', False), ('iphoneos27.2', '17.0', True)]:
                with self.subTest(sdk=sdk, minimum=minimum):
                    (app / 'Info.plist').write_bytes(plistlib.dumps(dict(DTSDKName=sdk, MinimumOSVersion=minimum)))
                    result = subprocess.run([sys.executable, script, root], capture_output=True)
                    self.assertEqual(result.returncode == 0, ok)
