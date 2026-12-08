package config

import (
	"os"
	"path/filepath"
)

const AppDirName = "Airlock"

// ConfigDir returns the persistent configuration directory (%APPDATA%\Airlock).
func ConfigDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, AppDirName), nil
}

// RuntimeDir returns the volatile runtime directory (%LOCALAPPDATA%\Airlock\runtime).
func RuntimeDir() (string, error) {
	localAppData := os.Getenv("LOCALAPPDATA")
	if localAppData == "" {
		cacheDir, err := os.UserCacheDir()
		if err != nil {
			return "", err
		}
		localAppData = cacheDir
	}
	return filepath.Join(localAppData, AppDirName, "runtime"), nil
}

// EnsureDirs creates both configuration and runtime directories if absent.
func EnsureDirs() (cfgDir string, rtDir string, err error) {
	cfgDir, err = ConfigDir()
	if err != nil {
		return "", "", err
	}
	if err = os.MkdirAll(cfgDir, 0o700); err != nil {
		return "", "", err
	}
	rtDir, err = RuntimeDir()
	if err != nil {
		return "", "", err
	}
	if err = os.MkdirAll(rtDir, 0o700); err != nil {
		return "", "", err
	}
	return cfgDir, rtDir, nil
}
