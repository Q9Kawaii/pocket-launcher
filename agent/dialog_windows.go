package main

import (
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	comdlg32             = windows.NewLazySystemDLL("comdlg32.dll")
	procGetOpenFileNameW = comdlg32.NewProc("GetOpenFileNameW")
	procMessageBoxW      = user32.NewProc("MessageBoxW")
	procCreateWindowExW  = user32.NewProc("CreateWindowExW")
	procDestroyWindow    = user32.NewProc("DestroyWindow")
)

type openFileName struct {
	StructSize    uint32
	Owner         uintptr
	Instance      uintptr
	Filter        *uint16
	CustomFilter  *uint16
	MaxCustFilter uint32
	FilterIndex   uint32
	File          *uint16
	MaxFile       uint32
	FileTitle     *uint16
	MaxFileTitle  uint32
	InitialDir    *uint16
	Title         *uint16
	Flags         uint32
	FileOffset    uint16
	FileExtension uint16
	DefExt        *uint16
	CustData      uintptr
	FnHook        uintptr
	TemplateName  *uint16
	PvReserved    uintptr
	DwReserved    uint32
	FlagsEx       uint32
}

const (
	mbOK          = 0x0
	mbYesNo       = 0x4
	mbIconInfo    = 0x40
	mbIconQuest   = 0x20
	mbSetFG       = 0x10000
	mbTopmost     = 0x40000
	idYes         = 6
	ofnHideRO     = 0x4
	ofnNoChange   = 0x8
	ofnPathMust   = 0x800
	ofnFileMust   = 0x1000
	ofnExplorer   = 0x80000
	ofnNoDeref    = 0x100000
	ofnNoRecent   = 0x02000000
	wsExTopmost   = 0x8
	wsPopup       = 0x80000000
	browseMaxPath = 32768
)

func messageBox(text, title string) {
	t, _ := windows.UTF16PtrFromString(text)
	c, _ := windows.UTF16PtrFromString(title)
	procMessageBoxW.Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), mbOK|mbIconInfo|mbSetFG|mbTopmost)
}

func confirmBox(text, title string) bool {
	t, _ := windows.UTF16PtrFromString(text)
	c, _ := windows.UTF16PtrFromString(title)
	r, _, _ := procMessageBoxW.Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), mbYesNo|mbIconQuest|mbSetFG|mbTopmost)
	return r == idYes
}

var browseMu sync.Mutex

// browseForProgram shows the native open-file dialog and returns the chosen
// path ("" if cancelled). The dialog runs on its own locked OS thread.
func browseForProgram() (string, error) {
	browseMu.Lock()
	defer browseMu.Unlock()
	type result struct {
		path string
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		p, err := openFileDialog()
		ch <- result{p, err}
	}()
	r := <-ch
	return r.path, r.err
}

func openFileDialog() (string, error) {
	// A hidden top-most owner window keeps the dialog in front of the browser.
	cls, _ := windows.UTF16PtrFromString("STATIC")
	owner, _, _ := procCreateWindowExW.Call(wsExTopmost, uintptr(unsafe.Pointer(cls)), 0, wsPopup, 0, 0, 0, 0, 0, 0, 0, 0)
	if owner != 0 {
		defer procDestroyWindow.Call(owner)
	}

	filter := utf16Multi("Programs (*.exe;*.lnk;*.url)", "*.exe;*.lnk;*.url")
	title, _ := windows.UTF16PtrFromString("Choose a program")
	buf := make([]uint16, browseMaxPath)
	ofn := openFileName{
		Owner:       owner,
		Filter:      &filter[0],
		FilterIndex: 1,
		File:        &buf[0],
		MaxFile:     uint32(len(buf)),
		Title:       title,
		Flags:       ofnExplorer | ofnFileMust | ofnPathMust | ofnHideRO | ofnNoChange | ofnNoDeref | ofnNoRecent,
	}
	ofn.StructSize = uint32(unsafe.Sizeof(ofn))
	r, _, _ := procGetOpenFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
	if r == 0 {
		return "", nil // cancelled
	}
	return syscall.UTF16ToString(buf), nil
}

// utf16Multi builds a double-NUL terminated list: a\0b\0c\0\0.
func utf16Multi(parts ...string) []uint16 {
	var out []uint16
	for _, p := range parts {
		u, _ := windows.UTF16FromString(p)
		out = append(out, u...) // includes the trailing NUL
	}
	return append(out, 0)
}
