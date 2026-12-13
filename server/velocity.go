package server

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
)

// Velocity modern forwarding (player-info-forwarding-mode = "modern").
// Velocity authenticates the player and, during login, sends the client's IP and profile in a
// signed plugin message. With Floodgate on Velocity, Bedrock players arrive with their Floodgate
// UUID and name.

const (
	velocityChannel        = "velocity:player_info"
	velocityModernDefault  = 1
	velocityModernMaxKnown = 4 // MODERN_LAZY_SESSION; versions 2 and 3 only append a key, the start is the same
)

var errNotFromVelocity = errors.New("no forwarding data from Velocity")

type forwarder struct {
	secret []byte
}

// login asks for the forwarding data and returns the verified profile and the client's IP.
func (f *forwarder) login(c *Conn, v *version) (*profile, string, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return nil, "", err
	}
	msgID := int32(binary.BigEndian.Uint32(b[:]) & 0x7fffffff)
	c.send(packet(v.loginID("minecraft:custom_query"), body(func(w *writer) {
		w.varint(msgID)
		w.str(velocityChannel)
		w.u8(velocityModernDefault) // no chat keys are needed, so ask for the first version
	})))

	id, data, err := c.readPacket()
	if err != nil {
		return nil, "", err
	}
	if id != v.loginServerID("minecraft:custom_query_answer") {
		return nil, "", fmt.Errorf("expected login plugin response, got 0x%02x", id)
	}
	r := newReader(data)
	if r.varint() != msgID || r.err != nil {
		return nil, "", errors.New("message id does not match")
	}
	if !r.bool() || r.err != nil {
		return nil, "", errNotFromVelocity // a vanilla client answers an unknown channel with false
	}
	return f.parse(r.rest())
}

// parse reads forwarding data: a 32-byte HMAC-SHA256 signature followed by the data.
func (f *forwarder) parse(data []byte) (*profile, string, error) {
	if len(data) < sha256.Size {
		return nil, "", errors.New("forwarding data too short")
	}
	mac := hmac.New(sha256.New, f.secret)
	mac.Write(data[sha256.Size:])
	if !hmac.Equal(mac.Sum(nil), data[:sha256.Size]) {
		return nil, "", errors.New("forwarding data signature does not match (different forwarding secret?)")
	}
	r := newReader(data[sha256.Size:])
	if v := r.varint(); r.err == nil && (v < velocityModernDefault || v > velocityModernMaxKnown) {
		return nil, "", fmt.Errorf("unsupported forwarding version %d", v)
	}
	addr := r.str()
	p := &profile{uuid: r.uuid()}
	p.name = r.str()
	p.props = readProperties(r)
	if r.err != nil {
		return nil, "", errors.New("malformed forwarding data")
	}
	if len(p.name) == 0 || len(p.name) > 16 {
		return nil, "", errors.New("invalid name in forwarding data")
	}
	return p, addr, nil
}

func readProperties(r *reader) []property {
	n := int(r.varint())
	if r.err != nil || n < 0 || n > 64 {
		r.fail()
		return nil
	}
	props := make([]property, 0, n)
	for range n {
		p := property{Name: r.str(), Value: r.str()}
		if r.bool() {
			s := r.str()
			p.Signature = &s
		}
		if r.err != nil {
			return nil
		}
		props = append(props, p)
	}
	return props
}
