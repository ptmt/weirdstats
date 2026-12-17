"""Reject an obsolete device SDK or a changed deployment minimum before upload."""
import plistlib
import re
import sys
from pathlib import Path


if __name__ == '__main__':
    info = Path(sys.argv[1]) / 'Products/Applications/WeirdStats.app/Info.plist'
    with info.open('rb') as stream:
        app = plistlib.load(stream)
    sdk = app.get('DTSDKName', '')
    minimum = app.get('MinimumOSVersion', '')
    match = re.fullmatch(r'iphoneos([0-9]+)(?:\.[0-9]+)*', sdk)
    if not match or int(match[1]) < 27 or minimum != '17.0':
        sys.exit('Expected an iOS 27+ device SDK and minimum iOS 17.0')
    print(f'WeirdStats archive: SDK={sdk}, minimum={minimum}', flush=True)
