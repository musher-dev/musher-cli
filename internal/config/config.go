// Package config handles Musher configuration.
package config

import (
	"context"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/paths"
)

type contextKey struct{}

// WithContext stores the Config in the given context.
func WithContext(ctx context.Context, cfg *Config) context.Context {
	return context.WithValue(ctx, contextKey{}, cfg)
}

// FromContext retrieves the Config from context, or returns a freshly loaded one.
func FromContext(ctx context.Context) *Config {
	if cfg, ok := ctx.Value(contextKey{}).(*Config); ok {
		return cfg
	}

	return Load()
}

const (
	// DefaultAPIURL is the default Musher API endpoint.
	DefaultAPIURL = "https://api.musher.dev"
	// musherDomain is the domain that Musher serves every environment under.
	musherDomain = "musher.dev"
	// DefaultUpdateCheckInterval is the default background update check interval.
	DefaultUpdateCheckInterval = "24h"
	// DefaultDeployTimeout is how long 'musher deploy' watches before giving up.
	DefaultDeployTimeout = "15m"
	// DefaultBuildPlatform is the platform images are built for. Compute hosts are
	// x86_64 Linux, so building for the workstation's own architecture (arm64 on
	// Apple Silicon) would produce images the platform cannot run.
	DefaultBuildPlatform = "linux/amd64"
	// DefaultAPIRetries is the default number of retry attempts for retryable requests.
	DefaultAPIRetries = 4
)

const (
	minIntervalDuration = 1 * time.Second
	configFileName      = "config"
	configFileType      = "yaml"
	envPrefix           = "MUSHER"
)

// defaults is the single source of truth for recognized keys and their default
// values. TestNoDeadConfigKeys asserts this stays in sync with the accessors, so
// a key can never be half-removed.
var defaults = map[string]any{
	"api.url":               DefaultAPIURL,
	"api.retries":           DefaultAPIRetries,
	"network.ca_cert_file":  "",
	"update.auto_apply":     true,
	"update.check_interval": DefaultUpdateCheckInterval,
	"experimental":          false,
	"context.organization":  "",
	"context.environment":   "",
	"deploy.wait":           true,
	"deploy.timeout":        DefaultDeployTimeout,
	"deploy.size":           "",
	"build.repository":      "",
	"build.platform":        DefaultBuildPlatform,
	"build.buildkit_host":   "",
}

// retiredKeys were recognized by earlier versions and are now inert. They are
// listed explicitly so 'config list' and 'doctor' can tell the user their
// config.yaml contains dead entries rather than silently ignoring them.
var retiredKeys = map[string]string{
	"oci.registry_url":         "the bundle registry was removed from the platform",
	"harness.scrollback_lines": "harnesses were removed from the CLI",
}

// IsKnownKey reports whether key is a recognized configuration key.
func IsKnownKey(key string) bool {
	_, ok := defaults[key]

	return ok
}

// RetiredKeyReason returns why a key is no longer used, and whether it is retired.
func RetiredKeyReason(key string) (string, bool) {
	reason, ok := retiredKeys[key]

	return reason, ok
}

// Overrides carries values that outrank every other configuration source.
//
// The API key is deliberately held outside the settings, so that Config.Set can never
// write a credential to disk.
type Overrides struct {
	APIURL  string
	APIKey  string
	Profile string
	// Organization is from --org.
	Organization string
}

// Config holds the Musher configuration.
type Config struct {
	values         *settings
	profile        string // Active profile name ("" for default).
	apiKeyOverride string // From --api-key; never persisted.
	organization   string // From --org; never persisted.
}

// APIKeyOverride returns the API key supplied via --api-key, or "" if unset.
func (c *Config) APIKeyOverride() string { return c.apiKeyOverride }

// Load reads configuration from all sources using the default profile.
func Load() *Config {
	return LoadWithOverrides(Overrides{})
}

// LoadWithOverrides reads configuration and applies explicit overrides on top.
//
// Precedence, highest first: overrides (flags) > MUSHER_* env > profile config >
// base config > defaults.
func LoadWithOverrides(opts Overrides) *Config {
	cfg := &Config{values: newSettings(), apiKeyOverride: opts.APIKey, organization: opts.Organization}

	if path, err := cfg.file(); err == nil {
		if base, readErr := readFile(path); readErr == nil {
			cfg.values.file = base
		} else {
			slog.Default().Warn("error reading config file", "component", "config", "error", readErr.Error())
		}
	}

	if profile := strings.TrimSpace(opts.Profile); profile != "" && profile != DefaultProfile {
		cfg.mergeProfile(profile)
	}

	// Flags outrank everything, including env.
	if opts.APIURL != "" {
		put(cfg.values.set, "api.url", opts.APIURL)
	}

	return cfg
}

// mergeProfile layers a named profile's config file over the base config.
func (c *Config) mergeProfile(profile string) {
	c.profile = profile

	path, err := c.file()
	if err != nil {
		return
	}

	over, err := readFile(path)
	if err != nil {
		slog.Default().Debug("no profile config merged",
			"component", "config", "profile", profile, "error", err.Error())

		return
	}

	merge(c.values.file, over)
}

// Get returns a configuration value.
func (c *Config) Get(key string) any {
	return c.values.get(key)
}

// GetString returns a configuration value as string.
func (c *Config) GetString(key string) string {
	return toText(c.values.get(key))
}

// GetInt returns a configuration value as int.
func (c *Config) GetInt(key string) int {
	return toNumber(c.values.get(key))
}

