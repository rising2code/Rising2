package main

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"strconv"

	"go.yaml.in/yaml/v3"
)

// SettingsFile sits next to the exe, so the settings travel with it.
const SettingsFile = "r2_saved_settings.yaml"

const settingsHeader = "# Rising2 Launcher settings. Close the launcher before editing. Delete this file to reset.\n"

// Settings is a key/value store in a YAML file. The page (`store` in ui/app.js) and the window
// position (window_*, win32_windows.go) share it; both write from the UI thread.
type Settings struct {
	Path   string
	Values map[string]string
	Err    error // why the file couldn't be read; Update then refuses, so a typo never loses the file
}

// LoadSettings reads the file; a missing one just means defaults.
func LoadSettings(path string) *Settings {
	s := &Settings{Path: path, Values: map[string]string{}}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s
	}
	if err == nil {
		err = yaml.Unmarshal(b, &s.Values)
	}
	if err != nil {
		s.Err = M("err.settingsRead", "file", SettingsFile, "err", err.Error())
	}
	if err != nil || s.Values == nil { // broken, or only comments
		s.Values = map[string]string{}
	}
	return s
}

// Int reads a whole number; ok is false if it is missing or not a number.
func (s *Settings) Int(key string) (n int, ok bool) {
	n, err := strconv.Atoi(s.Values[key])
	return n, err == nil
}

// Update merges the changes in and rewrites the file, via a temp file so a crash can't
// leave half of it.
func (s *Settings) Update(changes map[string]string) error {
	if s.Err != nil {
		return s.Err
	}
	values := maps.Clone(s.Values)
	maps.Copy(values, changes)
	b, err := yaml.Marshal(values)
	if err == nil {
		tmp := s.Path + ".tmp"
		if err = os.WriteFile(tmp, append([]byte(settingsHeader), b...), 0o644); err == nil {
			err = os.Rename(tmp, s.Path)
		}
		if err != nil {
			os.Remove(tmp)
		}
	}
	if err != nil {
		return M("err.settingsWrite", "file", SettingsFile, "err", err.Error())
	}
	s.Values = values
	return nil
}
