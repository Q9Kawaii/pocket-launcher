package main

import (
	"encoding/json"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows/registry"
)

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func detectDiscord() (Action, bool) {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		return Action{}, false
	}
	p := filepath.Join(base, "Discord", "Update.exe")
	if fileExists(p) {
		return Action{Type: "program", Target: p, Args: []string{"--processStart", "Discord.exe"}}, true
	}
	return Action{}, false
}

func detectSteam() (Action, bool) {
	if k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Valve\Steam`, registry.QUERY_VALUE); err == nil {
		defer k.Close()
		if v, _, err := k.GetStringValue("SteamExe"); err == nil && v != "" {
			p := filepath.FromSlash(v)
			if fileExists(p) {
				return Action{Type: "program", Target: p}, true
			}
		}
	}
	p := `C:\Program Files (x86)\Steam\steam.exe`
	if fileExists(p) {
		return Action{Type: "program", Target: p}, true
	}
	return Action{}, false
}

func detectRiot() (Action, bool) {
	if pd := os.Getenv("ProgramData"); pd != "" {
		if b, err := os.ReadFile(filepath.Join(pd, "Riot Games", "RiotClientInstalls.json")); err == nil {
			var v struct {
				Default string `json:"rc_default"`
			}
			if json.Unmarshal(b, &v) == nil && v.Default != "" {
				p := filepath.FromSlash(v.Default)
				if fileExists(p) {
					return Action{Type: "program", Target: p}, true
				}
			}
		}
	}
	p := `C:\Riot Games\Riot Client\RiotClientServices.exe`
	if fileExists(p) {
		return Action{Type: "program", Target: p}, true
	}
	return Action{}, false
}

// detectApps fills in the target of built-in buttons that have none yet.
// It returns true if anything changed.
func detectApps(buttons []Button) bool {
	changed := false
	for i := range buttons {
		b := &buttons[i]
		if b.Action.Target != "" {
			continue
		}
		var act Action
		var ok bool
		switch b.ID {
		case "discord":
			act, ok = detectDiscord()
		case "steam":
			act, ok = detectSteam()
		case "riot":
			act, ok = detectRiot()
		}
		if ok {
			b.Action = act
			b.Enabled = true
			changed = true
		}
	}
	return changed
}
