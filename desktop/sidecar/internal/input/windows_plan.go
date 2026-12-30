package input

import (
	"math"

	"github.com/furkanmeclis/clickfix-app-go/desktop/sidecar/internal/control"
)

// Windows girdisi (CF-275). Olaylar önce platformdan bağımsız SendInput
// kayıtlarına çevrilir (bu dosya, her platformda test edilir); yalnız
// gönderme inject_windows.go'dadır.

// WinScan, bir tuşun PC/AT set 1 tarama kodudur. Extended, 0xE0 önekli
// tuşlardır (KEYEVENTF_EXTENDEDKEY). Tarama kodu fiziksel konumdur: macOS'taki
// gibi müşterinin klavye düzeni karakteri belirler.
type WinScan struct {
	Code     uint16
	Extended bool
}

// WinScanCodes, DOM KeyboardEvent.code → tarama kodu (W3C UI Events
// KeyboardEvent code tablosu). Listede olmayan kod atılır.
var WinScanCodes = map[string]WinScan{
	"Escape": {0x01, false}, "Digit1": {0x02, false}, "Digit2": {0x03, false}, "Digit3": {0x04, false},
	"Digit4": {0x05, false}, "Digit5": {0x06, false}, "Digit6": {0x07, false}, "Digit7": {0x08, false},
	"Digit8": {0x09, false}, "Digit9": {0x0A, false}, "Digit0": {0x0B, false}, "Minus": {0x0C, false},
	"Equal": {0x0D, false}, "Backspace": {0x0E, false}, "Tab": {0x0F, false},
	"KeyQ": {0x10, false}, "KeyW": {0x11, false}, "KeyE": {0x12, false}, "KeyR": {0x13, false},
	"KeyT": {0x14, false}, "KeyY": {0x15, false}, "KeyU": {0x16, false}, "KeyI": {0x17, false},
	"KeyO": {0x18, false}, "KeyP": {0x19, false}, "BracketLeft": {0x1A, false}, "BracketRight": {0x1B, false},
	"Enter": {0x1C, false}, "ControlLeft": {0x1D, false},
	"KeyA": {0x1E, false}, "KeyS": {0x1F, false}, "KeyD": {0x20, false}, "KeyF": {0x21, false},
	"KeyG": {0x22, false}, "KeyH": {0x23, false}, "KeyJ": {0x24, false}, "KeyK": {0x25, false},
	"KeyL": {0x26, false}, "Semicolon": {0x27, false}, "Quote": {0x28, false}, "Backquote": {0x29, false},
	"ShiftLeft": {0x2A, false}, "Backslash": {0x2B, false},
	"KeyZ": {0x2C, false}, "KeyX": {0x2D, false}, "KeyC": {0x2E, false}, "KeyV": {0x2F, false},
	"KeyB": {0x30, false}, "KeyN": {0x31, false}, "KeyM": {0x32, false}, "Comma": {0x33, false},
	"Period": {0x34, false}, "Slash": {0x35, false}, "ShiftRight": {0x36, false}, "NumpadMultiply": {0x37, false},
	"AltLeft": {0x38, false}, "Space": {0x39, false}, "CapsLock": {0x3A, false},
	"F1": {0x3B, false}, "F2": {0x3C, false}, "F3": {0x3D, false}, "F4": {0x3E, false}, "F5": {0x3F, false},
	"F6": {0x40, false}, "F7": {0x41, false}, "F8": {0x42, false}, "F9": {0x43, false}, "F10": {0x44, false},
	"NumLock": {0x45, false}, "ScrollLock": {0x46, false},
	"Numpad7": {0x47, false}, "Numpad8": {0x48, false}, "Numpad9": {0x49, false}, "NumpadSubtract": {0x4A, false},
	"Numpad4": {0x4B, false}, "Numpad5": {0x4C, false}, "Numpad6": {0x4D, false}, "NumpadAdd": {0x4E, false},
	"Numpad1": {0x4F, false}, "Numpad2": {0x50, false}, "Numpad3": {0x51, false}, "Numpad0": {0x52, false},
	"NumpadDecimal": {0x53, false}, "IntlBackslash": {0x56, false}, "F11": {0x57, false}, "F12": {0x58, false},
	"NumpadEqual": {0x59, false}, "F13": {0x64, false}, "F14": {0x65, false}, "F15": {0x66, false},
	"F16": {0x67, false}, "F17": {0x68, false}, "F18": {0x69, false}, "F19": {0x6A, false}, "F20": {0x6B, false},
	"KanaMode": {0x70, false}, "Lang2": {0x71, false}, "Lang1": {0x72, false}, "IntlRo": {0x73, false},
	"IntlYen": {0x7D, false}, "NumpadComma": {0x7E, false},
	"NumpadEnter": {0x1C, true}, "ControlRight": {0x1D, true}, "NumpadDivide": {0x35, true},
	"PrintScreen": {0x37, true}, "AltRight": {0x38, true}, "Home": {0x47, true}, "ArrowUp": {0x48, true},
	"PageUp": {0x49, true}, "ArrowLeft": {0x4B, true}, "ArrowRight": {0x4D, true}, "End": {0x4F, true},
	"ArrowDown": {0x50, true}, "PageDown": {0x51, true}, "Insert": {0x52, true}, "Delete": {0x53, true},
	"MetaLeft": {0x5B, true}, "MetaRight": {0x5C, true}, "OSLeft": {0x5B, true}, "OSRight": {0x5C, true},
	"ContextMenu": {0x5D, true},
}

