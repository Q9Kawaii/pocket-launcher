package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32                       = windows.NewLazySystemDLL("user32.dll")
	procEnumWindows              = user32.NewProc("EnumWindows")
	procGetWindowThreadProcessID = user32.NewProc("GetWindowThreadProcessId")
	procSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	procBringWindowToTop         = user32.NewProc("BringWindowToTop")
	procAllowSetForeground       = user32.NewProc("AllowSetForegroundWindow")
	procAttachThreadInput        = user32.NewProc("AttachThreadInput")
	procShowWindow               = user32.NewProc("ShowWindow")
	procIsIconic                 = user32.NewProc("IsIconic")
	procIsWindowVisible          = user32.NewProc("IsWindowVisible")
	procGetWindowTextLengthW     = user32.NewProc("GetWindowTextLengthW")
	procGetForegroundWindow      = user32.NewProc("GetForegroundWindow")
	procSendInput                = user32.NewProc("SendInput")
	kernel32                     = windows.NewLazySystemDLL("kernel32.dll")
	procGetCurrentThreadID       = kernel32.NewProc("GetCurrentThreadId")
)

var browserExes = map[string]bool{
	"chrome.exe": true, "msedge.exe": true, "firefox.exe": true,
	"brave.exe": true, "opera.exe": true, "vivaldi.exe": true,
}

// shellOpen opens a file or URL with the default handler.
func shellOpen(target, args, dir string) error {
	var a, d *uint16
	if args != "" {
		a, _ = windows.UTF16PtrFromString(args)
	}
	if dir != "" {
		d, _ = windows.UTF16PtrFromString(dir)
	}
	t, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	verb, _ := windows.UTF16PtrFromString("open")
	return windows.ShellExecute(0, verb, t, a, d, windows.SW_SHOWNORMAL)
}

// ---- press handling ----

type rateLimiter struct {
	mu sync.Mutex
	ts []time.Time
}

// allow permits at most 6 presses per 5 seconds.
func (r *rateLimiter) allow() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	kept := r.ts[:0]
	for _, t := range r.ts {
		if now.Sub(t) < 5*time.Second {
			kept = append(kept, t)
		}
	}
	r.ts = kept
	if len(r.ts) >= 6 {
		return false
	}
	r.ts = append(r.ts, now)
	return true
}

var actionMu sync.Mutex // one action at a time

// pressButton resolves a button id and mode to an action and runs it.
// The returned error text is short and safe to show on the phone.
func (a *App) pressButton(id, mode string) error {
	cfg := a.Config()
	var btn *Button
	for i := range cfg.Buttons {
		if cfg.Buttons[i].ID == id {
			btn = &cfg.Buttons[i]
			break
		}
	}
	if btn == nil || !btn.Enabled {
		return errors.New("Unknown button")
	}
	act := btn.Action
	switch mode {
	case "single":
	case "double":
		if btn.Double == nil {
			return errors.New("No double-tap action")
		}
		act = *btn.Double
	default:
		return errors.New("Bad request")
	}
	actionMu.Lock()
	defer actionMu.Unlock()
	return runAction(act)
}

func runAction(act Action) error {
	switch act.Type {
	case "url":
		if act.Target == "" {
			return errors.New("Not configured")
		}
		if err := validateAction(act); err != nil {
			return errors.New("Blocked URL")
		}
		if err := shellOpen(act.Target, "", ""); err != nil {
			return errors.New("Could not open URL")
		}
		return nil
	case "program":
		if act.Target == "" {
			return errors.New("Not configured")
		}
		if err := validateAction(act); err != nil {
			return errors.New("Blocked program")
		}
		if !fileExists(act.Target) {
			return errors.New("Program not found")
		}
		args := ""
		if len(act.Args) > 0 {
			args = windows.ComposeCommandLine(act.Args)
		}
		if err := shellOpen(act.Target, args, filepath.Dir(act.Target)); err != nil {
			return errors.New("Could not start program")
		}
		return nil
	case "close_tab":
		return closeBrowserTab()
	}
	return errors.New("Bad action")
}

