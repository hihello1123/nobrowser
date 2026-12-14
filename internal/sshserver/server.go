package sshserver

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"dialup-bbs/internal/moderation"
	"golang.org/x/crypto/ssh"
)

// SessionInfo represents a currently connected SSH client session.
type SessionInfo struct {
	ID          string
	Nickname    string
	Username    string
	IsGuest     bool
	Location    string
	IPHash      string
	PubKeyFP    string
	ConnectedAt time.Time
}

// SessionRegistry tracks all live SSH sessions in a thread-safe map.
type SessionRegistry struct {
	mu       sync.RWMutex
	sessions map[string]SessionInfo
	closers  map[string]func()
}

// NewSessionRegistry creates an empty SessionRegistry.
func NewSessionRegistry() *SessionRegistry {
	return &SessionRegistry{
		sessions: make(map[string]SessionInfo),
		closers:  make(map[string]func()),
	}
}

// Add registers a newly connected session.
func (r *SessionRegistry) Add(info SessionInfo) {
	r.AddWithCloser(info, nil)
}

// AddWithCloser registers a session and an optional close callback for administrative kick.
func (r *SessionRegistry) AddWithCloser(info SessionInfo, closeFn func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sessions[info.ID] = info
	if closeFn != nil {
		r.closers[info.ID] = closeFn
	}
}

// Update modifies a live session entry if it still exists.
func (r *SessionRegistry) Update(id string, fn func(*SessionInfo)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	info, ok := r.sessions[id]
	if !ok {
		return
	}
	fn(&info)
	r.sessions[id] = info
}

// Remove deletes a session entry on disconnect.
func (r *SessionRegistry) Remove(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.sessions, id)
	delete(r.closers, id)
}

// Kick forcibly closes an active session by ID.
func (r *SessionRegistry) Kick(id string) bool {
	r.mu.Lock()
	closeFn := r.closers[id]
	_, exists := r.sessions[id]
	delete(r.sessions, id)
	delete(r.closers, id)
	r.mu.Unlock()

	if !exists {
		return false
	}
	if closeFn != nil {
		closeFn()
	}
	return true
}

// List returns all active sessions ordered by connection time.
func (r *SessionRegistry) List() []SessionInfo {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]SessionInfo, 0, len(r.sessions))
	for _, info := range r.sessions {
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ConnectedAt.Equal(out[j].ConnectedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].ConnectedAt.Before(out[j].ConnectedAt)
	})
	return out
}

// WindowSize tracks live terminal dimensions for an SSH session.
type WindowSize struct {
	mu       sync.RWMutex
	width    int
	height   int
	resizeCh chan struct{}
}

// NewWindowSize creates a WindowSize with initial dimensions.
func NewWindowSize(w, h int) *WindowSize {
	if w <= 0 {
		w = 80
	}
	if h <= 0 {
		h = 24
	}
	return &WindowSize{
		width:    w,
		height:   h,
		resizeCh: make(chan struct{}, 1),
	}
}

// Set updates terminal dimensions and signals ResizeCh if they changed.
func (ws *WindowSize) Set(w, h int) {
	if w <= 0 || h <= 0 {
		return
	}
	ws.mu.Lock()
	changed := ws.width != w || ws.height != h
	ws.width = w
	ws.height = h
	ws.mu.Unlock()
	if changed {
		select {
		case ws.resizeCh <- struct{}{}:
		default:
		}
	}
}

// Get returns the current terminal width and height.
func (ws *WindowSize) Get() (int, int) {
	ws.mu.RLock()
	defer ws.mu.RUnlock()
	w, h := ws.width, ws.height
	if w <= 0 {
		w = 80
	}
	if h <= 0 {
		h = 24
	}
	return w, h
}

// ResizeCh returns a channel notified whenever the terminal size changes.
func (ws *WindowSize) ResizeCh() <-chan struct{} {
	return ws.resizeCh
}

// SessionContext carries per-connection state into the BBS session handler.
type SessionContext struct {
	Channel    ssh.Channel
	RemoteAddr string
	IPHash     string
	PubKeyFP   string
	Width      int
	Height     int
	Window     *WindowSize
	Registry   *SessionRegistry
	SessionID  string
}

// SessionHandler handles an interactive SSH shell session.
type SessionHandler func(SessionContext)

