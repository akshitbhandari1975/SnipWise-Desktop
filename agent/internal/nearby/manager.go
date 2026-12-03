package nearby

import (
	"context"
	"errors"
	"net"
	"sync"
	"time"

	"github.com/google/uuid"
	network "github.com/snipwise/agent/internal/platform/nearby"
	"github.com/snipwise/agent/internal/store"
	wire "github.com/snipwise/gen/go/snipwise/nearby/v1"
	"google.golang.org/protobuf/proto"
)

const sessionLifetime = 2 * time.Minute

type session struct {
	id       string
	conn     net.Conn
	decision chan bool
	decided  bool
}
type Manager struct {
	mu         sync.Mutex
	network    network.Network
	store      *store.Store
	status     *wire.NearbyStatus
	cancel     context.CancelFunc
	listener   net.Listener
	active     *session
	generation string
}

func New(n network.Network, local *store.Store) *Manager {
	return &Manager{network: n, store: local, status: &wire.NearbyStatus{Phase: "idle"}}
}
func (m *Manager) Status() *wire.NearbyStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	return proto.Clone(m.status).(*wire.NearbyStatus)
}
func (m *Manager) Discover(ctx context.Context) ([]*wire.Peer, error) { return m.network.Discover(ctx) }
func (m *Manager) stopLocked() {
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	if m.listener != nil {
		_ = m.listener.Close()
		m.listener = nil
	}
	if m.active != nil {
		_ = m.active.conn.Close()
		m.active = nil
	}
	m.generation = ""
}
func (m *Manager) Stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopLocked()
	m.status = &wire.NearbyStatus{Phase: "idle"}
}

