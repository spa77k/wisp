package server

import (
	"bytes"
	"testing"
)

func TestPlainText(t *testing.T) {
	cases := []struct {
		c    Component
		want string
	}{
		{Text("hi"), "hi"},
		{Translate("chat.type.text", Text("Alex"), Text("hello")), "<Alex> hello"},
		{Translate("commands.list.players", 2, 20, "A, B"), "There are 2 of a max of 20 players online: A, B"},
		{Translate("unknown.key"), "unknown.key"},
		{Component{"translate": "unknown.key", "fallback": "Fallback %s", "with": []any{Text("x")}}, "Fallback x"},
		{Component{"text": "a", "extra": []any{"b", Text("c")}}, "abc"},
		{Component{"text": "a", "extra": []Component{Text("b"), Text("c")}}, "abc"},
		{Component{"translate": "chat.type.text", "with": []Component{Text("Alex"), Text("hi")}}, "<Alex> hi"},
	}
	for _, c := range cases {
		if got := c.c.PlainText(); got != c.want {
			t.Errorf("%v: %q, want %q", c.c, got, c.want)
		}
	}
	if got := formatTranslation("%2$s %1$s %%", []any{Text("a"), Text("b")}); got != "b a %" {
		t.Errorf("positional: %q", got)
	}
}

func TestParseComponent(t *testing.T) {
	for in, want := range map[string]string{
		`{"text":"hi","color":"gold"}`: "hi",
		`"plain"`:                      "plain",
		`["a",{"text":"b"}]`:           "ab",
		`{"translate":"chat.type.announcement","with":["Rcon","x"]}`: "[Rcon] x",
	} {
		c, err := ParseComponent(in)
		if err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		if got := c.PlainText(); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
		c.nbt() // must not panic
	}
	if _, err := ParseComponent(`{"text":`); err == nil {
		t.Error("accepted broken JSON")
	}
}

// readNBT decodes the subset of NBT the server writes, for checking the encoder.
func readNBT(r *reader, tag byte) any {
	switch tag {
	case tagByte:
		return r.u8() != 0
	case tagInt:
		return r.i32()
	case tagDouble:
		return r.f64()
	case tagString:
		n := int(uint16(r.i16()))
		s := string(r.b[r.off : r.off+n])
		r.off += n
		return s
	case tagList:
		et := r.u8()
		n := int(r.i32())
		out := make([]any, n)
		for i := range out {
			out[i] = readNBT(r, et)
		}
		return out
	case tagCompound:
		m := map[string]any{}
		for {
			t := r.u8()
			if t == tagEnd || r.err != nil {
				return m
			}
			name := readNBT(r, tagString).(string)
			m[name] = readNBT(r, t)
		}
	}
	panic("unexpected tag")
}

func TestComponentNBT(t *testing.T) {
	c, _ := ParseComponent(`{"text":"x","bold":true,"extra":["a",{"text":"b"}],"with":[1,2.5]}`)
	b := c.nbt()
	r := newReader(b)
	if r.u8() != tagCompound {
		t.Fatal("root is not a compound")
	}
	m := readNBT(r, tagCompound).(map[string]any)
	if r.off != len(b) {
		t.Fatalf("%d bytes left", len(b)-r.off)
	}
	if m["text"] != "x" || m["bold"] != true {
		t.Fatalf("fields: %v", m)
	}
	extra := m["extra"].([]any) // mixed list: strings become compounds
	if extra[0].(map[string]any)["text"] != "a" || extra[1].(map[string]any)["text"] != "b" {
		t.Fatalf("extra: %v", extra)
	}
	with := m["with"].([]any) // mixed numbers: the int becomes a compound too
	if len(with) != 2 {
		t.Fatalf("with: %v", with)
	}
}

func TestModifiedUTF8(t *testing.T) {
	w := newWriter()
	nbtString(w, "a\x00é😀")
	want := []byte{0, 11, 'a', 0xc0, 0x80, 0xc3, 0xa9, 0xed, 0xa0, 0xbd, 0xed, 0xb8, 0x80}
	if !bytes.Equal(w.b, want) {
		t.Fatalf("% x\nwant % x", w.b, want)
	}
}

// TestComponentListNBT writes a []Component the way a []any of the same components is written.
func TestComponentListNBT(t *testing.T) {
	a := Component{"text": "a", "extra": []Component{Text("b"), Text("c")}}
	b := Component{"text": "a", "extra": []any{Text("b"), Text("c")}}
	if !bytes.Equal(a.nbt(), b.nbt()) {
		t.Fatalf("[]Component nbt %x, []any nbt %x", a.nbt(), b.nbt())
	}
	if got := (Component{"extra": []Component{Text("x")}}).PlainText(); got != "x" {
		t.Fatalf("plain %q", got)
	}
}
