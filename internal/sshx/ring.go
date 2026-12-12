package sshx

// ring is a fixed-capacity byte buffer holding the tail of a terminal stream.
// It lets a browser reattach to a live session and immediately see the last
// screens instead of an empty black rectangle.
type ring struct {
	max int
	buf []byte
}

func newRing(max int) *ring { return &ring{max: max, buf: make([]byte, 0, 4096)} }

func (r *ring) write(p []byte) {
	if len(p) == 0 {
		return
	}
	if len(p) >= r.max {
		r.buf = r.buf[:0]
		r.buf = append(r.buf, p[len(p)-r.max:]...)
		return
	}
	if over := len(r.buf) + len(p) - r.max; over > 0 {
		n := copy(r.buf, r.buf[over:])
		r.buf = r.buf[:n]
	}
	r.buf = append(r.buf, p...)
}

func (r *ring) bytes() []byte {
	out := make([]byte, len(r.buf))
	copy(out, r.buf)
	return out
}
