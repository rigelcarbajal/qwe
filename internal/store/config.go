package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

const configFile = "config.json"

// Space is a registered folder that holds projects.
type Space struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// Config is everything qwe remembers outside the spaces themselves.
type Config struct {
	Spaces     []Space `json:"spaces"`
	Default    string  `json:"default,omitempty"`
	LastNumber int     `json:"last_number"`
}

// LoadConfig reads the configuration in dir. A missing file is an empty one.
func LoadConfig(dir string) (Config, error) {
	path, err := configPath(dir)
	if err != nil {
		return Config{}, err
	}
	var c Config
	if err := readJSON(path, &c); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Config{}, fmt.Errorf("read configuration: %w", err)
	}
	return c, nil
}

// configPath follows a symlinked config file, as dotfiles managers create.
func configPath(dir string) (string, error) {
	path := filepath.Join(dir, configFile)
	target, err := filepath.EvalSymlinks(path)
	if errors.Is(err, fs.ErrNotExist) {
		return path, nil
	}
	return target, err
}

// SaveConfig replaces the configuration in dir.
func SaveConfig(dir string, c Config) error {
	data, err := encode(c)
	if err != nil {
		return err
	}
	if err := WriteFile(filepath.Join(dir, configFile), data, 0o600); err != nil {
		return fmt.Errorf("save configuration: %w", err)
	}
	return nil
}

// RemoveConfig deletes the configuration. It keeps dir if it holds other files.
func RemoveConfig(dir string) error {
	for _, name := range []string{configFile, lockFile} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove configuration: %w", err)
		}
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) || len(entries) > 0 {
		return nil
	}
	return errors.Join(err, os.Remove(dir))
}
