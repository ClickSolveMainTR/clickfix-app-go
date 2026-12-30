//go:build windows

package input

import (
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/furkanmeclis/clickfix-app-go/desktop/sidecar/internal/capture"
	"github.com/furkanmeclis/clickfix-app-go/desktop/sidecar/internal/control"
)

// Windows girdisi SendInput ile gönderilir (CF-275). Olaylar windows_plan.go'da
// kayıtlara çevrilir; burada yalnız INPUT yapıları doldurulur.
//
// Sınırlar: Windows izin istemez, ama UIPI yüzünden yükseltilmiş (yönetici)
// pencerelere girdi gitmez; güvenli masaüstü (UAC, Ctrl+Alt+Del) kapsam
// dışıdır. Koordinatlar birincil ekranın mutlak aralığıdır (DPI'dan
// bağımsız); çoklu ekran v1'de yoktur. Windows makinesinde henüz
// denenmedi (#471).

var procSendInput = windows.NewLazySystemDLL("user32.dll").NewProc("SendInput")

const (
	inputMouse    = 0
	inputKeyboard = 1
)

type mouseInput struct {
	DX, DY    int32
	MouseData uint32
	Flags     uint32
	Time      uint32
	ExtraInfo uintptr
}

type keybdInput struct {
	VK        uint16
	Scan      uint16
	Flags     uint32
	Time      uint32
	ExtraInfo uintptr
}

// winInput, winuser.h INPUT'tur: birlik alanı en büyük üye olan
// MOUSEINPUT boyundadır, KEYBDINPUT aynı yere yazılır.
type winInput struct {
	Type  uint32
	Mouse mouseInput
}

func send(evs []winEvent) {
	if len(evs) == 0 {
		return
	}
	ins := make([]winInput, len(evs))
	for i, ev := range evs {
		if ev.Keyboard {
			ins[i].Type = inputKeyboard
			k := (*keybdInput)(unsafe.Pointer(&ins[i].Mouse))
			k.Scan, k.Flags = ev.Scan, ev.Flags
			continue
		}
		ins[i].Type = inputMouse
		ins[i].Mouse = mouseInput{DX: ev.DX, DY: ev.DY, MouseData: uint32(ev.Data), Flags: ev.Flags}
	}
	_, _, _ = procSendInput.Call(uintptr(len(ins)), uintptr(unsafe.Pointer(&ins[0])), unsafe.Sizeof(ins[0]))
}

// Accessibility: Windows'ta girdi için izin yoktur.
func Accessibility() capture.Permission { return capture.Granted }

// RequestAccessibility, Accessibility ile aynıdır.
func RequestAccessibility() capture.Permission { return capture.Granted }

// Supported, bu derlemede girdi enjeksiyonu var mı.
const Supported = true

// Injector, kapıdan geçen olayları SendInput ile uygular.
type Injector struct {
	mu   sync.Mutex
	plan winPlanner
}

// NewInjector bir enjektör döner. Koordinatlar birincil ekrana göredir,
// display kullanılmaz.
func NewInjector(func() capture.Display) *Injector { return &Injector{} }

// Move imleci taşır.
func (in *Injector) Move(x, y float64) {
	in.mu.Lock()
	defer in.mu.Unlock()
	send(in.plan.move(x, y))
}

// Button bir fare düğmesini basar ya da bırakır (DOM düğme numarası).
func (in *Injector) Button(x, y float64, button int, down bool) {
	in.mu.Lock()
	defer in.mu.Unlock()
	send(in.plan.button(x, y, button, down))
}

// Scroll piksel cinsinden kaydırır.
func (in *Injector) Scroll(x, y float64, dx, dy int) {
	in.mu.Lock()
	defer in.mu.Unlock()
	send(in.plan.scroll(x, y, dx, dy))
}

// Key fiziksel bir tuşu basar ya da bırakır. Eşlenmeyen kod atılır.
func (in *Injector) Key(code string, down bool, mods control.Mods, _ bool) {
	in.mu.Lock()
	defer in.mu.Unlock()
	send(in.plan.key(code, down, mods))
}
