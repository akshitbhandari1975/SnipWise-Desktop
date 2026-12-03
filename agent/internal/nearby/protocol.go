// Package nearby implements explicit, one-time encrypted copies over a LAN.
package nearby

import (
	"bytes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"

	wire "github.com/snipwise/gen/go/snipwise/nearby/v1"
	"golang.org/x/crypto/chacha20poly1305"
	"google.golang.org/protobuf/proto"
)

const MaxPayload = 10 << 20
const maxFrame = MaxPayload + 65536

var errProtocol = errors.New("nearby: invalid or unauthenticated transfer")

const domain = "snipwise-nearby-v1:"

type channel struct {
	conn         net.Conn
	tx, rx       cipher.AEAD
	private      ed25519.PrivateKey
	peer         ed25519.PublicKey
	transcript   []byte
	txSeq, rxSeq uint64
	sending      bool
	code         string
}

func marshal(message proto.Message) ([]byte, error) {
	return (proto.MarshalOptions{Deterministic: true}).Marshal(message)
}
func writeFrame(w io.Writer, message proto.Message) error {
	data, err := marshal(message)
	if err != nil {
		return err
	}
	if len(data) > maxFrame {
		return errProtocol
	}
	var prefix [4]byte
	binary.BigEndian.PutUint32(prefix[:], uint32(len(data)))
	if _, err = io.Copy(w, bytes.NewReader(prefix[:])); err != nil {
		return err
	}
	_, err = io.Copy(w, bytes.NewReader(data))
	return err
}
func readFrame(r io.Reader, message proto.Message, max int) error {
	var prefix [4]byte
	if _, err := io.ReadFull(r, prefix[:]); err != nil {
		return err
	}
	size := int(binary.BigEndian.Uint32(prefix[:]))
	if size <= 0 || size > max {
		return errProtocol
	}
	data := make([]byte, size)
	if _, err := io.ReadFull(r, data); err != nil {
		return err
	}
	return proto.Unmarshal(data, message)
}
func helloBytes(h *wire.Hello) []byte {
	copyHello := proto.Clone(h).(*wire.Hello)
	copyHello.Signature = nil
	data, err := marshal(copyHello)
	if err != nil {
		return nil
	}
	return append([]byte(domain+"hello:"), data...)
}
func handshake(conn net.Conn, sending bool) (*channel, error) {
	exchange, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	random := make([]byte, 32)
	if _, err = rand.Read(random); err != nil {
		return nil, err
	}
	hello := &wire.Hello{Version: 1, ExchangeKey: exchange.PublicKey().Bytes(), SigningKey: public, Random: random}
	hello.Signature = ed25519.Sign(private, helloBytes(hello))
	peer := &wire.Hello{}
	if sending {
		if err = writeFrame(conn, hello); err == nil {
			err = readFrame(conn, peer, 4096)
		}
	} else {
		if err = readFrame(conn, peer, 4096); err == nil {
			err = writeFrame(conn, hello)
		}
	}
	if err != nil {
		return nil, err
	}
	if peer.Version != 1 || len(peer.SigningKey) != 32 || len(peer.ExchangeKey) != 32 || len(peer.Random) != 32 || !ed25519.Verify(peer.SigningKey, helloBytes(peer), peer.Signature) {
		return nil, errProtocol
	}
	key, err := ecdh.X25519().NewPublicKey(peer.ExchangeKey)
	if err != nil {
		return nil, errProtocol
	}
	secret, err := exchange.ECDH(key)
	if err != nil {
		return nil, errProtocol
	}
	first, second := helloBytes(hello), helloBytes(peer)
	if !sending {
		first, second = second, first
	}
	transcript := binary.BigEndian.AppendUint32(nil, uint32(len(first)))
	transcript = append(transcript, first...)
	transcript = binary.BigEndian.AppendUint32(transcript, uint32(len(second)))
	transcript = append(transcript, second...)
	sum := sha256.Sum256(transcript)
	derive := func(label string) ([]byte, error) { return hkdf.Key(sha256.New, secret, sum[:], domain+label, 32) }
	sendKey, err := derive("sender")
	if err != nil {
		return nil, err
	}
	receiveKey, err := derive("receiver")
	if err != nil {
		return nil, err
	}
	sas, err := derive("verify")
	if err != nil {
		return nil, err
	}
	if !sending {
		sendKey, receiveKey = receiveKey, sendKey
	}
	tx, err := chacha20poly1305.NewX(sendKey)
	if err != nil {
		return nil, err
	}
	rx, err := chacha20poly1305.NewX(receiveKey)
	if err != nil {
		return nil, err
	}
	value := binary.BigEndian.Uint32(sas[:4]) % 100000000
	return &channel{conn: conn, tx: tx, rx: rx, private: private, peer: peer.SigningKey, transcript: sum[:], sending: sending, code: fmt.Sprintf("%04d %04d", value/10000, value%10000)}, nil
}
func (c *channel) aad(seq uint64, sending bool) []byte {
	data := append([]byte(domain), c.transcript...)
	if sending {
		data = append(data, 1)
	} else {
		data = append(data, 0)
	}
	return binary.BigEndian.AppendUint64(data, seq)
}
func (c *channel) send(message *wire.Transfer) error {
	plain, err := marshal(message)
	if err != nil {
		return err
	}
	nonce := make([]byte, c.tx.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return err
	}
	aad := c.aad(c.txSeq, c.sending)
	encrypted := c.tx.Seal(nil, nonce, plain, aad)
	signed := append(append(append([]byte{}, aad...), nonce...), encrypted...)
	packet := &wire.Envelope{Nonce: nonce, Ciphertext: encrypted, Signature: ed25519.Sign(c.private, signed), Sequence: c.txSeq}
	if err = writeFrame(c.conn, packet); err == nil {
		c.txSeq++
	}
	return err
}
func (c *channel) receive() (*wire.Transfer, error) {
	packet := &wire.Envelope{}
	if err := readFrame(c.conn, packet, maxFrame); err != nil {
		return nil, err
	}
	if packet.Sequence != c.rxSeq || len(packet.Nonce) != c.rx.NonceSize() {
		return nil, errProtocol
	}
	aad := c.aad(c.rxSeq, !c.sending)
	signed := append(append(append([]byte{}, aad...), packet.Nonce...), packet.Ciphertext...)
	if !ed25519.Verify(c.peer, signed, packet.Signature) {
		return nil, errProtocol
	}
	plain, err := c.rx.Open(nil, packet.Nonce, packet.Ciphertext, aad)
	if err != nil {
		return nil, errProtocol
	}
	result := &wire.Transfer{}
	if err = proto.Unmarshal(plain, result); err != nil {
		return nil, errProtocol
	}
	c.rxSeq++
	return result, nil
}
