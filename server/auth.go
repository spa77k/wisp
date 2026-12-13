package server

import (
	"bufio"
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"time"
)

// Mojang (Microsoft account) authentication: the server asks for encryption, the client registers
// the join with the session server, and the server checks it with hasJoined. 26.2 and 26.3 use the
// RSA key exchange; 26.4 replaced it with an X25519 key exchange and an "apply options" round.

const defaultSessionServer = "https://sessionserver.mojang.com"

type property struct {
	Name      string  `json:"name"`
	Value     string  `json:"value"`
	Signature *string `json:"signature,omitempty"`
}

type profile struct {
	uuid  UUID
	name  string
	props []property
}

type authenticator struct {
	key     *rsa.PrivateKey
	pubDER  []byte
	xkey    *ecdh.PrivateKey
	xpub    []byte // X.509 encoding of xkey's public key, as the client expects it
	session string
	client  *http.Client
}

func newAuthenticator(session string) (*authenticator, error) {
	key, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		return nil, err
	}
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return nil, err
	}
	xkey, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	// SubjectPublicKeyInfo for an X25519 key: the fixed header and the 32 raw bytes.
	xpub := append([]byte{0x30, 0x2a, 0x30, 0x05, 0x06, 0x03, 0x2b, 0x65, 0x6e, 0x03, 0x21, 0x00}, xkey.PublicKey().Bytes()...)
	return &authenticator{key: key, pubDER: der, xkey: xkey, xpub: xpub, session: session, client: &http.Client{Timeout: 10 * time.Second}}, nil
}

// login turns on encryption and returns the profile Mojang confirms.
func (a *authenticator) login(c *Conn, v *version, name string) (*profile, error) {
	if v.protocol >= 778 {
		return a.loginX25519(c, v, name)
	}
	return a.loginRSA(c, v, name)
}

func (a *authenticator) loginRSA(c *Conn, v *version, name string) (*profile, error) {
	token := make([]byte, 4)
	if _, err := rand.Read(token); err != nil {
		return nil, err
	}
	c.send(packet(v.loginID(v.encryptionRequestName()), body(func(w *writer) {
		w.str("") // server id (empty for current clients)
		w.varint(int32(len(a.pubDER)))
		w.b = append(w.b, a.pubDER...)
		w.varint(int32(len(token)))
		w.b = append(w.b, token...)
		w.bool(true) // should authenticate
	})))

	id, data, err := c.readPacket()
	if err != nil {
		return nil, err
	}
	if id != v.loginServerID("minecraft:key") {
		return nil, fmt.Errorf("expected encryption response, got 0x%02x", id)
	}
	r := newReader(data)
	encSecret := r.bytes()
	encToken := r.bytes()
	if r.err != nil {
		return nil, r.err
	}
	secret, err := rsa.DecryptPKCS1v15(nil, a.key, encSecret)
	if err != nil || len(secret) != 16 {
		return nil, errors.New("cannot decrypt the shared secret")
	}
	gotToken, err := rsa.DecryptPKCS1v15(nil, a.key, encToken)
	if err != nil || subtle.ConstantTimeCompare(gotToken, token) != 1 {
		return nil, errors.New("verify token does not match")
	}
	if err := c.enableEncryption(secret); err != nil {
		return nil, err
	}
	return a.hasJoined(name, serverHash(secret, a.pubDER))
}

// The login key exchange of 26.4. The server is peer A, the client peer B; Minestom's
// SessionKeyExchange describes the derivation, and this follows it exactly.

var hkdfSalt = func() []byte {
	b := make([]byte, 24)
	binary.BigEndian.PutUint64(b[0:], 3195254534265565831)
	binary.BigEndian.PutUint64(b[8:], 8302438179253405948)
	binary.BigEndian.PutUint64(b[16:], 6794457759077931664)
	return b
}()

const base32Hex = "0123456789ABCDEFGHIJKLMNOPQRSTUV"

