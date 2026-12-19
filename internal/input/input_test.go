package input

import (
	"encoding/binary"
	"testing"
)

func makeEvdev(evType, code uint16, val int32) []byte {
	buf := make([]byte, evdevEventSize)
	binary.LittleEndian.PutUint16(buf[16:18], evType)
	binary.LittleEndian.PutUint16(buf[18:20], code)
	binary.LittleEndian.PutUint32(buf[20:24], uint32(val))
	return buf
}

func TestParseEvdevEventTable(t *testing.T) {
	cases := []struct {
		name   string
		buf    []byte
		want   KeyAction
		wantOK bool
	}{
		{"short buffer rejected", []byte{1, 2, 3}, KeyNone, false},
		{"Esc maps to KeyBack", makeEvdev(evKey, codeEsc, keyValPress), KeyBack, true},
		{"Q maps to KeyQuit", makeEvdev(evKey, codeQ, keyValPress), KeyQuit, true},
		{"F maps to KeyUp", makeEvdev(evKey, codeF, keyValRepeat), KeyUp, true},
		{"Z maps to KeyLeft", makeEvdev(evKey, codeZ, keyValPress), KeyLeft, true},
		{"X maps to KeyDown", makeEvdev(evKey, codeX, keyValPress), KeyDown, true},
		{"C maps to KeyRight", makeEvdev(evKey, codeC, keyValPress), KeyRight, true},
		{"softkey 4", makeEvdev(evKey, code4, keyValPress), KeySoft4, true},
		{"softkey 8", makeEvdev(evKey, code8, keyValPress), KeySoft8, true},
		{"key release ignored", makeEvdev(evKey, codeEnter, 0), KeyNone, false},
		{"non-key event ignored", makeEvdev(0x02, codeEnter, keyValPress), KeyNone, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ParseEvdevEvent(tc.buf)
			if ok != tc.wantOK || got != tc.want {
				t.Fatalf("got (%v, %v), want (%v, %v)", got, ok, tc.want, tc.wantOK)
			}
		})
	}
}

func TestParseEvdevKeyEventTextAndShift(t *testing.T) {
	shift := false
	// Lowercase letter q -> Action=KeyQuit, TextNav=KeyNone, Rune='q'.
	ev, ok := ParseEvdevKeyEvent(makeEvdev(evKey, codeQ, keyValPress), &shift)
	if !ok || ev.Action != KeyQuit || ev.TextNav != KeyNone || ev.Rune != 'q' {
		t.Fatalf("unexpected q event: %+v ok=%v", ev, ok)
	}
	// Hold LeftShift -> updates shift without emitting KeyEvent.
	if _, ok := ParseEvdevKeyEvent(makeEvdev(evKey, codeLeftShift, keyValPress), &shift); ok || !shift {
		t.Fatalf("expected shift=true and ok=false, got shift=%v ok=%v", shift, ok)
	}
	// Shift + '-' -> '_' and Shift + '`' -> '~'.
	ev, ok = ParseEvdevKeyEvent(makeEvdev(evKey, codeMinus, keyValPress), &shift)
	if !ok || ev.Rune != '_' {
		t.Fatalf("Shift+Minus got %q, want '_'", ev.Rune)
	}
	ev, ok = ParseEvdevKeyEvent(makeEvdev(evKey, codeGrave, keyValPress), &shift)
	if !ok || ev.Rune != '~' {
		t.Fatalf("Shift+Grave got %q, want '~'", ev.Rune)
	}
	// Release LeftShift -> '/' and '.' work unshifted.
	_, _ = ParseEvdevKeyEvent(makeEvdev(evKey, codeLeftShift, 0), &shift)
	if shift {
		t.Fatal("expected shift=false after release")
	}
	ev, ok = ParseEvdevKeyEvent(makeEvdev(evKey, codeSlash, keyValPress), &shift)
	if !ok || ev.Rune != '/' {
		t.Fatalf("Slash got %q, want '/'", ev.Rune)
	}
	ev, ok = ParseEvdevKeyEvent(makeEvdev(evKey, codeBackspace, keyValPress), &shift)
	if !ok || ev.TextNav != KeyDel {
		t.Fatalf("Backspace TextNav=%v, want KeyDel", ev.TextNav)
	}
}