// SendInput bayrakları (winuser.h).
const (
	winMouseMove       = 0x0001
	winMouseLeftDown   = 0x0002
	winMouseLeftUp     = 0x0004
	winMouseRightDown  = 0x0008
	winMouseRightUp    = 0x0010
	winMouseMiddleDown = 0x0020
	winMouseMiddleUp   = 0x0040
	winMouseWheel      = 0x0800
	winMouseHWheel     = 0x1000
	winMouseAbsolute   = 0x8000

	winKeyExtended = 0x0001
	winKeyUp       = 0x0002
	winKeyScanCode = 0x0008

	// winWheelDelta, bir tekerlek çentiğidir; Chromium Windows'ta bir
	// çentiği 100 piksel sayar, piksel kaydırma bununla çevrilir.
	winWheelDelta    = 120
	winPixelsPerStep = 100
)

// winEvent, tek bir SendInput kaydıdır (MOUSEINPUT ya da KEYBDINPUT).
type winEvent struct {
	Keyboard bool
	DX, DY   int32
	Data     int32
	Flags    uint32
	Scan     uint16
}

// winAbs, normalize koordinatı (0..1) birincil ekranın mutlak SendInput
// aralığına (0..65535) çevirir. Bu aralık DPI ölçeğinden bağımsızdır.
func winAbs(x, y float64) (int32, int32) {
	x = math.Min(1, math.Max(0, x))
	y = math.Min(1, math.Max(0, y))
	return int32(math.Round(x * 65535)), int32(math.Round(y * 65535))
}

// winPlanner, olayları SendInput kayıtlarına çevirir ve enjekte edilen
// değiştiricileri izler.
type winPlanner struct {
	mods modState
	x, y float64
	has  bool
}

func (p *winPlanner) moveIfNeeded(x, y float64, out []winEvent) []winEvent {
	if p.has && p.x == x && p.y == y {
		return out
	}
	p.x, p.y, p.has = x, y, true
	dx, dy := winAbs(x, y)
	return append(out, winEvent{DX: dx, DY: dy, Flags: winMouseMove | winMouseAbsolute})
}

// move, imleci normalize konuma taşır.
func (p *winPlanner) move(x, y float64) []winEvent {
	p.has = false
	return p.moveIfNeeded(x, y, nil)
}

// button, DOM düğmesini (0 sol, 1 orta, 2 sağ) basar ya da bırakır. Çift
// tıklamayı Windows kendisi zamanlamadan tanır.
func (p *winPlanner) button(x, y float64, button int, down bool) []winEvent {
	var flag uint32
	switch button {
	case 0:
		flag = winMouseLeftUp
		if down {
			flag = winMouseLeftDown
		}
	case 1:
		flag = winMouseMiddleUp
		if down {
			flag = winMouseMiddleDown
		}
	case 2:
		flag = winMouseRightUp
		if down {
			flag = winMouseRightDown
		}
	default:
		return nil
	}
	out := p.moveIfNeeded(x, y, nil)
	return append(out, winEvent{Flags: flag})
}

// scroll piksel cinsinden kaydırır. DOM'da pozitif dy aşağıdır, Windows
// tekerleğinde pozitif değer yukarı; yatayda ikisi de sağa.
func (p *winPlanner) scroll(x, y float64, dx, dy int) []winEvent {
	out := p.moveIfNeeded(x, y, nil)
	if v := winWheel(dy); v != 0 {
		out = append(out, winEvent{Data: -v, Flags: winMouseWheel})
	}
	if v := winWheel(dx); v != 0 {
		out = append(out, winEvent{Data: v, Flags: winMouseHWheel})
	}
	return out
}

func winWheel(px int) int32 {
	return int32(math.Round(float64(px) * winWheelDelta / winPixelsPerStep))
}

// modifierCodes, olayın mods alanında olup basılı tutulmayan değiştiriciler
// için kullanılan tuşlardır.
var modifierCodes = []struct {
	code string
	on   func(control.Mods) bool
}{
	{"ControlLeft", func(m control.Mods) bool { return m.Ctrl }},
	{"AltLeft", func(m control.Mods) bool { return m.Alt }},
	{"ShiftLeft", func(m control.Mods) bool { return m.Shift }},
	{"MetaLeft", func(m control.Mods) bool { return m.Meta }},
}

func winKey(code string, down bool) (winEvent, bool) {
	s, ok := WinScanCodes[code]
	if !ok {
		return winEvent{}, false
	}
	flags := uint32(winKeyScanCode)
	if s.Extended {
		flags |= winKeyExtended
	}
	if !down {
		flags |= winKeyUp
	}
	return winEvent{Keyboard: true, Scan: s.Code, Flags: flags}, true
}

// key, fiziksel tuşu basar ya da bırakır. Windows'ta değiştiriciler bayrak
// değil ayrı tuşlardır: olay Ctrl+C gibi basılı tutulmayan bir değiştirici
// taşıyorsa o değiştirici tuşun çevresinde basılıp bırakılır.
func (p *winPlanner) key(code string, down bool, evMods control.Mods) []winEvent {
	ev, ok := winKey(code, down)
	if !ok {
		return nil
	}
	held := p.mods.current()
	_, isModifier := p.mods.key(code, down, evMods)
	if isModifier || !down {
		return []winEvent{ev}
	}
	var before, after []winEvent
	for _, m := range modifierCodes {
		if m.on(evMods) && !m.on(held) {
			d, _ := winKey(m.code, true)
			u, _ := winKey(m.code, false)
			before = append(before, d)
			after = append([]winEvent{u}, after...)
		}
	}
	out := append(before, ev)
	return append(out, after...)
}