func (a *authenticator) loginX25519(c *Conn, v *version, name string) (*profile, error) {
	var saltBytes [8]byte
	if _, err := rand.Read(saltBytes[:]); err != nil {
		return nil, err
	}
	salt := int64(binary.BigEndian.Uint64(saltBytes[:]))
	c.send(packet(v.loginID(v.encryptionRequestName()), body(func(w *writer) {
		w.i64(salt)
		w.str("") // server name
		w.varint(int32(len(a.xpub)))
		w.b = append(w.b, a.xpub...)
		w.bool(true) // should authenticate
	})))

	id, data, err := c.readPacket()
	if err != nil {
		return nil, err
	}
	if id != v.loginServerID("minecraft:key") {
		return nil, fmt.Errorf("expected encryption response, got 0x%02x", id)
	}
	r := newReader(data)
	clientPub := r.bytes()
	signature := r.raw(32)
	if r.err != nil || len(clientPub) != 44 {
		return nil, errors.New("malformed encryption response")
	}
	clientKey, err := ecdh.X25519().NewPublicKey(clientPub[12:])
	if err != nil {
		return nil, errors.New("the client key is not X25519")
	}
	shared, err := a.xkey.ECDH(clientKey)
	if err != nil {
		return nil, err
	}

	peers := "a=;b=" + name
	params := peers + ";protocol=" + fmt.Sprint(v.protocol)
	extractSalt := append(append([]byte{}, saltBytes[:]...), hkdfSalt...)
	prk, err := hkdf.Extract(sha256.New, shared, extractSalt)
	if err != nil {
		return nil, err
	}
	derive := func(info string, n int) []byte {
		k, err := hkdf.Expand(sha256.New, prk, info, n)
		if err != nil {
			panic(err)
		}
		return k
	}
	serverToClient := derive("a_to_b;"+params, 16)
	clientToServer := derive("b_to_a;"+params, 16)
	authKey := derive("authenticate;"+peers, 32)
	integrityKey := derive("verify;"+peers, 32)

	// The client proves it derived the same keys by sending an HMAC of the exchange.
	mac := hmac.New(sha256.New, integrityKey)
	var num [4]byte
	binary.BigEndian.PutUint32(num[:], uint32(v.protocol))
	mac.Write(num[:])
	mac.Write([]byte{'+'})
	var saltBE [8]byte
	binary.BigEndian.PutUint64(saltBE[:], uint64(salt))
	mac.Write(saltBE[:])
	mac.Write([]byte{'+'})
	mac.Write([]byte{1}) // authenticate
	mac.Write([]byte{'+'})
	mac.Write([]byte("")) // server name
	mac.Write([]byte{'+'})
	mac.Write(a.xpub)
	mac.Write([]byte{'+'})
	mac.Write([]byte(name))
	mac.Write([]byte{'+'})
	mac.Write(clientPub)
	if !hmac.Equal(mac.Sum(nil), signature) {
		return nil, errors.New("the key exchange signature does not match")
	}

	// The server id for hasJoined is a base32 digest of both public keys.
	am := hmac.New(sha256.New, authKey)
	am.Write(a.xpub)
	am.Write([]byte{'+'})
	am.Write(clientPub)
	digest := am.Sum(nil)
	var serverID []byte
	for i := 0; i < 25; i += 5 {
		var group uint64
		for j := 0; j < 5; j++ {
			group = group<<8 | uint64(digest[i+j])
		}
		for shift := 35; shift >= 0; shift -= 5 {
			serverID = append(serverID, base32Hex[(group>>uint(shift))&31])
		}
	}
	prof, err := a.hasJoined(name, string(serverID))
	if err != nil {
		return nil, err
	}

	// The IVs come from a Java Random seeded with the signature hash.
	rnd := newJavaRandom(javaHash(signature))
	serverIV := make([]byte, 16)
	clientIV := make([]byte, 16)
	rnd.nextBytes(serverIV)
	rnd.nextBytes(clientIV)
	enc, err := newCFB8(serverToClient, serverIV, false)
	if err != nil {
		return nil, err
	}
	dec, err := newCFB8(clientToServer, clientIV, true)
	if err != nil {
		return nil, err
	}

	// The client enables encryption after this round trip; everything after is encrypted.
	c.send(packet(v.loginID("minecraft:apply_options"), body(func(w *writer) { w.u8(1) })))
	if id, _, err = c.readPacket(); err != nil || id != v.loginServerID("minecraft:options_applied") {
		return nil, errors.New("the client did not apply the encryption option")
	}
	c.enableCiphers(enc, dec)
	return prof, nil
}

