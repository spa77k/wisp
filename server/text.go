package server

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Component is a chat text component in its JSON form
// (for example {"text": "hi", "color": "yellow"}).
// Players receive it as network NBT; the console, RCON and the log get PlainText.
type Component map[string]any

// sameComponent reports whether two components look the same to a client: they hold the same
// values (numbers compare by value, as they encode). A value of a type components do not hold
// counts as different from everything.
func sameComponent(a, b Component) bool {
	if len(a) == 0 || len(b) == 0 {
		return len(a) == 0 && len(b) == 0
	}
	return sameMap(a, b)
}

func sameMap(a, b map[string]any) bool {
	if len(a) != len(b) {
		return false
	}
	for k, va := range a {
		vb, ok := b[k]
		if !ok || !sameValue(va, vb) {
			return false
		}
	}
	return true
}

func sameValue(a, b any) bool {
	if ma, ok := asMap(a); ok {
		mb, ok := asMap(b)
		return ok && sameMap(ma, mb)
	}
	switch x := a.(type) {
	case nil:
		return b == nil
	case string:
		y, ok := b.(string)
		return ok && x == y
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !sameValue(x[i], y[i]) {
				return false
			}
		}
		return true
	case []Component:
		y, ok := b.([]Component)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !sameComponent(x[i], y[i]) {
				return false
			}
		}
		return true
	}
	x, okA := number(a)
	y, okB := number(b)
	return okA && okB && x == y
}

func asMap(v any) (map[string]any, bool) {
	switch m := v.(type) {
	case Component:
		return m, true
	case map[string]any:
		return m, true
	}
	return nil, false
}

func number(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int32:
		return float64(n), true
	case int64:
		return float64(n), true
	case float32:
		return float64(n), true
	case float64:
		return n, true
	}
	return 0, false
}

// cloneComponent copies a component deeply, so that later changes to the given one's maps
// and lists do not change the copy.
func cloneComponent(c Component) Component {
	if c == nil {
		return nil
	}
	return cloneValue(c).(Component)
}

func cloneValue(v any) any {
	switch x := v.(type) {
	case Component:
		out := make(Component, len(x))
		for k, e := range x {
			out[k] = cloneValue(e)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = cloneValue(e)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = cloneValue(e)
		}
		return out
	case []Component:
		out := make([]Component, len(x))
		for i, e := range x {
			out[i] = cloneComponent(e)
		}
		return out
	}
	return v
}

// Text is a literal text component.
func Text(s string) Component { return Component{"text": s} }

// Translate is a translatable component. Clients show it in their own language.
// Each arg is a Component or is formatted with fmt.Sprint.
func Translate(key string, args ...any) Component {
	c := Component{"translate": key}
	if len(args) > 0 {
		with := make([]any, len(args))
		for i, a := range args {
			if ac, ok := a.(Component); ok {
				with[i] = ac
			} else {
				with[i] = Text(fmt.Sprint(a))
			}
		}
		c["with"] = with
	}
	return c
}

// With returns a copy of c with key set to v (for example "color", "bold" or "extra").
func (c Component) With(key string, v any) Component {
	out := make(Component, len(c)+1)
	for k, val := range c {
		out[k] = val
	}
	out[key] = v
	return out
}

// Color returns a copy of c in the named color ("red", "yellow", "#ff8800", ...).
func (c Component) Color(color string) Component { return c.With("color", color) }

// ParseComponent reads a component from JSON, as /tellraw takes it.
// A JSON string or array is wrapped in a component.
func ParseComponent(s string) (Component, error) {
	var v any
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return toComponent(normalizeJSON(v)), nil
}

func normalizeJSON(v any) any {
	switch t := v.(type) {
	case json.Number:
		if i, err := t.Int64(); err == nil && i >= math.MinInt32 && i <= math.MaxInt32 {
			return int32(i)
		}
		f, _ := t.Float64()
		return f
	case map[string]any:
		for k, e := range t {
			t[k] = normalizeJSON(e)
		}
		return Component(t)
	case []any:
		for i, e := range t {
			t[i] = normalizeJSON(e)
		}
		return t
	}
	return v
}

func toComponent(v any) Component {
	switch t := v.(type) {
	case Component:
		return t
	case map[string]any:
		return Component(t)
	case string:
		return Text(t)
	case []any:
		if len(t) == 0 {
			return Text("")
		}
		return Component{"text": "", "extra": t}
	}
	return Text(fmt.Sprint(v))
}

// ---- plain text (English) ----

