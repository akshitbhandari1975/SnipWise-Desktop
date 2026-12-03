package nearby

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/png"
	"io"
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/snipwise/agent/internal/store"
	wire "github.com/snipwise/gen/go/snipwise/nearby/v1"
	"github.com/snipwise/pkg/snipmodel"
	"google.golang.org/protobuf/proto"
)

type loopback struct{}

func (loopback) Listen(ctx context.Context) (net.Listener, string, error) {
	l, e := (&net.ListenConfig{}).Listen(ctx, "tcp4", "127.0.0.1:0")
	if e != nil {
		return nil, "", e
	}
	return l, l.Addr().String(), nil
}
func (loopback) Dial(ctx context.Context, a string) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, "tcp4", a)
}
func (loopback) Advertise(ctx context.Context, _ string) error  { <-ctx.Done(); return ctx.Err() }
func (loopback) Discover(context.Context) ([]*wire.Peer, error) { return nil, nil }

func database(t *testing.T) *store.Store {
	t.Helper()
	s, e := store.Open(context.Background(), filepath.Join(t.TempDir(), "clips.db"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}
func phase(t *testing.T, m *Manager, want string) *wire.NearbyStatus {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		s := m.Status()
		if s.Phase == want {
			return s
		}
		if s.Phase == "failed" {
			t.Fatalf("wanted %s, got failure: %s", want, s.Error)
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("wanted %s, got %s", want, m.Status().Phase)
	return nil
}
func TestTransferRequiresBothConfirmationsAndCreatesLocalCopy(t *testing.T) {
	for _, accept := range []bool{true, false} {
		t.Run(map[bool]string{true: "accept", false: "decline"}[accept], func(t *testing.T) {
			ctx := context.Background()
			from, to := database(t), database(t)
			now := time.Now()
			id := uuid.New()
			clip := snipmodel.Snip{ID: id, Type: snipmodel.SnipTypeText, Title: "Private note", Content: "Only the chosen receiver gets this", ContentHash: "sha256:test", CreatedAt: now, UpdatedAt: now}
			if e := from.SaveCaptured(ctx, clip); e != nil {
				t.Fatal(e)
			}
			sender, receiver := New(loopback{}, from), New(loopback{}, to)
			t.Cleanup(sender.Stop)
			t.Cleanup(receiver.Stop)
			if e := receiver.Receive(); e != nil {
				t.Fatal(e)
			}
			if e := sender.Send(ctx, receiver.Status().Address, id.String()); e != nil {
				t.Fatal(e)
			}
			a, b := phase(t, sender, "verify"), phase(t, receiver, "verify")
			if a.Verification != b.Verification || a.Verification == "" {
				t.Fatal("verification codes differ")
			}
			if e := receiver.Confirm("stale-session", true); e == nil {
				t.Fatal("stale confirmation accepted")
			}
			if e := receiver.Confirm(b.SessionId, accept); e != nil {
				t.Fatal(e)
			}
			snips, e := to.ListSnips(ctx, store.SnipQuery{})
			if e != nil || len(snips) != 0 {
				t.Fatal("content saved before sender confirmed")
			}
			if !accept {
				deadline := time.Now().Add(3 * time.Second)
				for receiver.Status().Phase != "failed" && time.Now().Before(deadline) {
					time.Sleep(time.Millisecond)
				}
				if receiver.Status().Phase != "failed" {
					t.Fatal("decline did not stop transfer")
				}
				snips, e = to.ListSnips(ctx, store.SnipQuery{})
				if e != nil {
					t.Fatal(e)
				}
				if len(snips) != 0 {
					t.Fatal("declined clip was saved")
				}
				return
			}
			if e := sender.Confirm(a.SessionId, true); e != nil {
				t.Fatal(e)
			}
			phase(t, sender, "completed")
			phase(t, receiver, "completed")
			snips, e = to.ListSnips(ctx, store.SnipQuery{})
			if e != nil || len(snips) != 1 {
				t.Fatal("expected exactly one received clip", e)
			}
			if snips[0].Content != clip.Content || snips[0].ID == id || snips[0].FolderID != nil || snips[0].Pinned {
				t.Fatal("received copy did not preserve content or isolate local identity")
			}
		})
	}
}

type memoryConn struct{ bytes.Buffer }

func (*memoryConn) Close() error                     { return nil }
func (*memoryConn) LocalAddr() net.Addr              { return &net.TCPAddr{} }
func (*memoryConn) RemoteAddr() net.Addr             { return &net.TCPAddr{} }
func (*memoryConn) SetDeadline(time.Time) error      { return nil }
func (*memoryConn) SetReadDeadline(time.Time) error  { return nil }
func (*memoryConn) SetWriteDeadline(time.Time) error { return nil }

func channels(t *testing.T) (*channel, *channel) {
	t.Helper()
	a, b := net.Pipe()
	t.Cleanup(func() { _ = a.Close(); _ = b.Close() })
	if err := a.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := b.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	type result struct {
		c *channel
		e error
	}
	ch := make(chan result, 1)
	go func() { c, e := handshake(b, false); ch <- result{c, e} }()
	sender, e := handshake(a, true)
	if e != nil {
		t.Fatal(e)
	}
	r := <-ch
	if r.e != nil {
		t.Fatal(r.e)
	}
	if sender.code != r.c.code {
		t.Fatal("codes differ")
	}
	return sender, r.c
}
func TestEncryptedRecordsRejectTamperReplayAndWrongDirection(t *testing.T) {
	sender, receiver := channels(t)
	buffer := &memoryConn{}
	sender.conn = buffer
	if e := sender.send(&wire.Transfer{Kind: "clip", Content: "secret plaintext"}); e != nil {
		t.Fatal(e)
	}
	packet := append([]byte{}, buffer.Bytes()...)
	if bytes.Contains(packet, []byte("secret plaintext")) {
		t.Fatal("plaintext leaked")
	}
	receiver.conn = buffer
	if _, e := receiver.receive(); e != nil {
		t.Fatal(e)
	}
	buffer.Write(packet)
	if _, e := receiver.receive(); e == nil {
		t.Fatal("replay accepted")
	}
	for _, change := range []string{"ciphertext", "signature", "sequence", "nonce"} {
		t.Run(change, func(t *testing.T) {
			receiver.rxSeq = 0
			p := &wire.Envelope{}
			if e := readFrame(bytes.NewReader(packet), p, maxFrame); e != nil {
				t.Fatal(e)
			}
			switch change {
			case "ciphertext":
				p.Ciphertext[0] ^= 1
			case "signature":
				p.Signature[0] ^= 1
			case "sequence":
				p.Sequence++
			case "nonce":
				p.Nonce = p.Nonce[:1]
			}
			buffer.Reset()
			if e := writeFrame(buffer, p); e != nil {
				t.Fatal(e)
			}
			if _, e := receiver.receive(); e == nil {
				t.Fatal("modified packet accepted")
			}
		})
	}
	receiver.rxSeq = 0
	buffer.Reset()
	buffer.Write(packet)
	sender.conn = buffer
	if _, e := sender.receive(); e == nil {
		t.Fatal("reflected sender packet accepted")
	}
}
func TestBoundedFramesAndPayloadValidation(t *testing.T) {
	var prefix [4]byte
	binary.BigEndian.PutUint32(prefix[:], uint32(maxFrame+1))
	if e := readFrame(bytes.NewReader(prefix[:]), &wire.Envelope{}, maxFrame); e == nil {
		t.Fatal("oversized frame accepted")
	}
	if e := readFrame(bytes.NewReader([]byte{0, 0}), &wire.Hello{}, 4096); !errors.Is(e, io.ErrUnexpectedEOF) {
		t.Fatal(e)
	}
	good := &wire.Transfer{Kind: "clip", SnipType: "text", Content: "hello", Size: 5}
	if e := validate(good); e != nil {
		t.Fatal(e)
	}
	for _, bad := range []*wire.Transfer{
		{Kind: "clip", SnipType: "link", Content: "javascript:alert(1)", Size: 19},
		{Kind: "clip", SnipType: "image", Image: []byte("not PNG"), Size: 7},
		{Kind: "clip", SnipType: "text", Content: "hello", Size: 4},
		{Kind: "offer", SnipType: "text", Content: "hello", Size: 5},
	} {
		if e := validate(bad); e == nil {
			t.Fatalf("invalid payload accepted: %s", bad.SnipType)
		}
	}
	// Protobuf clones used by callers must not mutate the manager's status.
	m := New(loopback{}, database(t))
	copyStatus := m.Status()
	copyStatus.Phase = "changed"
	if proto.Equal(copyStatus, m.Status()) {
		t.Fatal("status aliases internal state")
	}
}

func TestImageTransferAndCancellation(t *testing.T) {
	ctx := context.Background()
	from, to := database(t), database(t)
	var imageBytes bytes.Buffer
	if err := png.Encode(&imageBytes, image.NewRGBA(image.Rect(0, 0, 4, 3))); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	id := uuid.New()
	clip := snipmodel.Snip{ID: id, Type: snipmodel.SnipTypeImage, Title: "Picture", Content: "Screenshot", ContentHash: "sha256:image", BlobRef: "sha256:image", CreatedAt: now, UpdatedAt: now}
	if err := from.SaveCapturedImage(ctx, clip, imageBytes.Bytes()); err != nil {
		t.Fatal(err)
	}
	sender, receiver := New(loopback{}, from), New(loopback{}, to)
	t.Cleanup(sender.Stop)
	t.Cleanup(receiver.Stop)
	if err := receiver.Receive(); err != nil {
		t.Fatal(err)
	}
	if err := sender.Send(ctx, receiver.Status().Address, id.String()); err != nil {
		t.Fatal(err)
	}
	a, b := phase(t, sender, "verify"), phase(t, receiver, "verify")
	if err := sender.Confirm(a.SessionId, true); err != nil {
		t.Fatal(err)
	}
	if err := receiver.Confirm(b.SessionId, true); err != nil {
		t.Fatal(err)
	}
	phase(t, sender, "completed")
	phase(t, receiver, "completed")
	clips, err := to.ListSnips(ctx, store.SnipQuery{})
	if err != nil || len(clips) != 1 {
		t.Fatal("image not saved", err)
	}
	asset, err := to.GetImageAsset(ctx, clips[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := png.Decode(bytes.NewReader(asset))
	if err != nil || decoded.Bounds() != image.Rect(0, 0, 4, 3) {
		t.Fatal("received asset differs", err)
	}
	if err := receiver.Receive(); err != nil {
		t.Fatal(err)
	}
	if err := sender.Send(ctx, receiver.Status().Address, id.String()); err != nil {
		t.Fatal(err)
	}
	b = phase(t, receiver, "verify")
	receiver.Stop()
	if err := receiver.Confirm(b.SessionId, true); err == nil {
		t.Fatal("canceled session accepted confirmation")
	}
	if receiver.Status().Phase != "idle" {
		t.Fatal("receiver did not stop")
	}
	clips, err = to.ListSnips(ctx, store.SnipQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if len(clips) != 1 {
		t.Fatal("canceled transfer saved another image")
	}
}

func TestHandshakeRejectsUnsignedPeer(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	if err := a.SetDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := b.SetDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := handshake(a, true); done <- err }()
	if err := readFrame(b, &wire.Hello{}, 4096); err != nil {
		t.Fatal(err)
	}
	if err := writeFrame(b, &wire.Hello{Version: 1, ExchangeKey: make([]byte, 32), SigningKey: make([]byte, 32), Random: make([]byte, 32), Signature: make([]byte, 64)}); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err == nil {
		t.Fatal("unsigned handshake accepted")
	}
}

func TestStaleCleanupCannotStopANewerReceiver(t *testing.T) {
	m := New(loopback{}, database(t))
	defer m.Stop()
	if err := m.Receive(); err != nil {
		t.Fatal(err)
	}
	old := m.Status().SessionId
	m.Stop()
	if err := m.Receive(); err != nil {
		t.Fatal(err)
	}
	if err := m.StopSession(old); err == nil {
		t.Fatal("stale cleanup accepted")
	}
	if !m.Status().Receiving {
		t.Fatal("new receiver was canceled by old cleanup")
	}
}
