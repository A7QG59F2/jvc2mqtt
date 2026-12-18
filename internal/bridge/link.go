package bridge

import (
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/HomeAssDonkey/jvc2mqtt/internal/jvc"
)

// Conn is an open link to the radio: an RFCOMM socket, or a TCP one in tests.
type Conn interface {
	Read([]byte) (int, error)
	Write([]byte) (int, error)
	Close() error
	SetReadDeadline(time.Time) error
}

// LinkDown ends a session; the bridge reconnects.
type LinkDown struct{ Why string }

func (e LinkDown) Error() string { return e.Why }

type reply struct {
	n       int
	payload []byte
}

type key2 struct{ grp, cmd byte }

// link is one open radio link: framing, ACKs, the hello, request/reply.
type link struct {
	c       Conn
	onFrame func(jvc.Frame)
	de      jvc.Deframer
	seq     byte
	acked   map[byte]bool
	replies map[key2]reply
	hello   bool
	buf     []byte
}

func newLink(c Conn, onFrame func(jvc.Frame)) *link {
	return &link{c: c, onFrame: onFrame, acked: map[byte]bool{}, replies: map[key2]reply{}, buf: make([]byte, 4096)}
}

func (l *link) close() { _ = l.c.Close() }

func (l *link) write(b []byte) {
	if _, err := l.c.Write(b); err != nil {
		panic(LinkDown{fmt.Sprintf("send failed: %v", err)})
	}
}

func (l *link) send(grp, cmd byte, payload []byte) byte {
	seq := l.seq
	l.seq++
	delete(l.acked, seq)
	l.write(jvc.Build(jvc.Phone, jvc.Radio, grp, cmd, seq, payload, false))
	return seq
}

// pump reads and handles frames for d.
func (l *link) pump(d time.Duration) {
	end := time.Now().Add(d)
	for {
		left := time.Until(end)
		if left <= 0 {
			return
		}
		_ = l.c.SetReadDeadline(time.Now().Add(min(left, 500*time.Millisecond)))
		n, err := l.c.Read(l.buf)
		if err != nil {
			if errors.Is(err, os.ErrDeadlineExceeded) {
				continue
			}
			if n == 0 && isEOF(err) {
				panic(LinkDown{"link closed by the radio"})
			}
			panic(LinkDown{fmt.Sprintf("link dropped (%v)", err)})
		}
		for _, f := range l.de.Feed(l.buf[:n]) {
			l.handle(f)
		}
	}
}

func isEOF(err error) bool { return err != nil && err.Error() == "EOF" }

func (l *link) handle(f jvc.Frame) {
	if f.Ack {
		l.acked[f.Seq] = true
		return
	}
	// ACK it, keeping the radio's src/dst order, like the app.
	l.write(jvc.Build(f.Src, f.Dst, f.Grp, f.Cmd, f.Seq, []byte{0}, true))
	if f.Grp == 0x3B && f.Cmd == 0x02 {
		l.hello = true
		l.send(0x5B, 0x02, []byte{0, 0, 1, 1})
		return
	}
	k := key2{f.Grp, f.Cmd}
	l.replies[k] = reply{l.replies[k].n + 1, f.Payload}
	l.onFrame(f)
}

// request sends, then waits for the ACK or, with want, for that reply. It returns the reply's payload,
// an empty non-nil slice for an ACK-only request, or nil when nothing came.
func (l *link) request(grp, cmd byte, payload []byte, want *key2) []byte {
	return l.requestFor(grp, cmd, payload, want, 2*time.Second)
}

func (l *link) requestFor(grp, cmd byte, payload []byte, want *key2, timeout time.Duration) []byte {
	before := 0
	if want != nil {
		before = l.replies[*want].n
	}
	seq := l.send(grp, cmd, payload)
	end := time.Now().Add(timeout)
	for time.Now().Before(end) {
		if want != nil {
			if r := l.replies[*want]; r.n > before {
				return r.payload
			}
		} else if l.acked[seq] {
			return []byte{}
		}
		l.pump(50 * time.Millisecond)
	}
	return nil
}

func rep(grp, cmd byte) *key2 { return &key2{grp, cmd} }