// english holds the en_us strings for the keys the server itself sends,
// so that the console, RCON and the log read like vanilla.
var english = map[string]string{
	"chat.type.text":                             "<%s> %s",
	"chat.type.announcement":                     "[%s] %s",
	"multiplayer.player.joined":                  "%s joined the game",
	"multiplayer.player.left":                    "%s left the game",
	"multiplayer.disconnect.server_shutdown":     "Server closed",
	"multiplayer.disconnect.duplicate_login":     "You logged in from another location",
	"multiplayer.disconnect.server_full":         "The server is full!",
	"multiplayer.disconnect.illegal_characters":  "Illegal characters in chat",
	"multiplayer.disconnect.not_whitelisted":     "You are not white-listed on this server!",
	"multiplayer.disconnect.unverified_username": "Failed to verify username!",
	"multiplayer.disconnect.kicked":              "Kicked by an operator",
	"multiplayer.disconnect.generic":             "Disconnected",
	"disconnect.spam":                            "Kicked for spamming",
	"disconnect.timeout":                         "Timed out",
	"commands.list.players":                      "There are %s of a max of %s players online: %s",
	"commands.kick.success":                      "Kicked %s: %s",
	"commands.whitelist.enabled":                 "Whitelist is now turned on",
	"commands.whitelist.disabled":                "Whitelist is now turned off",
	"commands.whitelist.alreadyOn":               "Whitelist is already turned on",
	"commands.whitelist.alreadyOff":              "Whitelist is already turned off",
	"commands.whitelist.list":                    "There are %s whitelisted player(s): %s",
	"commands.whitelist.none":                    "There are no whitelisted players",
	"commands.whitelist.add.success":             "Added %s to the whitelist",
	"commands.whitelist.add.failed":              "Player is already whitelisted",
	"commands.whitelist.remove.success":          "Removed %s from the whitelist",
	"commands.whitelist.remove.failed":           "Player is not whitelisted",
	"commands.stop.stopping":                     "Stopping the server",
	"commands.save.saving":                       "Saving the game (this may take a moment!)",
	"commands.save.success":                      "Saved the game",
	"commands.save.disabled":                     "Automatic saving is now disabled",
	"commands.save.enabled":                      "Automatic saving is now enabled",
	"commands.save.alreadyOff":                   "Saving is already turned off",
	"commands.save.alreadyOn":                    "Saving is already turned on",
	"commands.message.display.outgoing":          "You whisper to %s: %s",
	"commands.message.display.incoming":          "%s whispers to you: %s",
	"commands.gamemode.success.self":             "Set own game mode to %s",
	"commands.gamemode.success.other":            "Set %s's game mode to %s",
	"command.unknown.command":                    "Unknown or incomplete command. See below for error",
	"command.unknown.argument":                   "Incorrect argument for command",
	"argument.entity.notfound.player":            "No player was found",
	"gameMode.survival":                          "Survival Mode",
	"gameMode.creative":                          "Creative Mode",
	"gameMode.adventure":                         "Adventure Mode",
	"gameMode.spectator":                         "Spectator Mode",
}

// PlainText renders c as English text without formatting.
func (c Component) PlainText() string {
	var b strings.Builder
	plain(&b, c)
	return b.String()
}

func plain(b *strings.Builder, v any) {
	switch t := v.(type) {
	case string:
		b.WriteString(t)
	case Component:
		plainComponent(b, t)
	case map[string]any:
		plainComponent(b, Component(t))
	case []any:
		for _, e := range t {
			plain(b, e)
		}
	case []Component:
		for _, e := range t {
			plainComponent(b, e)
		}
	case nil:
	default:
		fmt.Fprint(b, t)
	}
}

func plainComponent(b *strings.Builder, c Component) {
	if s, ok := c["text"].(string); ok {
		b.WriteString(s)
	} else if key, ok := c["translate"].(string); ok {
		format, ok := english[key]
		if !ok {
			if fb, isStr := c["fallback"].(string); isStr {
				format = fb
			} else {
				format = key
			}
		}
		b.WriteString(formatTranslation(format, componentList(c["with"])))
	}
	switch extra := c["extra"].(type) {
	case []any, []Component:
		plain(b, extra)
	}
}

// componentList returns a list of components as []any, the way it reads back from JSON.
func componentList(v any) []any {
	switch t := v.(type) {
	case []any:
		return t
	case []Component:
		out := make([]any, len(t))
		for i, c := range t {
			out[i] = c
		}
		return out
	}
	return nil
}

