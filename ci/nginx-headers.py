"""Reads `nginx -T` on stdin; fails unless every location that proxies sets X-Forwarded-For and
X-Real-IP to $remote_addr, so a client can't supply its own address."""
import re
import sys

REQUIRED = ("proxy_set_header X-Forwarded-For $remote_addr;", "proxy_set_header X-Real-IP $remote_addr;")

config = sys.stdin.read()
locations = re.findall(r"location\s+([^{]*)\{([^{}]*)\}", config)
proxied = [(name.strip(), body) for name, body in locations if "proxy_pass" in body]
if not proxied:
    sys.exit("no proxying locations found in nginx -T output")
bad = []
for name, body in proxied:
    lines = {" ".join(line.split()) for line in body.splitlines()}
    bad += [f"location {name}: missing '{want}'" for want in REQUIRED if want not in lines]
for line in bad:
    print(line, file=sys.stderr)
print(f"{len(proxied)} proxying locations checked")
sys.exit(1 if bad else 0)
