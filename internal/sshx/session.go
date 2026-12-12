package sshx

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

const (
	ringSize   = 512 * 1024
	subBuffer  = 512
	maxClients = 4
)

type Target struct {
	ConnID     string
	Name       string
	Host       string
	Port       int
	User       string
	Auth       string
	Password   string
	PrivateKey string
	Passphrase string
	Local      bool
}

func (t Target) addr() string {
	port := t.Port
	if port == 0 {
		port = 22
	}
	return net.JoinHostPort(t.Host, strconv.Itoa(port))
}

// Frame is one websocket payload: binary for terminal bytes, text for control
// messages (stats, exit, status).
type Frame struct {
	Binary []byte
	Text   []byte
	Reset  bool
}

type Sub struct {
	C chan Frame
}

type Session struct {
	ID        string
	Target    Target
	CreatedAt time.Time

	lastActive atomic.Int64
	cols       atomic.Int32
	rows       atomic.Int32

	client *ssh.Client
	shell  *ssh.Session
	stdin  io.WriteCloser
	ring   *ring

	mu       sync.Mutex
	subs     map[*Sub]struct{}
	closed   bool
	exitCode int
	done     chan struct{}

	sftpMu sync.Mutex
	sftp   *sftp.Client

	statsKick chan struct{}

	statsMu    sync.Mutex
	prevCPU    cpuTimes
	prevNet    netCounters
	prevSample time.Time
	lastSample *Sample
}

func newSession(id string, t Target, client *ssh.Client, shell *ssh.Session, stdin io.WriteCloser, cols, rows int) *Session {
	s := &Session{
		ID:        id,
		Target:    t,
		CreatedAt: time.Now(),
		client:    client,
		shell:     shell,
		stdin:     stdin,
		ring:      newRing(ringSize),
		subs:      make(map[*Sub]struct{}),
		done:      make(chan struct{}),
		statsKick: make(chan struct{}, 1),
	}
	s.cols.Store(int32(cols))
	s.rows.Store(int32(rows))
	s.touch()
	return s
}

func (s *Session) touch() { s.lastActive.Store(time.Now().Unix()) }

func (s *Session) LastActive() time.Time { return time.Unix(s.lastActive.Load(), 0) }

func (s *Session) Done() <-chan struct{} { return s.done }

func (s *Session) Subscribers() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.subs)
}

func (s *Session) Attach() *Sub {
	s.mu.Lock()
	defer s.mu.Unlock()
	sub := &Sub{C: make(chan Frame, subBuffer)}
	if snap := s.ring.bytes(); len(snap) > 0 {
		sub.C <- Frame{Binary: snap, Reset: true}
	}
	if s.closed {
		sub.C <- exitFrame(s.exitCode)
		close(sub.C)
		return sub
	}
	if len(s.subs) >= maxClients {
		sub.C <- Frame{Text: mustJSON(map[string]any{"t": "error", "message": "该会话已在其他窗口打开"})}
		close(sub.C)
		return sub
	}
	s.subs[sub] = struct{}{}
	select {
	case s.statsKick <- struct{}{}:
	default:
	}
	return sub
}

func (s *Session) Detach(sub *Sub) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.subs[sub]; ok {
		delete(s.subs, sub)
		close(sub.C)
	}
}

func (s *Session) pushLocked(f Frame) {
	for sub := range s.subs {
		select {
		case sub.C <- f:
		default:
			// Slow consumer: drop it so the SSH reader never blocks.
			delete(s.subs, sub)
			close(sub.C)
		}
	}
}

func (s *Session) BroadcastText(v any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.pushLocked(Frame{Text: mustJSON(v)})
}

func (s *Session) Write(p []byte) error {
	s.touch()
	_, err := s.stdin.Write(p)
	return err
}

func (s *Session) Resize(cols, rows int) {
	if cols < 2 || rows < 2 {
		return
	}
	s.cols.Store(int32(cols))
	s.rows.Store(int32(rows))
	_ = s.shell.WindowChange(rows, cols)
}

func (s *Session) readLoop(r io.Reader) {
	buf := make([]byte, 32*1024)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			chunk := make([]byte, n)
			copy(chunk, buf[:n])
			s.mu.Lock()
			if !s.closed {
				s.ring.write(chunk)
				s.pushLocked(Frame{Binary: chunk})
			}
			s.mu.Unlock()
			s.touch()
		}
		if err != nil {
			return
		}
	}
}

func (s *Session) waitLoop() {
	code := 0
	err := s.shell.Wait()
	if err != nil {
		var ee *ssh.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitStatus()
		} else {
			code = -1
		}
	}
	s.finish(code)
}

func (s *Session) finish(code int) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.exitCode = code
	frame := exitFrame(code)
	for sub := range s.subs {
		select {
		case sub.C <- frame:
		default:
		}
		close(sub.C)
		delete(s.subs, sub)
	}
	s.mu.Unlock()

	if s.stdin != nil {
		_ = s.stdin.Close()
	}
	if s.shell != nil {
		_ = s.shell.Close()
	}
	s.sftpMu.Lock()
	if s.sftp != nil {
		_ = s.sftp.Close()
		s.sftp = nil
	}
	s.sftpMu.Unlock()
	if s.client != nil {
		_ = s.client.Close()
	}
	close(s.done)
}

func (s *Session) Close() { s.finish(-1) }

