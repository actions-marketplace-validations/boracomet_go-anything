"""A CLI that tells a webhook about each signup: the URL comes from WEBHOOK_URL."""
import json
import os
import sys
import urllib.request

name = sys.argv[1] if len(sys.argv) > 1 else "nobody"
req = urllib.request.Request(
    os.environ["WEBHOOK_URL"] + "/signup",
    data=json.dumps({"user": name}).encode(),
    headers={"Content-Type": "application/json"},
    method="POST",
)
urllib.request.urlopen(req).read()
print("signed up", name)
