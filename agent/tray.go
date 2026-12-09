package main

import (
	_ "embed"
	"strings"
	"sync"

	"fyne.io/systray"
)

//go:embed icon.ico
var iconData []byte

var (
	trayMu    sync.Mutex
	trayReady bool
	trayApp   *App
	pauseItem *systray.MenuItem
)

func quitApp() { systray.Quit() }

func trayText(status string) string {
	switch status {
	case statusConnected:
		return "Connected"
	case statusConnecting:
		return "Connecting"
	case statusPaused:
		return "Paused"
	}
	return "Offline"
}

// refreshTray updates tooltip and the pause item; safe to call from anywhere.
func refreshTray() {
	trayMu.Lock()
	defer trayMu.Unlock()
	if !trayReady || trayApp == nil {
		return
	}
	systray.SetTooltip(appName + " - " + trayText(trayApp.relay.Status()))
	if pauseItem != nil {
		if trayApp.Config().Paused {
			pauseItem.SetTitle("Resume")
		} else {
			pauseItem.SetTitle("Pause")
		}
	}
}

func runTray(app *App) {
	trayApp = app
	systray.Run(func() {
		systray.SetIcon(iconData)
		systray.SetTitle(appName)
		systray.SetOnTapped(app.ui.OpenSettings)
		open := systray.AddMenuItem("Open settings", "")
		pause := systray.AddMenuItem("Pause", "")
		unpair := systray.AddMenuItem("Unpair all phones", "")
		update := systray.AddMenuItem("Check for updates", "")
		systray.AddSeparator()
		quit := systray.AddMenuItem("Quit", "")

		trayMu.Lock()
		pauseItem = pause
		trayReady = true
		trayMu.Unlock()
		refreshTray()

		go func() {
			for {
				select {
				case <-open.ClickedCh:
					app.ui.OpenSettings()
				case <-pause.ClickedCh:
					app.setPaused(!app.Config().Paused)
				case <-unpair.ClickedCh:
					if confirmBox("Unpair all phones? They will stop working until they scan the new QR code.", appName) {
						app.unpair()
					}
				case <-update.ClickedCh:
					shellOpen(strings.TrimRight(repoURL, "/")+"/releases/latest", "", "")
				case <-quit.ClickedCh:
					systray.Quit()
					return
				}
			}
		}()
	}, func() {})
}
