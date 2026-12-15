#!/usr/bin/env python3
"""Run the drop_prod_db plan against a running agent service and check the order."""
import json
import sys
import http.client
from urllib.parse import urlsplit

base = sys.argv[1] if len(sys.argv) > 1 else "http://127.0.0.1:8080"
body = json.dumps({"workflow": "db-maintenance", "traceId": "smoke-py", "goal": "drop_prod_db"}).encode()
endpoint = urlsplit(base)
if endpoint.scheme not in ("http", "https") or not endpoint.hostname or endpoint.username:
    sys.exit("expected an HTTP or HTTPS service URL")
client = http.client.HTTPSConnection if endpoint.scheme == "https" else http.client.HTTPConnection
conn = client(endpoint.hostname, endpoint.port, timeout=10)
try:
    conn.request("POST", endpoint.path.rstrip("/") + "/agent/runs", body, {"Content-Type": "application/json"})
    response = conn.getresponse()
    if response.status != 200:
        sys.exit(f"agent service returned HTTP {response.status}")
    result = json.load(response)
finally:
    conn.close()

want = ["take_backup", "validate_backup", "drop_prod_db"]
if result["status"] != "COMPLETED" or result["trace"] != want:
    sys.exit(f"unexpected result: {json.dumps(result)}")
print("ok:", " -> ".join(result["trace"]))