// ---- close_tab ----

func processImageName(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return ""
	}
	return strings.ToLower(filepath.Base(windows.UTF16ToString(buf[:n])))
}

// findBrowserWindow returns the top-most visible browser window.
func findBrowserWindow() windows.HWND {
	var found windows.HWND
	cb := windows.NewCallback(func(hwnd, _ uintptr) uintptr {
		if v, _, _ := procIsWindowVisible.Call(hwnd); v == 0 {
			return 1
		}
		if n, _, _ := procGetWindowTextLengthW.Call(hwnd); n == 0 {
			return 1
		}
		var pid uint32
		procGetWindowThreadProcessID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid == 0 || !browserExes[processImageName(pid)] {
			return 1
		}
		found = windows.HWND(hwnd)
		return 0 // stop
	})
	procEnumWindows.Call(cb, 0)
	return found
}

func foregroundWindow() windows.HWND {
	h, _, _ := procGetForegroundWindow.Call()
	return windows.HWND(h)
}

func focusWindow(hwnd windows.HWND) {
	if v, _, _ := procIsIconic.Call(uintptr(hwnd)); v != 0 {
		procShowWindow.Call(uintptr(hwnd), uintptr(windows.SW_RESTORE))
	}
	procAllowSetForeground.Call(^uintptr(0)) // ASFW_ANY
	me, _, _ := procGetCurrentThreadID.Call()
	var fgThread uintptr
	if fg := foregroundWindow(); fg != 0 {
		fgThread, _, _ = procGetWindowThreadProcessID.Call(uintptr(fg), 0)
	}
	attached := false
	if fgThread != 0 && fgThread != me {
		r, _, _ := procAttachThreadInput.Call(me, fgThread, 1)
		attached = r != 0
	}
	procBringWindowToTop.Call(uintptr(hwnd))
	procSetForegroundWindow.Call(uintptr(hwnd))
	if attached {
		procAttachThreadInput.Call(me, fgThread, 0)
	}
}

type keybdInput struct {
	Vk        uint16
	Scan      uint16
	Flags     uint32
	Time      uint32
	ExtraInfo uintptr
}

type input struct {
	Type uint32
	Ki   keybdInput
	_    [8]byte // pad the union to the size of MOUSEINPUT
}

func sendCtrlW() error {
	const (
		vkControl = 0x11
		vkW       = 0x57
		keyUp     = 0x0002
	)
	mk := func(vk uint16, flags uint32) input {
		return input{Type: 1, Ki: keybdInput{Vk: vk, Flags: flags}}
	}
	ins := []input{mk(vkControl, 0), mk(vkW, 0), mk(vkW, keyUp), mk(vkControl, keyUp)}
	n, _, err := procSendInput.Call(uintptr(len(ins)), uintptr(unsafe.Pointer(&ins[0])), unsafe.Sizeof(ins[0]))
	if int(n) != len(ins) {
		return fmt.Errorf("SendInput: %v", err)
	}
	return nil
}

func closeBrowserTab() error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hwnd := findBrowserWindow()
	if hwnd == 0 {
		return errors.New("No browser window open")
	}
	for i := 0; i < 3; i++ {
		focusWindow(hwnd)
		time.Sleep(150 * time.Millisecond)
		if foregroundWindow() == hwnd {
			break
		}
	}
	// Never send keys unless the browser really is in front.
	if foregroundWindow() != hwnd {
		return errors.New("Could not focus browser")
	}
	if err := sendCtrlW(); err != nil {
		return errors.New("Could not send keys")
	}
	return nil
}

// exePath returns the path of the running executable.
func exePath() string {
	p, err := os.Executable()
	if err != nil {
		return ""
	}
	return p
}