func (s *Session) Closed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

func (s *Session) SFTP() (*sftp.Client, error) {
	s.sftpMu.Lock()
	defer s.sftpMu.Unlock()
	if s.sftp != nil {
		return s.sftp, nil
	}
	if s.client == nil {
		return nil, errors.New("会话已关闭")
	}
	c, err := sftp.NewClient(s.client, sftp.UseConcurrentReads(true), sftp.UseConcurrentWrites(true))
	if err != nil {
		return nil, err
	}
	s.sftp = c
	return c, nil
}

// Exec runs a one-off command over the existing connection. It is used for
// metrics sampling, so it must never block the PTY channel.
func (s *Session) Exec(cmd string, timeout time.Duration) ([]byte, error) {
	sess, err := s.client.NewSession()
	if err != nil {
		return nil, err
	}
	defer sess.Close()
	var out lockedBuffer
	sess.Stdout = &out
	sess.Stderr = io.Discard
	if err := sess.Start(cmd); err != nil {
		return nil, err
	}
	timer := time.AfterFunc(timeout, func() { _ = sess.Signal(ssh.SIGKILL) })
	err = sess.Wait()
	timer.Stop()
	if err != nil {
		var ee *ssh.ExitError
		if !errors.As(err, &ee) {
			return out.Bytes(), err
		}
	}
	return out.Bytes(), nil
}

// ExecResult is the outcome of a one-off command. Output is capped so a
// runaway `yes` cannot eat the heap.
type ExecResult struct {
	Stdout    string `json:"stdout"`
	Stderr    string `json:"stderr"`
	Code      int    `json:"code"`
	Truncated bool   `json:"truncated"`
}

const execOutputCap = 128 * 1024

// Run executes a command over the existing connection and reports both
// streams plus the exit status. The interactive PTY is untouched.
func (s *Session) Run(cmd string, timeout time.Duration) (ExecResult, error) {
	if s.client == nil {
		return ExecResult{}, errors.New("会话已关闭")
	}
	sess, err := s.client.NewSession()
	if err != nil {
		return ExecResult{}, err
	}
	defer sess.Close()
	out := &cappedBuffer{max: execOutputCap}
	errb := &cappedBuffer{max: 32 * 1024}
	sess.Stdout = out
	sess.Stderr = errb
	if err := sess.Start(cmd); err != nil {
		return ExecResult{}, err
	}
	timer := time.AfterFunc(timeout, func() { _ = sess.Signal(ssh.SIGKILL) })
	waitErr := sess.Wait()
	timer.Stop()

	code := 0
	if waitErr != nil {
		var ee *ssh.ExitError
		if errors.As(waitErr, &ee) {
			code = ee.ExitStatus()
		} else {
			code = -1
		}
	}
	return ExecResult{
		Stdout:    out.String(),
		Stderr:    errb.String(),
		Code:      code,
		Truncated: out.truncated || errb.truncated,
	}, nil
}

type cappedBuffer struct {
	mu        sync.Mutex
	b         []byte
	max       int
	truncated bool
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	room := c.max - len(c.b)
	if room <= 0 {
		c.truncated = true
		return len(p), nil
	}
	if len(p) > room {
		c.b = append(c.b, p[:room]...)
		c.truncated = true
		return len(p), nil
	}
	c.b = append(c.b, p...)
	return len(p), nil
}

func (c *cappedBuffer) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return string(c.b)
}

type lockedBuffer struct {
	mu sync.Mutex
	b  []byte
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	l.b = append(l.b, p...)
	l.mu.Unlock()
	return len(p), nil
}

func (l *lockedBuffer) Bytes() []byte {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]byte(nil), l.b...)
}

func exitFrame(code int) Frame {
	return Frame{Text: mustJSON(map[string]any{"t": "exit", "code": code, "at": time.Now().Unix()})}
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		return []byte(`{"t":"error","message":"encode failed"}`)
	}
	return b
}

// Dial opens an SSH connection. Host keys are accepted on first use: this is a
// self-hosted tool where the operator already trusts the target, and pinning
// would make container/fnos upgrades fragile.
func Dial(t Target) (*ssh.Client, error) {
	var auths []ssh.AuthMethod
	if t.Password != "" {
		auths = append(auths, ssh.Password(t.Password))
	}
	if t.PrivateKey != "" {
		var (
			signer ssh.Signer
			err    error
		)
		if t.Passphrase != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase([]byte(t.PrivateKey), []byte(t.Passphrase))
		} else {
			signer, err = ssh.ParsePrivateKey([]byte(t.PrivateKey))
		}
		if err != nil {
			return nil, fmt.Errorf("私钥解析失败：%w", err)
		}
		auths = append(auths, ssh.PublicKeys(signer))
	}
	if t.Password != "" {
		pw := t.Password
		auths = append(auths, ssh.KeyboardInteractive(func(_, _ string, questions []string, _ []bool) ([]string, error) {
			answers := make([]string, len(questions))
			for i := range answers {
				answers[i] = pw
			}
			return answers, nil
		}))
	}
	if len(auths) == 0 {
		return nil, errors.New("缺少认证凭据")
	}
	cfg := &ssh.ClientConfig{
		User:            t.User,
		Auth:            auths,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         12 * time.Second,
	}
	return ssh.Dial("tcp", t.addr(), cfg)
}
