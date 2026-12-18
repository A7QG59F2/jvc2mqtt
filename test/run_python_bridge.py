"""Runs bridge/jvc2mqtt.py against test/fake_radio.py over TCP. usage: run_python_bridge.py CONF STATE PORT"""
import os
import signal
import socket
import sys

sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "bridge"))
import jvc2mqtt as J  # noqa: E402

conf, state, port = sys.argv[1], sys.argv[2], int(sys.argv[3])
J.STATE_FILE = state
J.adapter_address = lambda _: "00:00:00:00:00:00"
J.connect = lambda *a, **k: socket.create_connection(("127.0.0.1", port))
b = J.Bridge(J.read_conf(conf))
signal.signal(signal.SIGTERM, lambda *_: b.stop.set())
b.run()
