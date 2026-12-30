package input

import (
	"reflect"
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/desktop/sidecar/internal/control"
)

func TestWinAbs(t *testing.T) {
	for _, c := range []struct {
		x, y   float64
		dx, dy int32
	}{{0, 0, 0, 0}, {1, 1, 65535, 65535}, {0.5, 0.25, 32768, 16384}, {-1, 2, 0, 65535}} {
		if dx, dy := winAbs(c.x, c.y); dx != c.dx || dy != c.dy {
			t.Errorf("winAbs(%v, %v) = %d, %d", c.x, c.y, dx, dy)
		}
	}
}

func TestWinPlannerMouse(t *testing.T) {
	var p winPlanner
	// A move always moves, even to the same place.
	if got := p.move(0.5, 0.5); len(got) != 1 || p.move(0.5, 0.5) == nil {
		t.Fatalf("move = %+v", got)
	}
	p = winPlanner{}
	got := p.button(0.5, 0.5, 0, true)
	want := []winEvent{{DX: 32768, DY: 32768, Flags: winMouseMove | winMouseAbsolute}, {Flags: winMouseLeftDown}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("left down = %+v", got)
	}
	// Same place: no second move.
	if got := p.button(0.5, 0.5, 0, false); !reflect.DeepEqual(got, []winEvent{{Flags: winMouseLeftUp}}) {
		t.Fatalf("left up = %+v", got)
	}
	if got := p.button(0.5, 0.5, 2, true); got[0].Flags != winMouseRightDown {
		t.Fatalf("right = %+v", got)
	}
	if got := p.button(0.5, 0.5, 1, true); got[0].Flags != winMouseMiddleDown {
		t.Fatalf("middle = %+v", got)
	}
	if p.button(0.5, 0.5, 3, true) != nil {
		t.Fatal("unknown button sent")
	}
	// DOM: positive dy scrolls down; Windows: negative wheel. 100 px = one notch.
	got = p.scroll(0.5, 0.5, 50, 100)
	want = []winEvent{{Data: -120, Flags: winMouseWheel}, {Data: 60, Flags: winMouseHWheel}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("scroll = %+v", got)
	}
}

func TestWinPlannerKeys(t *testing.T) {
	var p winPlanner
	// Ctrl+C without a held Ctrl: Ctrl is pressed around C.
	got := p.key("KeyC", true, control.Mods{Ctrl: true})
	want := []winEvent{
		{Keyboard: true, Scan: 0x1D, Flags: winKeyScanCode},
		{Keyboard: true, Scan: 0x2E, Flags: winKeyScanCode},
		{Keyboard: true, Scan: 0x1D, Flags: winKeyScanCode | winKeyUp},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ctrl+c = %+v", got)
	}
	if got := p.key("KeyC", false, control.Mods{Ctrl: true}); !reflect.DeepEqual(got, []winEvent{{Keyboard: true, Scan: 0x2E, Flags: winKeyScanCode | winKeyUp}}) {
		t.Fatalf("c up = %+v", got)
	}
	// A held Shift is not pressed again.
	p.key("ShiftLeft", true, control.Mods{})
	if got := p.key("KeyA", true, control.Mods{Shift: true}); len(got) != 1 {
		t.Fatalf("shift held = %+v", got)
	}
	// Extended keys carry their flag.
	if got := p.key("ArrowLeft", true, control.Mods{}); got[0].Flags != winKeyScanCode|winKeyExtended || got[0].Scan != 0x4B {
		t.Fatalf("arrow = %+v", got)
	}
	if p.key("Unknown", true, control.Mods{}) != nil {
		t.Fatal("unknown key sent")
	}
}

// Every key the macOS table knows that a PC keyboard has is mapped on
// Windows too.
func TestWinScanCodesCoverMac(t *testing.T) {
	macOnly := map[string]bool{"Help": true, "F20": false}
	for code := range MacKeyCodes {
		if _, ok := WinScanCodes[code]; !ok && !macOnly[code] {
			t.Errorf("%s has no Windows scan code", code)
		}
	}
}