// formatTranslation fills %s, %n$s and %% the way the client does.
func formatTranslation(format string, args []any) string {
	var b strings.Builder
	next := 0
	arg := func(i int) {
		if i >= 0 && i < len(args) {
			plain(&b, args[i])
		}
	}
	for i := 0; i < len(format); i++ {
		if format[i] != '%' || i+1 >= len(format) {
			b.WriteByte(format[i])
			continue
		}
		switch {
		case format[i+1] == '%':
			b.WriteByte('%')
			i++
		case format[i+1] == 's':
			arg(next)
			next++
			i++
		default:
			j := i + 1
			for j < len(format) && format[j] >= '0' && format[j] <= '9' {
				j++
			}
			if j > i+1 && j+1 < len(format) && format[j] == '$' && format[j+1] == 's' {
				n, _ := strconv.Atoi(format[i+1 : j])
				arg(n - 1)
				i = j + 1
			} else {
				b.WriteByte('%')
			}
		}
	}
	return b.String()
}

// ---- network NBT ----

const (
	tagEnd      = 0
	tagByte     = 1
	tagInt      = 3
	tagDouble   = 6
	tagString   = 8
	tagList     = 9
	tagCompound = 10
)

// nbt encodes c as anonymous (unnamed root) network NBT.
func (c Component) nbt() []byte {
	w := newWriter()
	w.component(c)
	return w.b
}

// component writes a component as network NBT.
func (w *writer) component(c Component) {
	w.u8(tagCompound)
	nbtCompoundBody(w, c)
}

func nbtCompoundBody(w *writer, m map[string]any) {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := nbtValue(m[k])
		w.u8(nbtTag(v))
		nbtString(w, k)
		nbtPayload(w, v)
	}
	w.u8(tagEnd)
}

// nbtValue maps a JSON value onto the NBT types used here.
// Lists mixing strings and compounds become compounds ({"text": ...}), as text components allow.
func nbtValue(v any) any {
	switch t := v.(type) {
	case Component:
		return map[string]any(t)
	case map[string]any, string, bool, int32, float64:
		return t
	case int:
		return nbtNumber(float64(t))
	case int64:
		return nbtNumber(float64(t))
	case float32:
		return nbtNumber(float64(t))
	case []Component:
		return nbtValue(componentList(t))
	case []any:
		out := make([]any, len(t))
		tag := byte(tagEnd)
		mixed := false
		for i, e := range t {
			out[i] = nbtValue(e)
			et := nbtTag(out[i])
			if i == 0 {
				tag = et
			} else if et != tag {
				mixed = true
			}
		}
		if mixed {
			for i, e := range out {
				if _, ok := e.(map[string]any); !ok {
					var b strings.Builder
					plain(&b, e)
					out[i] = map[string]any{"text": b.String()}
				}
			}
		}
		return out
	case nil:
		return ""
	}
	return fmt.Sprint(v)
}

func nbtNumber(f float64) any {
	if f == math.Trunc(f) && f >= math.MinInt32 && f <= math.MaxInt32 {
		return int32(f)
	}
	return f
}

func nbtTag(v any) byte {
	switch v.(type) {
	case map[string]any:
		return tagCompound
	case string:
		return tagString
	case bool:
		return tagByte
	case int32:
		return tagInt
	case float64:
		return tagDouble
	case []any:
		return tagList
	}
	return tagString
}

func nbtPayload(w *writer, v any) {
	switch t := v.(type) {
	case map[string]any:
		nbtCompoundBody(w, t)
	case string:
		nbtString(w, t)
	case bool:
		w.bool(t)
	case int32:
		w.i32(t)
	case float64:
		w.f64(t)
	case []any:
		if len(t) == 0 {
			w.u8(tagEnd)
			w.i32(0)
			return
		}
		w.u8(nbtTag(t[0]))
		w.i32(int32(len(t)))
		for _, e := range t {
			nbtPayload(w, e)
		}
	}
}

// nbtString writes a string in Java's modified UTF-8 (NUL as C0 80, characters
// outside the BMP as surrogate pairs), cut short to fit the 65535-byte limit.
func nbtString(w *writer, s string) {
	b := make([]byte, 0, len(s))
	put := func(r rune) {
		switch {
		case r != 0 && r < 0x80:
			b = append(b, byte(r))
		case r < 0x800:
			b = append(b, 0xc0|byte(r>>6), 0x80|byte(r&0x3f))
		default:
			b = append(b, 0xe0|byte(r>>12), 0x80|byte((r>>6)&0x3f), 0x80|byte(r&0x3f))
		}
	}
	for _, r := range s {
		if len(b) > 65535-6 {
			break
		}
		if r == utf8.RuneError || r > 0x10ffff {
			r = 0xfffd
		}
		if r >= 0x10000 {
			r -= 0x10000
			put(0xd800 + (r >> 10))
			put(0xdc00 + (r & 0x3ff))
			continue
		}
		put(r)
	}
	w.u16(uint16(len(b)))
	w.b = append(w.b, b...)
}
