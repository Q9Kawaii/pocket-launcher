package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	maxButtons = 24
	maxLabel   = 24
)

var (
	idRe          = regexp.MustCompile(`^[a-z0-9_-]{1,24}$`)
	validIcons    = map[string]bool{"youtube": true, "discord": true, "riot": true, "steam": true, "web": true, "app": true}
	allowedSchema = map[string]bool{"http": true, "https": true, "steam": true, "discord": true}
	allowedExt    = map[string]bool{".exe": true, ".lnk": true, ".url": true}
	deniedExt     = map[string]bool{".bat": true, ".cmd": true, ".ps1": true, ".vbs": true, ".js": true, ".jse": true,
		".wsf": true, ".hta": true, ".msi": true, ".scr": true, ".com": true, ".pif": true}
	builtinIDs = map[string]bool{"yt": true, "discord": true, "steam": true, "riot": true}
)

type Action struct {
	Type   string   `json:"type"`
	Target string   `json:"target,omitempty"`
	Args   []string `json:"args,omitempty"`
}

type Button struct {
	ID      string  `json:"id"`
	Label   string  `json:"label"`
	Icon    string  `json:"icon"`
	Enabled bool    `json:"enabled"`
	Action  Action  `json:"action"`
	Double  *Action `json:"double"`
}

type Config struct {
	Version int      `json:"version"`
	Relay   string   `json:"relay"`
	Key     string   `json:"key"`
	Paused  bool     `json:"paused"`
	Buttons []Button `json:"buttons"`
}

func (c Config) clone() Config {
	b, _ := json.Marshal(c)
	var out Config
	json.Unmarshal(b, &out)
	return out
}

func (c Config) keys() (keys, error) {
	k, err := b64.DecodeString(c.Key)
	if err != nil || len(k) != 32 {
		return keys{}, errors.New("invalid key in config")
	}
	return deriveKeys(k), nil
}

func loadConfig(path string) (Config, error) {
	var c Config
	b, err := os.ReadFile(path)
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return c, err
	}
	return c, nil
}

func saveConfig(path string, c Config) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func defaultButtons() []Button {
	return []Button{
		{ID: "yt", Label: "YouTube", Icon: "youtube", Action: Action{Type: "url", Target: "https://www.youtube.com"}, Double: &Action{Type: "close_tab"}, Enabled: true},
		{ID: "discord", Label: "Discord", Icon: "discord", Action: Action{Type: "program"}},
		{ID: "steam", Label: "Steam", Icon: "steam", Action: Action{Type: "program"}},
		{ID: "riot", Label: "Riot Client", Icon: "riot", Action: Action{Type: "program"}},
	}
}

// validateAction checks an action against the allow-lists. Empty targets are
// allowed (the button then simply cannot be enabled).
func validateAction(a Action) error {
	switch a.Type {
	case "url":
		if a.Target == "" {
			return nil
		}
		if len(a.Target) > 2048 {
			return errors.New("URL too long")
		}
		u, err := url.Parse(a.Target)
		if err != nil || u.Scheme == "" {
			return errors.New("invalid URL")
		}
		sc := strings.ToLower(u.Scheme)
		if !allowedSchema[sc] {
			return fmt.Errorf("URL scheme %q is not allowed", sc)
		}
		if (sc == "http" || sc == "https") && u.Host == "" {
			return errors.New("URL has no host")
		}
		return nil
	case "program":
		if a.Target == "" {
			return nil
		}
		if len(a.Target) > 1024 || !filepath.IsAbs(a.Target) {
			return errors.New("program path must be absolute")
		}
		ext := strings.ToLower(filepath.Ext(a.Target))
		if deniedExt[ext] || !allowedExt[ext] {
			return fmt.Errorf("file type %q is not allowed", ext)
		}
		if len(a.Args) > 16 {
			return errors.New("too many arguments")
		}
		for _, s := range a.Args {
			if len(s) > 512 {
				return errors.New("argument too long")
			}
		}
		return nil
	}
	return fmt.Errorf("unknown action type %q", a.Type)
}

// normalizeButtons validates and cleans a full button list.
func normalizeButtons(in []Button) ([]Button, error) {
	if len(in) > maxButtons {
		return nil, fmt.Errorf("at most %d buttons", maxButtons)
	}
	seen := map[string]bool{}
	out := make([]Button, 0, len(in))
	for _, b := range in {
		if !idRe.MatchString(b.ID) {
			return nil, fmt.Errorf("invalid button id %q", b.ID)
		}
		if seen[b.ID] {
			return nil, fmt.Errorf("duplicate button id %q", b.ID)
		}
		seen[b.ID] = true
		b.Label = strings.TrimSpace(b.Label)
		if b.Label == "" || utf8.RuneCountInString(b.Label) > maxLabel {
			return nil, fmt.Errorf("label for %q must be 1-%d characters", b.ID, maxLabel)
		}
		if !validIcons[b.Icon] {
			return nil, fmt.Errorf("invalid icon %q", b.Icon)
		}
		if err := validateAction(b.Action); err != nil {
			return nil, fmt.Errorf("%s: %w", b.Label, err)
		}
		if b.Action.Type == "url" {
			b.Action.Args = nil
		}
		if b.Action.Target == "" {
			b.Enabled = false
		}
		if b.Double != nil {
			if b.Double.Type != "close_tab" {
				return nil, errors.New("invalid double-tap action")
			}
			b.Double = &Action{Type: "close_tab"}
		}
		out = append(out, b)
	}
	return out, nil
}