func (a *authenticator) hasJoined(name, hash string) (*profile, error) {
	u := a.session + "/session/minecraft/hasJoined?username=" + url.QueryEscape(name) + "&serverId=" + url.QueryEscape(hash)
	resp, err := a.client.Get(u)
	if err != nil {
		return nil, fmt.Errorf("session server: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("session server answered %d (not authenticated)", resp.StatusCode)
	}
	var res struct {
		ID         string     `json:"id"`
		Name       string     `json:"name"`
		Properties []property `json:"properties"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, fmt.Errorf("session server response: %w", err)
	}
	raw, err := hex.DecodeString(res.ID)
	if err != nil || len(raw) != 16 || res.Name == "" || len(res.Name) > 16 {
		return nil, errors.New("invalid session server response")
	}
	p := &profile{name: res.Name, props: res.Properties}
	copy(p.uuid[:], raw)
	return p, nil
}

// serverHash is Minecraft's SHA-1 hex digest (negative values are signed).
func serverHash(secret, pubDER []byte) string {
	h := sha1.New()
	h.Write(secret)
	h.Write(pubDER)
	return minecraftHex(h.Sum(nil))
}

func minecraftHex(sum []byte) string {
	n := new(big.Int).SetBytes(sum)
	if sum[0]&0x80 != 0 {
		n.Sub(n, new(big.Int).Lsh(big.NewInt(1), uint(len(sum)*8)))
	}
	return n.Text(16)
}

// ---- java.util.Random, for the 26.4 key exchange IVs ----

type javaRandom struct{ seed int64 }

func newJavaRandom(seed int32) *javaRandom {
	r := &javaRandom{}
	r.seed = (int64(seed) ^ 0x5DEECE66D) & (1<<48 - 1)
	return r
}

func (r *javaRandom) next(bits uint) int32 {
	r.seed = (r.seed*0x5DEECE66D + 0xB) & (1<<48 - 1)
	return int32(uint64(r.seed) >> (48 - bits))
}

func (r *javaRandom) nextBytes(b []byte) {
	for i := 0; i < len(b); {
		for v, n := r.next(32), min(len(b)-i, 4); n > 0; n-- {
			b[i] = byte(v)
			v >>= 8
			i++
		}
	}
}

func javaHash(b []byte) int32 {
	var h int32 = 1
	for _, v := range b {
		h = 31*h + int32(int8(v))
	}
	return h
}

// ---- AES-128 CFB8 (key and IV as given) ----

type cfb8 struct {
	b       cipher.Block
	sr      []byte // shift register: sr[off:off+16] is the current value (kept long to avoid copying on every shift)
	off     int
	decrypt bool
	tmp     [aes.BlockSize]byte
}

func newCFB8(key, iv []byte, decrypt bool) (*cfb8, error) {
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	sr := make([]byte, aes.BlockSize*64)
	copy(sr, iv)
	return &cfb8{b: b, sr: sr, decrypt: decrypt}, nil
}

func (x *cfb8) XORKeyStream(dst, src []byte) {
	for i := range src {
		x.b.Encrypt(x.tmp[:], x.sr[x.off:x.off+aes.BlockSize])
		c := src[i] ^ x.tmp[0]
		var fb byte
		if x.decrypt {
			fb = src[i]
		} else {
			fb = c
		}
		dst[i] = c
		// shift the register by one byte (compacting only when the end is reached)
		if x.off+aes.BlockSize >= len(x.sr) {
			copy(x.sr, x.sr[x.off+1:x.off+aes.BlockSize])
			x.off = 0
		} else {
			x.off++
		}
		x.sr[x.off+aes.BlockSize-1] = fb
	}
}

// enableEncryption encrypts all further reads and writes with secret as key and IV.
func (c *Conn) enableEncryption(secret []byte) error {
	enc, err := newCFB8(secret, secret, false)
	if err != nil {
		return err
	}
	dec, err := newCFB8(secret, secret, true)
	if err != nil {
		return err
	}
	c.enableCiphers(enc, dec)
	return nil
}

func (c *Conn) enableCiphers(enc, dec *cfb8) {
	c.br = bufio.NewReaderSize(cipher.StreamReader{S: dec, R: c.br}, 4096)
	c.enc.Store(enc)
}

func (r *reader) bytes() []byte {
	n := int(r.varint())
	if r.err != nil || n < 0 || r.off+n > len(r.b) {
		r.fail()
		return nil
	}
	v := bytes.Clone(r.b[r.off : r.off+n])
	r.off += n
	return v
}

// raw reads exactly n bytes, as a fixed-size field is encoded.
func (r *reader) raw(n int) []byte {
	if r.err != nil || n < 0 || r.off+n > len(r.b) {
		r.fail()
		return nil
	}
	v := bytes.Clone(r.b[r.off : r.off+n])
	r.off += n
	return v
}