// Server accepts SSH connections and spawns one goroutine per shell session.
type Server struct {
	addr          string
	ipHashSecret  string
	sshConfig     *ssh.ServerConfig
	handler       SessionHandler
	registry      *SessionRegistry
	maxConnsPerIP int

	connMu     sync.Mutex
	connCounts map[string]int

	mu       sync.Mutex
	listener net.Listener
	seq      atomic.Uint64
}

// NewServer constructs an SSH Server ready to Listen and Serve.
func NewServer(addr string, hostKey ssh.Signer, ipHashSecret string, handler SessionHandler) *Server {
	cfg := &ssh.ServerConfig{
		NoClientAuth: false,
		PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			return &ssh.Permissions{
				Extensions: map[string]string{
					"pubkey_fp": ssh.FingerprintSHA256(key),
				},
			}, nil
		},
		KeyboardInteractiveCallback: func(_ ssh.ConnMetadata, _ ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
			return nil, nil
		},
	}
	cfg.AddHostKey(hostKey)

	return &Server{
		addr:          addr,
		ipHashSecret:  ipHashSecret,
		sshConfig:     cfg,
		handler:       handler,
		registry:      NewSessionRegistry(),
		maxConnsPerIP: 5,
		connCounts:    make(map[string]int),
	}
}

// SetMaxConnsPerIP limits concurrent SSH connections per hashed IP (0 disables limit).
func (s *Server) SetMaxConnsPerIP(n int) {
	s.connMu.Lock()
	defer s.connMu.Unlock()
	if n < 0 {
		n = 0
	}
	s.maxConnsPerIP = n
}

func (s *Server) acquireConnSlot(ipHash string) bool {
	s.connMu.Lock()
	defer s.connMu.Unlock()
	if s.maxConnsPerIP > 0 && s.connCounts[ipHash] >= s.maxConnsPerIP {
		return false
	}
	s.connCounts[ipHash]++
	return true
}

func (s *Server) releaseConnSlot(ipHash string) {
	s.connMu.Lock()
	defer s.connMu.Unlock()
	if s.connCounts[ipHash] <= 1 {
		delete(s.connCounts, ipHash)
	} else {
		s.connCounts[ipHash]--
	}
}

// Listen binds the TCP listener and returns the bound address.
func (s *Server) Listen() (net.Addr, error) {
	ln, err := net.Listen("tcp", s.addr)
	if err != nil {
		return nil, fmt.Errorf("listen %s: %w", s.addr, err)
	}
	s.mu.Lock()
	s.listener = ln
	s.mu.Unlock()
	return ln.Addr(), nil
}

// Addr returns the listener address if Listen has been called.
func (s *Server) Addr() net.Addr {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.listener == nil {
		return nil
	}
	return s.listener.Addr()
}

// ListenAndServe binds the listener and runs Serve until ctx is canceled.
func (s *Server) ListenAndServe(ctx context.Context) error {
	if _, err := s.Listen(); err != nil {
		return err
	}
	return s.Serve(ctx)
}

// Serve accepts incoming connections until ctx is canceled.
func (s *Server) Serve(ctx context.Context) error {
	ln := s.getListener()
	if ln == nil {
		return errors.New("server listener not started")
	}

	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()

	var wg sync.WaitGroup
	defer wg.Wait()

	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return nil
			}
			continue
		}
		ipHash := moderation.HashIP(s.ipHashSecret, conn.RemoteAddr().String())
		if !s.acquireConnSlot(ipHash) {
			_ = conn.Close()
			continue
		}
		wg.Add(1)
		go func(c net.Conn, h string) {
			defer wg.Done()
			defer s.releaseConnSlot(h)
			s.handleConn(ctx, c)
		}(conn, ipHash)
	}
}

func (s *Server) getListener() net.Listener {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listener
}

