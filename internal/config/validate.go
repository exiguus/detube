package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// Command names known to the CLI; validation is scoped per command.
const (
	CommandServe   = "serve"
	CommandArchive = "archive"
	CommandSitegen = "sitegen"
	CommandRun     = "run"
	CommandNotify  = "notify"
	CommandImport  = "import"
)

// minPort and maxPort bound the valid PORT range.
const (
	minPort = 1
	maxPort = 65535
)

// Validate checks the settings the given command actually uses and returns
// all problems joined into one error, so the command fails before any work
// begins. Unknown commands return nil so the usage error takes precedence.
func (c Config) Validate(command string) error {
	var errs []error
	switch command {
	case CommandServe:
		errs = append(errs, c.validateWeb()...)
	case CommandArchive:
		errs = append(errs, c.validateArchive()...)
	case CommandSitegen:
		errs = append(errs, validateBaseURL(c.Web.BaseURL))
	case CommandRun:
		errs = append(errs, c.validateArchive()...)
		errs = append(errs, validateBaseURL(c.Web.BaseURL))
	case CommandNotify:
		errs = append(errs, c.validateNotify()...)
	case CommandImport:
		errs = append(errs, c.validateImport()...)
	default:
		return nil
	}
	return errors.Join(errs...)
}

// validateWeb checks the HTTP server settings (serve command).
func (c Config) validateWeb() []error {
	var errs []error
	port, err := strconv.Atoi(c.Web.Port)
	if err != nil || port < minPort || port > maxPort {
		errs = append(errs, fmt.Errorf("PORT %q is not a number between %d and %d", c.Web.Port, minPort, maxPort))
	}
	if _, perr := LoadTrustedProxies(); perr != nil {
		errs = append(errs, fmt.Errorf("TRUSTED_PROXIES: %w", perr))
	}
	errs = append(errs, validateBaseURL(c.Web.BaseURL))
	return errs
}

// validateArchive checks the settings the archive command relies on: the URL
// list file must be readable and the yt-dlp binary must be found in PATH.
func (c Config) validateArchive() []error {
	var errs []error
	info, err := os.Stat(c.Archive.URLFile)
	if err != nil {
		errs = append(errs, fmt.Errorf("DETUBE_URL_FILE %q: %w", c.Archive.URLFile, err))
	} else if info.IsDir() {
		errs = append(errs, fmt.Errorf("DETUBE_URL_FILE %q is a directory", c.Archive.URLFile))
	}
	if _, lerr := exec.LookPath(c.Archive.YtdlpBin); lerr != nil {
		errs = append(errs, fmt.Errorf("DETUBE_YTDLP %q not found in PATH: %w", c.Archive.YtdlpBin, lerr))
	}
	return errs
}

// validateNotify checks the settings the notify command relies on: the
// Telegram bot credentials must be set and the base URL must be absolute
// (the digest links to the local video pages).
func (c Config) validateNotify() []error {
	var errs []error
	if c.Notify.Token == "" {
		errs = append(errs, fmt.Errorf("TELEGRAM_TOKEN is required for the %q command: set it in .env", CommandNotify))
	}
	if c.Notify.ChatID == "" {
		errs = append(
			errs,
			fmt.Errorf("TELEGRAM_CHAT_ID is required for the %q command: set it in .env", CommandNotify),
		)
	}
	errs = append(errs, validateBaseURL(c.Web.BaseURL))
	return errs
}

// validateImport checks the Miniflux credentials and the optional URL file
// used by the import command. A missing URL file is valid so the first import
// can create it; an existing directory or other stat failure is not.
func (c Config) validateImport() []error {
	var errs []error
	if strings.TrimSpace(c.Miniflux.URL) == "" {
		errs = append(errs, fmt.Errorf("MINIFLUX_URL is required for the %q command: set it in .env", CommandImport))
	} else if err := validateMinifluxURL(c.Miniflux.URL); err != nil {
		errs = append(errs, err)
	}
	if strings.TrimSpace(c.Miniflux.APIKey) == "" {
		errs = append(
			errs,
			fmt.Errorf("MINIFLUX_API_KEY is required for the %q command: set it in .env", CommandImport),
		)
	}
	if err := validateImportURLFile(c.Archive.URLFile); err != nil {
		errs = append(errs, err)
	}
	return errs
}

// validateMinifluxURL checks the API base without echoing its value, which
// may identify a private Miniflux instance or contain user information.
func validateMinifluxURL(rawURL string) error {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Host == "" || parsed.User != nil ||
		(parsed.Scheme != "http" && parsed.Scheme != "https") ||
		parsed.RawQuery != "" || parsed.Fragment != "" {
		return errors.New("MINIFLUX_URL must be an absolute http(s) base URL without query or fragment")
	}
	return nil
}

// validateImportURLFile allows a missing file but rejects an existing
// directory or a path that cannot be inspected.
func validateImportURLFile(path string) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("DETUBE_URL_FILE must not be empty for the import command")
	}
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("DETUBE_URL_FILE %q: %w", path, err)
	}
	if info.IsDir() {
		return fmt.Errorf("DETUBE_URL_FILE %q is a directory", path)
	}
	return nil
}

// validateBaseURL checks that the public base URL is an absolute http(s)
// URL; OpenGraph tags and links break silently otherwise.
func validateBaseURL(baseURL string) error {
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return fmt.Errorf("WEB_BASE_URL %q is not an absolute http(s) URL", baseURL)
	}
	return nil
}

// commandUsesWeb reports whether the command serves or builds web content
// and therefore cares about the web settings.
func commandUsesWeb(command string) bool {
	switch command {
	case CommandServe, CommandSitegen, CommandRun, CommandNotify:
		return true
	default:
		return false
	}
}

// warnValue builds a fallback warning for one invalid environment value.
func warnValue(key, raw string) error {
	return fmt.Errorf("%s=%q is invalid, falling back to the default", key, strings.TrimSpace(raw))
}