// StopSession prevents a delayed UI cleanup from canceling a newer session.
func (m *Manager) StopSession(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id == "" && m.status.SessionId == "" {
		return nil
	}
	if id == "" || id != m.status.SessionId {
		return errors.New("this sharing session has already ended")
	}
	m.stopLocked()
	m.status = &wire.NearbyStatus{Phase: "idle"}
	return nil
}
func (m *Manager) Receive() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active != nil || m.status.Sending {
		return errors.New("finish or cancel the current transfer first")
	}
	m.stopLocked()
	ctx, cancel := context.WithTimeout(context.Background(), sessionLifetime)
	listener, address, err := m.network.Listen(ctx)
	if err != nil {
		cancel()
		return err
	}
	gen := uuid.NewString()
	m.generation = gen
	m.cancel = cancel
	m.listener = listener
	m.status = &wire.NearbyStatus{Receiving: true, Address: address, Phase: "receiving", SessionId: gen}
	go func() {
		if err := m.network.Advertise(ctx, address); err != nil && ctx.Err() == nil {
			m.mu.Lock()
			defer m.mu.Unlock()
			if m.generation == gen {
				m.status.Error = "Discovery unavailable. Use the receiver address to connect directly."
			}
		}
	}()
	go func() {
		<-ctx.Done()
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.generation == gen {
			m.stopLocked()
			m.status.Receiving = false
			if m.status.Phase != "completed" {
				m.status.Phase = "expired"
				m.status.Verification = ""
			}
		}
	}()
	go m.acceptLoop(ctx, listener, gen)
	return nil
}
func (m *Manager) acceptLoop(ctx context.Context, listener net.Listener, gen string) {
	attempts := 0
	for {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		m.mu.Lock()
		if m.generation != gen || m.active != nil || attempts >= 5 || !m.status.Receiving {
			m.mu.Unlock()
			_ = conn.Close()
			continue
		}
		attempts++
		s := &session{id: gen, conn: conn, decision: make(chan bool, 1)}
		m.active = s
		m.status.Phase = "connecting"
		m.status.SessionId = s.id
		m.status.Error = ""
		m.mu.Unlock()
		go func() { m.finish(s, m.receive(ctx, s)) }()
	}
}
func (m *Manager) Send(ctx context.Context, address, id string) error {
	payload, err := exportSnip(ctx, m.store, id)
	if err != nil {
		return err
	}
	m.mu.Lock()
	if m.active != nil || m.status.Receiving || m.status.Sending {
		m.mu.Unlock()
		return errors.New("stop receiving or cancel the current transfer first")
	}
	// Reserve the operation before connecting, so repeated clicks cannot race.
	m.stopLocked()
	sessionCtx, cancel := context.WithTimeout(context.Background(), sessionLifetime)
	m.cancel = cancel
	gen := uuid.NewString()
	m.generation = gen
	m.status = &wire.NearbyStatus{Sending: true, Phase: "connecting", SessionId: gen}
	m.mu.Unlock()
	conn, err := m.network.Dial(sessionCtx, address)
	if err != nil {
		m.mu.Lock()
		if m.generation == gen {
			m.stopLocked()
			m.status = &wire.NearbyStatus{Phase: "failed", Error: "Could not connect. Check the receiver address, network, and firewall."}
		}
		m.mu.Unlock()
		return err
	}
	m.mu.Lock()
	if m.generation != gen {
		m.mu.Unlock()
		_ = conn.Close()
		return errors.New("transfer canceled")
	}
	s := &session{id: gen, conn: conn, decision: make(chan bool, 1)}
	m.active = s
	m.status.SessionId = s.id
	m.mu.Unlock()
	go func() { <-sessionCtx.Done(); _ = conn.Close() }()
	go func() { m.finish(s, m.send(sessionCtx, s, payload)) }()
	return nil
}
func (m *Manager) Confirm(id string, accept bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active == nil || m.active.id != id || m.status.Phase != "verify" || m.active.decided {
		return errors.New("this transfer is no longer awaiting confirmation")
	}
	m.active.decided = true
	m.active.decision <- accept
	m.status.Phase = "waiting"
	return nil
}
func (m *Manager) verifying(s *session, c *channel, offer *wire.Transfer) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active != s {
		return errors.New("transfer canceled")
	}
	m.status.Phase = "verify"
	m.status.Verification = c.code
	m.status.SnipType = offer.SnipType
	m.status.Size = offer.Size
	return nil
}
func (m *Manager) approved(ctx context.Context, s *session) error {
	select {
	case yes := <-s.decision:
		if !yes {
			return errors.New("transfer declined")
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (m *Manager) finish(s *session, err error) {
	_ = s.conn.Close()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active != s {
		return
	}
	m.active = nil
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	if m.listener != nil {
		_ = m.listener.Close()
		m.listener = nil
	}
	m.generation = ""
	m.status.Receiving = false
	m.status.Sending = false
	m.status.Verification = ""
	if err != nil {
		m.status.Phase = "failed"
		m.status.Error = "Transfer stopped. It may have been declined, timed out, disconnected, or failed verification."
	} else {
		m.status.Phase = "completed"
		m.status.Error = ""
	}
}
func (m *Manager) transferring(s *session) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active == s {
		m.status.Phase = "transferring"
	}
}
func (m *Manager) send(ctx context.Context, s *session, payload *wire.Transfer) error {
	if err := s.conn.SetDeadline(time.Now().Add(sessionLifetime)); err != nil {
		return err
	}
	c, err := handshake(s.conn, true)
	if err != nil {
		return err
	}
	offer := &wire.Transfer{Kind: "offer", SnipType: payload.SnipType, Size: payload.Size}
	if err = c.send(offer); err != nil {
		return err
	}
	if err = m.verifying(s, c, offer); err != nil {
		return err
	}
	if err = m.approved(ctx, s); err != nil {
		return err
	}
	ready, err := c.receive()
	if err != nil {
		return err
	}
	if ready.Kind != "ready" {
		return errProtocol
	}
	m.transferring(s)
	if err = c.send(payload); err != nil {
		return err
	}
	ack, err := c.receive()
	if err != nil {
		return err
	}
	if ack.Kind != "saved" {
		return errProtocol
	}
	return nil
}
func (m *Manager) receive(ctx context.Context, s *session) error {
	if err := s.conn.SetDeadline(time.Now().Add(sessionLifetime)); err != nil {
		return err
	}
	c, err := handshake(s.conn, false)
	if err != nil {
		return err
	}
	offer, err := c.receive()
	if err != nil {
		return err
	}
	validType := offer.SnipType == "text" || offer.SnipType == "code" || offer.SnipType == "link" || offer.SnipType == "color" || offer.SnipType == "image"
	if offer.Kind != "offer" || !validType || offer.Size == 0 || offer.Size > MaxPayload || offer.Title != "" || offer.Content != "" || len(offer.Image) != 0 {
		return errProtocol
	}
	if err = m.verifying(s, c, offer); err != nil {
		return err
	}
	if err = m.approved(ctx, s); err != nil {
		return err
	}
	if err = c.send(&wire.Transfer{Kind: "ready"}); err != nil {
		return err
	}
	m.transferring(s)
	payload, err := c.receive()
	if err != nil {
		return err
	}
	if payload.SnipType != offer.SnipType || payload.Size != offer.Size {
		return errProtocol
	}
	if err = importSnip(ctx, m.store, payload); err != nil {
		return err
	}
	return c.send(&wire.Transfer{Kind: "saved"})
}
