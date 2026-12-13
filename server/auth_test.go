package server

import (
	"bytes"
	"crypto/aes"
	"crypto/rand"
	"crypto/sha1"
	"encoding/hex"
	"testing"
)

func TestMinecraftHex(t *testing.T) {
	for name, want := range map[string]string{
		"Notch": "4ed1f46bbe04bc756bcb17c0c7ce3e4632f06a48",
		"jeb_":  "-7c9d5b0044c130109a5d7b5fb5c317c02b4e28c1",
		"simon": "88e16a1019277b15d58faf0541e11910eb756f6",
	} {
		sum := sha1.Sum([]byte(name))
		if got := minecraftHex(sum[:]); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
}

func mustHex(s string) []byte {
	b, err := hex.DecodeString(s)
	if err != nil {
		panic(err)
	}
	return b
}

// NIST SP 800-38A F.3.7 / F.3.8（CFB8-AES128）
func TestCFB8Vector(t *testing.T) {
	key := mustHex("2b7e151628aed2a6abf7158809cf4f3c")
	iv := mustHex("000102030405060708090a0b0c0d0e0f")
	pt := mustHex("6bc1bee22e409f96e93d7e117393172aae2d")
	ct := mustHex("3b79424c9c0dd436bace9e0ed4586a4f32b9")
	for _, decrypt := range []bool{false, true} {
		x, err := newCFB8(key, iv, decrypt)
		if err != nil {
			t.Fatal(err)
		}
		copy(x.sr, iv)
		src, want := pt, ct
		if decrypt {
			src, want = ct, pt
		}
		got := make([]byte, len(src))
		x.XORKeyStream(got, src)
		if !bytes.Equal(got, want) {
			t.Errorf("decrypt=%v: %x, want %x", decrypt, got, want)
		}
	}
}

// naiveCFB8 shifts the register on every byte.
func naiveCFB8(key, iv, src []byte, decrypt bool) []byte {
	b, _ := aes.NewCipher(key)
	sr := bytes.Clone(iv)
	var tmp [16]byte
	out := make([]byte, len(src))
	for i, v := range src {
		b.Encrypt(tmp[:], sr)
		out[i] = v ^ tmp[0]
		fb := out[i]
		if decrypt {
			fb = v
		}
		copy(sr, sr[1:])
		sr[15] = fb
	}
	return out
}

// Long input fed in uneven pieces, across the register compaction, matches the naive version and round-trips.
func TestCFB8Long(t *testing.T) {
	key := make([]byte, 16)
	rand.Read(key)
	pt := make([]byte, 10000)
	rand.Read(pt)
	want := naiveCFB8(key, key, pt, false)

	enc, _ := newCFB8(key, key, false)
	dec, _ := newCFB8(key, key, true)
	got := bytes.Clone(pt)
	back := make([]byte, len(pt))
	for off, step := 0, 1; off < len(pt); off, step = off+step, step%997+7 {
		end := min(off+step, len(pt))
		enc.XORKeyStream(got[off:end], got[off:end]) // in place, as writeLoop does
		dec.XORKeyStream(back[off:end], got[off:end])
	}
	if !bytes.Equal(got, want) {
		t.Fatal("ciphertext differs from the naive version")
	}
	if !bytes.Equal(back, pt) {
		t.Fatal("decryption does not restore the input")
	}
}

// java.util.Random, as the 26.4 key exchange uses it for the IVs.
func TestJavaRandom(t *testing.T) {
	cases := []struct {
		seed int32
		want string
	}{
		{12345, "d6209f5c31b3618322a9d8ee7807c8ea"},
		{-99, "af470147065e89260b8a3913e9c1c13e"},
	}
	for _, c := range cases {
		b := make([]byte, 16)
		newJavaRandom(c.seed).nextBytes(b)
		if got := hex.EncodeToString(b); got != c.want {
			t.Errorf("Random(%d) = %s, want %s", c.seed, got, c.want)
		}
	}
	if got := javaHash([]byte{1, 2, 3}); got != 30817 {
		t.Errorf("Arrays.hashCode = %d, want 30817", got)
	}
}