// Set sets a configuration value and writes it to the active profile's file, which is
// the one that is read. It changes that one key: what came from a default, a flag, the
// environment or the base configuration is not copied into the file.
func (c *Config) Set(key string, value any) error {
	path, err := c.file()
	if err != nil {
		return err
	}

	if err = os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return repoerrors.Errorf("create config directory: %w", err)
	}

	// A file that cannot be read is left alone: writing would drop what it holds.
	content, err := readFile(path)
	if err != nil {
		return err
	}

	// Through settings, so that the file has the key once, whichever way it was written.
	file := &settings{set: map[string]any{}, file: content}
	put(file.set, key, value)

	if err := writeFile(path, file.all()); err != nil {
		return err
	}

	put(c.values.set, key, value)

	return nil
}

// file is the active profile's config file. The base file may have another name than
// config.yaml, and to write that beside it would hide it, or change nothing.
func (c *Config) file() (string, error) {
	dir, err := c.dir()
	if err != nil {
		return "", err
	}

	usual := filepath.Join(dir, configFileName+"."+configFileType)
	if c.ActiveProfileName() != DefaultProfile {
		return usual, nil
	}

	if found := findFile(dir); found != "" {
		return found, nil
	}

	return usual, nil
}

// dir is the directory of the active profile's config file.
func (c *Config) dir() (string, error) {
	if c.ActiveProfileName() != DefaultProfile {
		return ProfileConfigDir(c.profile)
	}

	configDir, err := paths.ConfigRoot()
	if err != nil {
		return "", repoerrors.Errorf("resolve config directory: %w", err)
	}

	// A variable in this path is filled in, and in that of a profile it is not.
	return os.ExpandEnv(configDir), nil
}

// All returns all configuration as a map.
func (c *Config) All() map[string]any {
	return c.values.all()
}

// APIURL returns the configured API URL.
func (c *Config) APIURL() string {
	return c.GetString("api.url")
}

// ConsoleURL returns the address of a page of the Console that belongs to the
// API in use, such as https://console.staging.musher.dev/forgot-password, or ""
// when the API's host does not follow Musher's own naming and so names none.
func (c *Config) ConsoleURL(path string) string {
	api, err := url.Parse(c.APIURL())
	if err != nil {
		return ""
	}

	domain, ok := strings.CutPrefix(api.Host, "api.")
	if !ok || (domain != musherDomain && !strings.HasSuffix(domain, "."+musherDomain)) {
		return ""
	}

	return "https://console." + domain + path
}

// CACertFile returns the optional custom CA certificate bundle path.
func (c *Config) CACertFile() string {
	return strings.TrimSpace(c.GetString("network.ca_cert_file"))
}

// Organization returns the configured default organization (id or handle).
func (c *Config) Organization() string {
	return strings.TrimSpace(c.GetString("context.organization"))
}

// Environment returns the configured default deployment environment name.
func (c *Config) Environment() string {
	return strings.TrimSpace(c.GetString("context.environment"))
}

// DeployWait reports whether deploy watches to completion by default.
func (c *Config) DeployWait() bool {
	return toBool(c.values.get("deploy.wait"))
}

// DeployTimeout returns how long deploy watches before giving up.
func (c *Config) DeployTimeout() time.Duration {
	return c.parseDuration("deploy.timeout", 15*time.Minute)
}

// DeploySize returns the default compute profile slug, or "" to let the server choose.
func (c *Config) DeploySize() string {
	return strings.TrimSpace(c.GetString("deploy.size"))
}

// BuildRepository returns the default image repository builds push to, or "".
func (c *Config) BuildRepository() string {
	return strings.TrimSpace(c.GetString("build.repository"))
}

// BuildPlatform returns the platform images are built for.
func (c *Config) BuildPlatform() string {
	if platform := strings.TrimSpace(c.GetString("build.platform")); platform != "" {
		return platform
	}

	return DefaultBuildPlatform
}

// BuildKitHost returns the configured standalone buildkitd address, or "" to
// use the environment or the Docker Engine's embedded BuildKit.
func (c *Config) BuildKitHost() string {
	return strings.TrimSpace(c.GetString("build.buildkit_host"))
}

// APIRetries returns the number of attempts for retryable requests.
func (c *Config) APIRetries() int {
	if n := c.GetInt("api.retries"); n > 0 {
		return n
	}

	return DefaultAPIRetries
}

// UnrecognizedKeys returns keys present in the loaded config that this version
// no longer uses, so callers can tell the user instead of silently ignoring them.
func (c *Config) UnrecognizedKeys() []string {
	var found []string

	for key := range c.values.all() {
		collectRetired(key, c.values.get(key), &found)
	}

	sort.Strings(found)

	return found
}

func collectRetired(prefix string, value any, found *[]string) {
	if _, retired := retiredKeys[prefix]; retired {
		*found = append(*found, prefix)

		return
	}

	nested, ok := value.(map[string]any)
	if !ok {
		return
	}

	for key, child := range nested {
		collectRetired(prefix+"."+key, child, found)
	}
}

// Experimental returns whether experimental features are enabled.
func (c *Config) Experimental() bool {
	return toBool(c.values.get("experimental"))
}

// UpdateAutoApply returns whether background auto-apply is enabled.
func (c *Config) UpdateAutoApply() bool {
	return toBool(c.values.get("update.auto_apply"))
}

// UpdateCheckInterval returns the configured background update check interval.
func (c *Config) UpdateCheckInterval() time.Duration {
	return c.parseDuration("update.check_interval", 24*time.Hour)
}

func (c *Config) parseDuration(key string, fallback time.Duration) time.Duration {
	raw := c.GetString(key)
	if raw == "" {
		return fallback
	}

	if d, err := time.ParseDuration(raw); err == nil {
		if d < minIntervalDuration {
			return fallback
		}

		return d
	}

	return fallback
}
