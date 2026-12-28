package main

import (
	"os"
	"path/filepath"
	"strings"
)

// Config holds the settings of the server. The environment variables and their defaults are the
// original's (src/config.ts).
type Config struct {
	// BaseURL is the Personal API host.
	BaseURL string
	// APIKeyFile holds the personal API key, used when GARMIN_PERSONAL_API_KEY is not set.
	APIKeyFile string
	// DataDir is the folder for .FIT files and the exercise catalogue.
	DataDir string
}

const defaultBaseURL = "https://personal.connectapi.garmin.com"

func homeDir() string {
	// os.homedir() of Node.js: HOME, else the home of the user database
	if h := os.Getenv("HOME"); h != "" {
		return h
	}
	h, _ := os.UserHomeDir()
	return h
}

// loadConfig reads the environment. An empty variable counts as not set, as in the original.
func loadConfig(getenv func(string) string) Config {
	or := func(v, d string) string {
		if v != "" {
			return v
		}
		return d
	}
	return Config{
		BaseURL:    or(getenv("GARMIN_BASE_URL"), defaultBaseURL),
		APIKeyFile: pathOr(getenv("GARMIN_API_KEY_FILE"), ".config/garmin-mcp/api-key"),
		DataDir:    pathOr(getenv("GARMIN_DATA_DIR"), "workspace/garmin-data"),
	}
}

// pathOr is the absolute path of a variable, or the default under the home folder when it is empty.
// "~" is the home folder, as in a shell: no shell reads a client's JSON configuration.
func pathOr(value, fallback string) string {
	if value == "" {
		return filepath.Join(homeDir(), fallback)
	}
	if value == "~" || strings.HasPrefix(value, "~/") {
		value = homeDir() + value[1:]
	}
	abs, err := filepath.Abs(value)
	if err != nil {
		return value
	}
	return abs
}
