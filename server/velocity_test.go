package server

import (
	"bufio"
	"crypto/hmac"
	"crypto/sha256"
	"net"
	"strings"
	"testing"
)

// velocityData builds forwarding data the way Velocity's PlayerDataForwarding.createForwardingData does.
func velocityData(secret []byte, version int32, addr string, p *profile) []byte {
	w := newWriter()
	w.varint(version)
	w.str(addr)
	w.uuid(p.uuid)
	w.str(p.name)
	writeProperties(w, p.props)
	mac := hmac.New(sha256.New, secret)
	mac.Write(w.b)
	return append(mac.Sum(nil), w.b...)
}

func TestVelocityParse(t *testing.T) {
	sig := "sig"
	want := &profile{
		uuid:  UUID{0, 0, 0, 0, 0, 0, 0, 0, 0, 9, 0, 0, 0, 0, 1, 2}, // a Floodgate UUID (zero high half, XUID low half)
		name:  ".BedrockUser",
		props: []property{{Name: "textures", Value: "v"}, {Name: "x", Value: "y", Signature: &sig}},
	}
	f := &forwarder{secret: []byte("secret")}
	for _, v := range []int32{1, 4} {
		p, addr, err := f.parse(velocityData(f.secret, v, "203.0.113.5", want))
		if err != nil {
			t.Fatalf("version %d: %v", v, err)
		}
		if addr != "203.0.113.5" || p.uuid != want.uuid || p.name != want.name || len(p.props) != 2 ||
			p.props[0].Signature != nil || p.props[1].Signature == nil || *p.props[1].Signature != sig {
			t.Fatalf("version %d: %+v %s", v, p, addr)
		}
	}

	bad := velocityData([]byte("other"), 1, "203.0.113.5", want)
	if _, _, err := f.parse(bad); err == nil {
		t.Error("accepted data signed with another secret")
	}
	tampered := velocityData(f.secret, 1, "203.0.113.5", want)
	tampered[len(tampered)-1] ^= 1
	if _, _, err := f.parse(tampered); err == nil {
		t.Error("accepted tampered data")
	}
	if _, _, err := f.parse(velocityData(f.secret, 9, "203.0.113.5", want)); err == nil {
		t.Error("accepted an unknown version")
	}
	kana := &profile{name: "." + strings.Repeat("あ", 15)} // 16 characters, 46 bytes
	if p, _, err := f.parse(velocityData(f.secret, 1, "203.0.113.5", kana)); err != nil || p.name != kana.name {
		t.Errorf("a 16-character Japanese name: %+v %v", p, err)
	}
	for _, name := range []string{"", "abcdefghijklmnopq", strings.Repeat("あ", 17)} {
		if _, _, err := f.parse(velocityData(f.secret, 1, "203.0.113.5", &profile{name: name})); err == nil {
			t.Errorf("accepted the name %q", name)
		}
	}
}

// answerPluginRequest plays the other side (Velocity or a vanilla client).
func answerPluginRequest(t *testing.T, nc net.Conn, reply func(msgID int32) []byte) {
	t.Helper()
	c := &Conn{nc: nc, br: bufio.NewReader(nc)}
	id, data, err := c.readPacket()
	if err != nil || id != 0x04 {
		t.Errorf("no login plugin request: 0x%02x %v", id, err)
		return
	}
	r := newReader(data)
	msgID := r.varint()
	if ch := r.str(); ch != velocityChannel {
		t.Errorf("channel %q", ch)
	}
	nc.Write(reply(msgID))
}

func TestVelocityLogin(t *testing.T) {
	f := &forwarder{secret: []byte("secret")}
	want := &profile{uuid: OfflineUUID("Steve"), name: "Steve"}

	cases := []struct {
		name  string
		reply func(msgID int32) []byte
		ok    bool
	}{
		{"Velocity", func(id int32) []byte {
			return packet(0x02, body(func(w *writer) {
				w.varint(id)
				w.bool(true)
				w.b = append(w.b, velocityData(f.secret, 1, "198.51.100.7", want)...)
			}))
		}, true},
		{"direct client", func(id int32) []byte {
			return packet(0x02, body(func(w *writer) { w.varint(id); w.bool(false) }))
		}, false},
		{"wrong message id", func(id int32) []byte {
			return packet(0x02, body(func(w *writer) {
				w.varint(id + 1)
				w.bool(true)
				w.b = append(w.b, velocityData(f.secret, 1, "198.51.100.7", want)...)
			}))
		}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, b := net.Pipe()
			defer a.Close()
			defer b.Close()
			c := newConn(a)
			defer c.close()
			go answerPluginRequest(t, b, tc.reply)
			p, addr, err := f.login(c, defaultVersion)
			if !tc.ok {
				if err == nil {
					t.Fatal("let it through")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if p.name != "Steve" || p.uuid != want.uuid || addr != "198.51.100.7" {
				t.Fatalf("%+v %s", p, addr)
			}
		})
	}
}
