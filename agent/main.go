package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows"
)

// Set at build time with -ldflags "-X main.name=value".
var (
	version      = "dev"
	defaultRelay = "ws://127.0.0.1:8787"
	webAppURL    = "http://127.0.0.1:8080/"
	repoURL      = "https://github.com/OWNER/pocket-launcher"
)

const (
	appName   = "PocketLauncher"
	mutexName = `Local\PocketLauncher.SingleInstance`
)

var (
	flagBackground = flag.Bool("background", false, "start silently in the tray")
	flagUninstall  = flag.Bool("uninstall", false, "remove PocketLauncher")
	flagNoInstall  = flag.Bool("no-install", false, "run from the current location without installing (dev)")
	flagDataDir    = flag.String("data-dir", "", "override the data directory (dev)")
)

// App is the shared state of the running agent.
type App struct {
	dataDir string
	mu      sync.RWMutex
	cfg     Config

	relay *Relay
	ui    *UIServer
	stop  context.CancelFunc
}

func dataDir() string {
	if *flagDataDir != "" {
		p, err := filepath.Abs(*flagDataDir)
		if err == nil {
			return p
		}
		return *flagDataDir
	}
	return filepath.Join(os.Getenv("APPDATA"), appName)
}

func (a *App) configPath() string { return filepath.Join(a.dataDir, "config.json") }

// Config returns a copy of the current configuration.
func (a *App) Config() Config {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.cfg.clone()
}

// update applies fn to the config, saves it, and returns any error from fn or saving.
func (a *App) update(fn func(c *Config) error) error {
	a.mu.Lock()
	next := a.cfg.clone()
	if err := fn(&next); err != nil {
		a.mu.Unlock()
		return err
	}
	if err := saveConfig(a.configPath(), next); err != nil {
		a.mu.Unlock()
		return err
	}
	a.cfg = next
	a.mu.Unlock()
	return nil
}

func (a *App) pairingLink() string {
	cfg := a.Config()
	base := strings.TrimRight(webAppURL, "/") + "/"
	return base + "#k=" + cfg.Key + "&r=" + queryEscape(cfg.Relay)
}

func (a *App) setButtons(list []Button) error {
	norm, err := normalizeButtons(list)
	if err != nil {
		return err
	}
	if err := a.update(func(c *Config) error { c.Buttons = norm; return nil }); err != nil {
		return err
	}
	a.relay.BroadcastButtons()
	return nil
}

func (a *App) setPaused(p bool) error {
	if err := a.update(func(c *Config) error { c.Paused = p; return nil }); err != nil {
		return err
	}
	a.relay.Reconnect()
	refreshTray()
	return nil
}

func (a *App) unpair() error {
	k, err := newSecret()
	if err != nil {
		return err
	}
	if err := a.update(func(c *Config) error { c.Key = b64.EncodeToString(k); return nil }); err != nil {
		return err
	}
	logf("all phones unpaired (new key)")
	a.relay.Reconnect()
	return nil
}

// loadOrInit reads the config, creating it (new key, detected apps) on first run.
func (a *App) loadOrInit() (firstRun bool, err error) {
	cfg, err := loadConfig(a.configPath())
	if err != nil {
		if !os.IsNotExist(err) {
			logf("config unreadable, starting fresh: %v", err)
		}
		k, kerr := newSecret()
		if kerr != nil {
			return false, kerr
		}
		cfg = Config{Version: 1, Relay: defaultRelay, Key: b64.EncodeToString(k), Buttons: defaultButtons()}
		detectApps(cfg.Buttons)
		a.cfg = cfg
		return true, saveConfig(a.configPath(), cfg)
	}
	if _, kerr := cfg.keys(); kerr != nil {
		k, _ := newSecret()
		cfg.Key = b64.EncodeToString(k)
	}
	if cfg.Relay == "" {
		cfg.Relay = defaultRelay
	}
	if norm, nerr := normalizeButtons(cfg.Buttons); nerr == nil {
		cfg.Buttons = norm
	} else {
		logf("config buttons invalid (%v); resetting to defaults", nerr)
		cfg.Buttons = defaultButtons()
	}
	detectApps(cfg.Buttons)
	cfg.Version = 1
	a.cfg = cfg
	return false, saveConfig(a.configPath(), cfg)
}

func main() {
	flag.Parse()
	dd := dataDir()

	if *flagUninstall {
		runUninstall(dd)
		return
	}
	if !*flagNoInstall && !runningFromInstallDir() {
		runInstall(dd)
		return
	}

	// A dev copy with its own data dir may run next to the installed one.
	if !(*flagNoInstall && *flagDataDir != "") {
		mutex, already := acquireInstance()
		if already {
			if !*flagBackground {
				if err := showRunning(dd); err != nil {
					messageBox("PocketLauncher is already running but did not respond. Quit it from the tray icon and start it again.", appName)
				}
			}
			return
		}
		defer windows.CloseHandle(mutex)
	}

	if err := os.MkdirAll(dd, 0o700); err != nil {
		messageBox("Cannot create data folder: "+err.Error(), appName)
		return
	}
	initLog(dd)
	logf("starting %s %s", appName, version)

	ctx, cancel := context.WithCancel(context.Background())
	app := &App{dataDir: dd, stop: cancel}
	first, err := app.loadOrInit()
	if err != nil {
		logf("config error: %v", err)
		messageBox("Could not read or write settings: "+err.Error(), appName)
		return
	}
	app.relay = newRelay(app)
	app.relay.onStatus = refreshTray
	app.ui = newUIServer(app)
	if err := app.ui.Start(); err != nil {
		logf("ui server: %v", err)
		messageBox("Could not start the settings server: "+err.Error(), appName)
		return
	}
	defer os.Remove(filepath.Join(dd, "ui.json"))
	go app.relay.Run(ctx)

	if first || !*flagBackground {
		app.ui.OpenSettings()
	}
	runTray(app) // blocks until Quit
	cancel()
	app.ui.Stop()
	time.Sleep(100 * time.Millisecond)
	logf("bye")
}

func fatalf(format string, a ...any) {
	messageBox(fmt.Sprintf(format, a...), appName)
	os.Exit(1)
}