func (s *Server) handleConn(ctx context.Context, rawConn net.Conn) {
	_ = rawConn.SetDeadline(time.Now().Add(15 * time.Second))
	sshConn, chans, reqs, err := ssh.NewServerConn(rawConn, s.sshConfig)
	if err != nil {
		_ = rawConn.Close()
		return
	}
	_ = rawConn.SetDeadline(time.Time{})
	defer sshConn.Close()

	go ssh.DiscardRequests(reqs)

	ipHash := moderation.HashIP(s.ipHashSecret, sshConn.RemoteAddr().String())
	pubKeyFP := ""
	if sshConn.Permissions != nil {
		pubKeyFP = sshConn.Permissions.Extensions["pubkey_fp"]
	}

	connDone := make(chan struct{})
	defer close(connDone)
	go func() {
		select {
		case <-ctx.Done():
			_ = sshConn.Close()
		case <-connDone:
		}
	}()

	var sessionActive atomic.Bool
	for newCh := range chans {
		if newCh.ChannelType() != "session" {
			_ = newCh.Reject(ssh.Prohibited, "only session channels are supported")
			continue
		}
		if !sessionActive.CompareAndSwap(false, true) {
			_ = newCh.Reject(ssh.ResourceShortage, "only one active session per connection is allowed")
			continue
		}
		ch, requests, err := newCh.Accept()
		if err != nil {
			sessionActive.Store(false)
			continue
		}
		go s.handleSessionChannel(sshConn.RemoteAddr().String(), ipHash, pubKeyFP, ch, requests, func() {
			sessionActive.Store(false)
		})
	}
}

func (s *Server) handleSessionChannel(remoteAddr, ipHash, pubKeyFP string, ch ssh.Channel, requests <-chan *ssh.Request, onClose func()) {
	win := NewWindowSize(80, 24)
	started := false
	var closeOnce sync.Once
	release := func() {
		closeOnce.Do(func() {
			if onClose != nil {
				onClose()
			}
		})
	}

	for req := range requests {
		switch req.Type {
		case "pty-req":
			if w, h, ok := parsePTYDimensions(req.Payload); ok {
				win.Set(w, h)
			}
			_ = req.Reply(true, nil)

		case "window-change":
			if w, h, ok := parseWindowChange(req.Payload); ok {
				win.Set(w, h)
			}
			if req.WantReply {
				_ = req.Reply(true, nil)
			}

		case "shell":
			_ = req.Reply(true, nil)
			if started {
				continue
			}
			started = true

			sessionID := fmt.Sprintf("s-%d", s.seq.Add(1))
			s.registry.AddWithCloser(SessionInfo{
				ID:          sessionID,
				Nickname:    fmt.Sprintf("접속중(%s)", moderation.ShortID(ipHash)),
				IsGuest:     true,
				Location:    "로그인 대기",
				IPHash:      ipHash,
				PubKeyFP:    pubKeyFP,
				ConnectedAt: time.Now(),
			}, func() {
				_ = ch.Close()
			})

			w, h := win.Get()
			go func(initW, initH int) {
				defer func() {
					s.registry.Remove(sessionID)
					_, _ = ch.SendRequest("exit-status", false, []byte{0, 0, 0, 0})
					_ = ch.Close()
					release()
				}()

				s.handler(SessionContext{
					Channel:    ch,
					RemoteAddr: remoteAddr,
					IPHash:     ipHash,
					PubKeyFP:   pubKeyFP,
					Width:      initW,
					Height:     initH,
					Window:     win,
					Registry:   s.registry,
					SessionID:  sessionID,
				})
			}(w, h)

		default:
			if req.WantReply {
				_ = req.Reply(false, nil)
			}
		}
	}
	if !started {
		release()
	}
}

// parsePTYDimensions extracts terminal columns and rows from a pty-req payload:
// string TERM, uint32 width-chars, uint32 height-rows, ...
func parsePTYDimensions(payload []byte) (int, int, bool) {
	if len(payload) < 4 {
		return 0, 0, false
	}
	termLen := int(binary.BigEndian.Uint32(payload[0:4]))
	offset := 4 + termLen
	if termLen < 0 || len(payload) < offset+8 {
		return 0, 0, false
	}
	w := int(binary.BigEndian.Uint32(payload[offset : offset+4]))
	h := int(binary.BigEndian.Uint32(payload[offset+4 : offset+8]))
	if w <= 0 || h <= 0 {
		return 0, 0, false
	}
	return w, h, true
}

func parseWindowChange(payload []byte) (int, int, bool) {
	if len(payload) < 8 {
		return 0, 0, false
	}
	w := int(binary.BigEndian.Uint32(payload[0:4]))
	h := int(binary.BigEndian.Uint32(payload[4:8]))
	if w <= 0 || h <= 0 {
		return 0, 0, false
	}
	return w, h, true
}
