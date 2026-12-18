"""Compares the two runs of test/compare.sh. usage: compare.py DIR"""
import json
import os
import sys

d = sys.argv[1]


def retained(name):
    out = {}
    for line in open(os.path.join(d, name + ".retained"), encoding="utf-8"):
        topic, _, value = line.rstrip("\n").partition(" ")
        out[topic] = json.loads(value) if topic.endswith("/config") else value
    return out


def radio(name):
    return [line.strip() for line in open(os.path.join(d, name + ".radio"))]


ok = True
py, go = retained("py"), retained("go")
for t in sorted(set(py) | set(go)):
    if py.get(t) != go.get(t):
        ok = False
        print(f"MQTT {t}:\n  python: {py.get(t)!r}\n  go:     {go.get(t)!r}")
rp, rg = radio("py"), radio("go")
if rp != rg:
    ok = False
    import difflib
    print("radio commands differ:")
    print("\n".join(difflib.unified_diff(rp, rg, "python", "go", lineterm="", n=1)))
print(f"{len(py)} retained topics, {len(rp)} radio commands each:", "SAME" if ok else "DIFFERENT")
for k in ("volume", "volume_percent", "fader", "balance", "eq_preset", "eq_band_03", "eq_band_05", "loudness",
          "bass_boost", "bass_extend", "source", "tuner", "rds", "title", "artist", "remote_link", "connected"):
    print(f"  {k:15} {go.get('jvc2mqtt/car_radio/' + k)!r}")
sys.exit(0 if ok else 1)
