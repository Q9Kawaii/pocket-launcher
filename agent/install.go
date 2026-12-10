package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	runKeyPath       = `Software\Microsoft\Windows\CurrentVersion\Run`
	uninstallKeyPath = `Software\Microsoft\Windows\CurrentVersion\Uninstall\PocketLauncher`
	createNoWindow   = 0x08000000
)

func installDir() string {
	return filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", appName)
}

func installedExe() string { return filepath.Join(installDir(), appName+".exe") }

func shortcutPath() string {
	return filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Start Menu\Programs`, appName+".lnk")
}

func runningFromInstallDir() bool {
	return strings.EqualFold(filepath.Clean(exePath()), filepath.Clean(installedExe()))
}

// ---- single instance ----

// acquireInstance takes the named mutex. already is true if another instance owns it.
func acquireInstance() (windows.Handle, bool) {
	name, _ := windows.UTF16PtrFromString(mutexName)
	h, err := windows.CreateMutex(nil, false, name)
	if err == windows.ERROR_ALREADY_EXISTS {
		windows.CloseHandle(h)
		return 0, true
	}
	if err != nil {
		return h, false
	}
	return h, false
}

func instanceRunning() bool {
	name, _ := windows.UTF16PtrFromString(mutexName)
	h, err := windows.OpenMutex(windows.SYNCHRONIZE, false, name)
	if err != nil {
		return false
	}
	windows.CloseHandle(h)
	return true
}

type uiInfo struct {
	Port  int    `json:"port"`
	Token string `json:"token"`
}

// callRunning POSTs to the running instance using ui.json.
func callRunning(dd, path string) error {
	b, err := os.ReadFile(filepath.Join(dd, "ui.json"))
	if err != nil {
		return err
	}
	var info uiInfo
	if err := json.Unmarshal(b, &info); err != nil || info.Port == 0 {
		return fmt.Errorf("bad ui.json")
	}
	req, _ := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d%s", info.Port, path), strings.NewReader("{}"))
	req.Header.Set("X-PL-Token", info.Token)
	req.Header.Set("Content-Type", "application/json")
	cl := &http.Client{Timeout: 5 * time.Second}
	resp, err := cl.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	if resp.StatusCode != 200 {
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	return nil
}

// stopRunning asks a running instance to quit and waits for it to go away.
// If it does not answer (for example it is still starting up), the installed
// copy is ended directly so its file can be replaced.
func stopRunning(dd string) {
	if !instanceRunning() {
		return
	}
	for i := 0; i < 10; i++ {
		if callRunning(dd, "/api/quit") == nil {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	for i := 0; i < 25 && instanceRunning(); i++ {
		time.Sleep(200 * time.Millisecond)
	}
	if instanceRunning() {
		killInstalledCopies()
		for i := 0; i < 25 && instanceRunning(); i++ {
			time.Sleep(200 * time.Millisecond)
		}
	}
}

// killInstalledCopies ends processes running from the install location
// (never the current process).
func killInstalledCopies() {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return
	}
	defer windows.CloseHandle(snap)
	target := filepath.Clean(installedExe())
	self := uint32(os.Getpid())
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
		if pe.ProcessID == self || !strings.EqualFold(windows.UTF16ToString(pe.ExeFile[:]), appName+".exe") {
			continue
		}
		h, oerr := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_TERMINATE, false, pe.ProcessID)
		if oerr != nil {
			continue
		}
		buf := make([]uint16, 1024)
		n := uint32(len(buf))
		if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) == nil &&
			strings.EqualFold(filepath.Clean(windows.UTF16ToString(buf[:n])), target) {
			windows.TerminateProcess(h, 0)
		}
		windows.CloseHandle(h)
	}
}

// sameFile reports whether two files have identical contents.
func sameFile(a, b string) bool {
	ha, err1 := fileHash(a)
	hb, err2 := fileHash(b)
	return err1 == nil && err2 == nil && ha == hb
}

func fileHash(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// showRunning asks the running instance to open its settings page, retrying
// briefly in case it is still starting up.
func showRunning(dd string) error {
	var err error
	for i := 0; i < 10; i++ {
		if err = callRunning(dd, "/api/show"); err == nil {
			return nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	return err
}

// ---- install / update ----

func hiddenCmd(name string, args ...string) *exec.Cmd {
	c := exec.Command(name, args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	return c
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func runInstall(dd string) {
	dir, dst := installDir(), installedExe()
	// Same version already installed (e.g. the download was opened twice):
	// just bring up the running copy instead of reinstalling it.
	if sameFile(exePath(), dst) {
		if instanceRunning() {
			if showRunning(dd) != nil {
				messageBox("PocketLauncher is already running. Use the tray icon to open settings.", appName)
			}
			return
		}
		c := exec.Command(dst)
		c.Dir = dir
		if err := c.Start(); err != nil {
			fatalf("Could not start PocketLauncher: %v", err)
		}
		return
	}
	stopRunning(dd)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fatalf("Install failed: %v", err)
	}
	var err error
	for i := 0; i < 10; i++ { // the old copy may need a moment to release the file
		if err = copyFile(exePath(), dst); err == nil {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if err != nil {
		fatalf("PocketLauncher could not be installed because the existing copy is still in use.\n\nQuit PocketLauncher from the tray icon and run the installer again.\n\nDetails: %v", err)
	}

	if k, _, err := registry.CreateKey(registry.CURRENT_USER, runKeyPath, registry.SET_VALUE); err == nil {
		k.SetStringValue(appName, `"`+dst+`" --background`)
		k.Close()
	}
	if k, _, err := registry.CreateKey(registry.CURRENT_USER, uninstallKeyPath, registry.SET_VALUE); err == nil {
		k.SetStringValue("DisplayName", appName)
		k.SetStringValue("DisplayVersion", version)
		k.SetStringValue("Publisher", appName)
		k.SetStringValue("DisplayIcon", dst)
		k.SetStringValue("UninstallString", `"`+dst+`" --uninstall`)
		k.SetDWordValue("NoModify", 1)
		k.SetDWordValue("NoRepair", 1)
		k.Close()
	}
	createShortcut(shortcutPath(), dst, dir)

	c := exec.Command(dst)
	c.Dir = dir
	if err := c.Start(); err != nil {
		fatalf("Installed, but could not start: %v", err)
	}
}

func psQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

func createShortcut(lnk, target, workDir string) {
	os.MkdirAll(filepath.Dir(lnk), 0o755)
	script := fmt.Sprintf("$s=(New-Object -ComObject WScript.Shell).CreateShortcut(%s);$s.TargetPath=%s;$s.WorkingDirectory=%s;$s.IconLocation=%s;$s.Save()",
		psQuote(lnk), psQuote(target), psQuote(workDir), psQuote(target))
	hiddenCmd("powershell", "-NoProfile", "-NonInteractive", "-Command", script).Run()
}

// ---- uninstall ----

func runUninstall(dd string) {
	stopRunning(dd)
	if k, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.SET_VALUE); err == nil {
		k.DeleteValue(appName)
		k.Close()
	}
	registry.DeleteKey(registry.CURRENT_USER, uninstallKeyPath)
	os.Remove(shortcutPath())
	for i := 0; i < 5; i++ {
		if os.RemoveAll(dd) == nil {
			break
		}
		time.Sleep(300 * time.Millisecond)
	}
	messageBox("PocketLauncher was removed.", appName)
	// Only delete the exe if it is the installed copy.
	if runningFromInstallDir() {
		cmd := fmt.Sprintf(`ping 127.0.0.1 -n 3 >nul & del "%s" & rmdir "%s"`, installedExe(), installDir())
		c := exec.Command("cmd.exe")
		c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow, CmdLine: "cmd.exe /c " + cmd}
		c.Start()
	}
}
