"""A simulated KD-SX38MBT over TCP, for testing the bridge without Bluetooth.

Speaks the JVC Remote protocol with bridge/jvcproto.py: says hello, ACKs everything, answers the
handshake and every setting, steps its volume on Vol±, and pushes a few notifications. Every command
it gets is appended to LOG as "grp cmd [payload]" (the clock's values left out).

usage: fake_radio.py PORT LOG
"""
import os
import socket
import sys
import threading
import time

sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "bridge"))
import jvcproto as P  # noqa: E402

PORT, LOG = int(sys.argv[1]), sys.argv[2]


class Settings:
    """What the radio remembers when the link drops."""

    volume, preset, fb = 12, 0, (P.CENTER, P.CENTER)
    eq = bytes([0x01] + [b for i in range(13) for b in (i, 9)])
    loud, boost, bass, source = 0, 0, 0, (0x03, 0x02)


class Radio:
    def __init__(self, s):
        self.s, self.seq, self.d = s, 0, P.Deframer()

    def __getattr__(self, name):
        return getattr(Settings, name)

    def __setattr__(self, name, value):
        if hasattr(Settings, name):
            setattr(Settings, name, value)
        else:
            object.__setattr__(self, name, value)

    def send(self, src, grp, cmd, payload=b""):
        self.s.sendall(P.build_frame(src, P.PHONE, grp, cmd, self.seq, payload))
        self.seq = (self.seq + 1) & 0xFF

    def reply(self, grp, cmd, payload=b""):
        self.send(P.RADIO, grp, cmd, payload)

    def log(self, f):
        p = "" if (f.grp, f.cmd) in ((0x3B, 0x35), (0x3B, 0x37)) else f.payload.hex(" ")
        with open(LOG, "a") as out:
            out.write(f"{f.grp:02x} {f.cmd:02x} [{p}]\n")

    def run(self):
        time.sleep(0.2)
        self.reply(0x3B, 0x02)
        while True:
            data = self.s.recv(4096)
            if not data:
                return
            for f in self.d.feed(data):
                if f.ack:
                    continue
                self.s.sendall(P.build_frame(f.src, f.dst, f.grp, f.cmd, f.seq, b"\x00", ack=True))
                self.log(f)
                self.command(f)

    def command(self, f):
        k, p = (f.grp, f.cmd), f.payload
        if f.grp == 0x3B:
            answers = {0x01: b"\x00\x10\x00\x00", 0x34: bytes.fromhex("ff31242200000001"), 0x36: b"\x01",
                       0x35: b"\x01", 0x37: b"\x01"}
            if f.cmd in answers:
                self.reply(0x5B, f.cmd, answers[f.cmd])
            elif f.cmd == 0x12:
                self.reply(0x5B, 0x11, b"\x01\x00")
                self.reply(0x5B, 0x12, b"FLAT      ")
            elif f.cmd == 0x30:
                for i, (hi, lo) in enumerate([(2, 0), (3, 1), (3, 2), (6, 0x14)]):
                    self.reply(0x5B, 0x30, bytes([0x13, i, hi, lo, 1]))
                self.status()
        elif k == (0x11, 0x05):
            if p[0] in (P.KEY_VOL_UP, P.KEY_VOL_DOWN):
                # Like AMP GAIN Low Power: it stops at 30, and says nothing for a press past the end.
                v = max(0, min(30, self.volume + (1 if p[0] == P.KEY_VOL_UP else -1)))
                if v != self.volume:
                    self.volume = v
                    self.reply(0x12, 0x04, bytes([v]))
        elif k == (0x11, 0x01):
            self.source = (p[0], p[1])
            self.reply(0x12, 0x01, bytes([0, p[0], p[1], 1]) + P.EQ_PRESETS[self.preset].ljust(10).encode())
        elif f.grp == 0x3D:
            get = {0x0E: lambda: bytes([self.preset]), 0x0B: lambda: P.fader_balance_payload(*[P.CENTER - v for v in self.fb]),
                   0x04: lambda: self.eq, 0x4C: lambda: bytes([self.loud]), 0x49: lambda: bytes([self.boost]),
                   0x40: lambda: bytes([self.bass])}
            if f.cmd in get:
                self.reply(0x5D, f.cmd, get[f.cmd]())
                return
            if f.cmd == 0x0F:
                self.preset = p[0]
            elif f.cmd == 0x0C:
                self.fb = (p[1], p[3])
            elif f.cmd == 0x05:
                self.eq = bytes(p)
            elif f.cmd == 0x4D:
                self.loud = p[0]
            elif f.cmd == 0x4A:
                self.boost = p[0]
            elif f.cmd == 0x41:
                self.bass = p[0]
            self.reply(0x5D, f.cmd, b"\x01")

    def status(self):
        self.reply(0x12, 0x04, bytes([self.volume]))
        self.reply(0x12, 0x01, bytes([0, *self.source, 1]) + P.EQ_PRESETS[self.preset].ljust(10).encode())
        self.send(0x16, 0x8C, 0x01, bytes([2, 0, 0x24, 0xFE]))
        self.send(0x16, 0x5C, 0x20, b"\x08RADIO 1 ")
        self.send(0x4C, 0x5B, 0x80, bytes(18) + "Song \u00e9".encode())
        self.send(0x4C, 0x5B, 0x81, bytes(18) + b"Artist\0junk")
        # A byte that must be escaped, in a payload: 7c.
        self.send(0x16, 0x5C, 0x20, b"\x08A|B     ")


srv = socket.socket()
srv.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
srv.bind(("127.0.0.1", PORT))
srv.listen()
while True:
    c, _ = srv.accept()
    threading.Thread(target=lambda c=c: Radio(c).run(), daemon=True).start()
