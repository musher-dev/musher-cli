// Package paths resolves musher runtime, config, cache, and state paths.
package paths

import (
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/musher-dev/musher-cli/internal/env"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

const (
	appName     = "musher"
	receiptName = "install-receipt"
)

// dataFallbackDir is where data goes under a home folder.
var dataFallbackDir = filepath.Join(".local", "share")

// resolveRoot implements the 3-tier resolution order:
//  1. MUSHER_<TYPE>_HOME — used as-is (must be absolute)
//  2. MUSHER_HOME/<suffix>  (must be absolute)
//  3. XDG env → OS func → $HOME/<fallback> (appends /musher)
func resolveRoot(brandedEnv, musherHomeSuffix, xdgEnv string, osFn func() (string, error), homeFallbackDir string) (string, error) {
	if branded := env.Get(brandedEnv); branded != "" {
		if !filepath.IsAbs(branded) {
			return "", repoerrors.Errorf("%s must be an absolute path", brandedEnv)
		}

		return filepath.Clean(branded), nil
	}

	if musherHome := env.Get(env.Home); musherHome != "" {
		if !filepath.IsAbs(musherHome) {
			return "", errors.New("MUSHER_HOME must be an absolute path")
		}

		return filepath.Join(musherHome, musherHomeSuffix), nil
	}

	if xdg := env.Get(xdgEnv); xdg != "" && filepath.IsAbs(xdg) {
		return filepath.Join(xdg, appName), nil
	}

	root, err := osFn()
	if err == nil && root != "" {
		return filepath.Join(root, appName), nil
	}

	home, homeErr := os.UserHomeDir()
	if homeErr == nil && home != "" {
		return filepath.Join(home, homeFallbackDir, appName), nil
	}

	if err != nil {
		return "", err
	}

	return "", errors.New("resolve user home directory")
}

func configRoot() (string, error) {
	return resolveRoot(env.ConfigHome, "config", "XDG_CONFIG_HOME", os.UserConfigDir, ".config")
}

func dataRoot() (string, error) {
	noOSDefault := func() (string, error) {
		return "", errors.New("no OS data directory function")
	}

	return resolveRoot(env.DataHome, "data", "XDG_DATA_HOME", noOSDefault, dataFallbackDir)
}

func stateRoot() (string, error) {
	noOSDefault := func() (string, error) {
		return "", errors.New("no OS state directory function")
	}

	return resolveRoot(env.StateHome, "state", "XDG_STATE_HOME", noOSDefault, filepath.Join(".local", "state"))
}

func cacheRoot() (string, error) {
	return resolveRoot(env.CacheHome, "cache", "XDG_CACHE_HOME", os.UserCacheDir, ".cache")
}

// ConfigRoot returns the user config root directory for Musher.
func ConfigRoot() (string, error) {
	return configRoot()
}

// DataRoot returns the user data root directory for Musher.
func DataRoot() (string, error) {
	return dataRoot()
}

// StateRoot returns the user state root directory for Musher.
func StateRoot() (string, error) {
	return stateRoot()
}

// CacheRoot returns the user cache root directory for Musher.
func CacheRoot() (string, error) {
	return cacheRoot()
}

// RuntimeRoot returns the runtime directory for Musher (lock files, sockets, etc.).
func RuntimeRoot() (string, error) {
	if branded := env.Get(env.RuntimeDir); branded != "" {
		if !filepath.IsAbs(branded) {
			return "", errors.New("MUSHER_RUNTIME_DIR must be an absolute path")
		}

		return filepath.Clean(branded), nil
	}

	if musherHome := env.Get(env.Home); musherHome != "" {
		if !filepath.IsAbs(musherHome) {
			return "", errors.New("MUSHER_HOME must be an absolute path")
		}

		return filepath.Join(musherHome, "run"), nil
	}

	if runtime.GOOS == "linux" {
		if xdg := env.Get(env.XDGRuntimeDir); xdg != "" && filepath.IsAbs(xdg) {
			return filepath.Join(xdg, appName), nil
		}
	}

	return filepath.Join(os.TempDir(), appName, "run"), nil
}

// RuntimeDir returns a subdirectory of the runtime root.
func RuntimeDir(sub string) (string, error) {
	root, err := RuntimeRoot()
	if err != nil {
		return "", err
	}

	return filepath.Join(root, sub), nil
}

// LogsDir returns the default log directory for Musher.
func LogsDir() (string, error) {
	root, err := stateRoot()
	if err != nil {
		return "", err
	}

	return filepath.Join(root, "logs"), nil
}

// DefaultLogFile returns the default log file path for Musher.
func DefaultLogFile() (string, error) {
	logsDir, err := LogsDir()
	if err != nil {
		return "", err
	}

	return filepath.Join(logsDir, "musher.log"), nil
}

// UpdateStateFile returns the update state file path.
func UpdateStateFile() (string, error) {
	root, err := stateRoot()
	if err != nil {
		return "", err
	}

	return filepath.Join(root, "update-check.json"), nil
}

// InstallReceiptFile returns the file in which the installer names the copy of
// musher it installed.
func InstallReceiptFile() (string, error) {
	root, err := dataRoot()
	if err != nil {
		return "", err
	}

	return filepath.Join(root, receiptName), nil
}

// InstallReceiptFileOf returns the same file of somebody else, who has the home folder and
// set none of the variables that move it.
func InstallReceiptFileOf(home string) string {
	return filepath.Join(home, dataFallbackDir, appName, receiptName)
}

// AgentReporterFile returns the file that keeps the random id this machine's agent
// health reporter goes by.
func AgentReporterFile() (string, error) {
	root, err := stateRoot()
	if err != nil {
		return "", err
	}

	return filepath.Join(root, "agent", "reporter-id"), nil
}

// AgentSpecsToldDir returns the directory that keeps of which agents a person on this
// machine was told that their spec is sent to Musher.
func AgentSpecsToldDir() (string, error) {
	root, err := stateRoot()
	if err != nil {
		return "", err
	}

	return filepath.Join(root, "agent", "specs-told"), nil
}

// AgentCharterFile returns the file in which `musher agent run` notes whether the agent
// was told its charter. It is state, and not with the files of a run: in the image of a
// hosted agent the harness has a runtime directory of its own, and the chat bridge beside
// it finds only the home that both have.
func AgentCharterFile() (string, error) {
	root, err := stateRoot()
	if err != nil {
		return "", err
	}

	return filepath.Join(root, "agent", "charter.json"), nil
}

// AgentConditionsDir returns the directory where other programs of the same user
// leave what they know about the agent, for the health reporter to pass on.
func AgentConditionsDir() (string, error) {
	return RuntimeDir(filepath.Join("agent", "conditions.d"))
}

// AgentRunsDir returns the directory that holds a directory for each agent that musher
// started and that still runs.
func AgentRunsDir() (string, error) {
	return RuntimeDir(filepath.Join("agent", "runs"))
}

// HostIDFromURL parses the API URL and returns a filesystem-safe host identifier.
// Port is omitted when it is the default for the scheme (443 for https, 80 for http).
// Non-default ports are separated by underscore: "host_port".
func HostIDFromURL(apiURL string) (string, error) {
	parsed, err := url.Parse(apiURL)
	if err != nil {
		return "", repoerrors.Errorf("parse API URL: %w", err)
	}

	hostname := parsed.Hostname()
	if hostname == "" {
		return "", repoerrors.Errorf("API URL has no hostname: %s", apiURL)
	}

	port := parsed.Port()
	if port == "" || isDefaultPort(parsed.Scheme, port) {
		return hostname, nil
	}

	return hostname + "_" + port, nil
}

// KeyringServiceFromURL returns the keyring service name for the given API URL.
// Format: "musher/{hostname}" or "musher/{hostname}:{port}" for non-default ports.
func KeyringServiceFromURL(apiURL string) (string, error) {
	parsed, err := url.Parse(apiURL)
	if err != nil {
		return "", repoerrors.Errorf("parse API URL: %w", err)
	}

	hostname := parsed.Hostname()
	if hostname == "" {
		return "", repoerrors.Errorf("API URL has no hostname: %s", apiURL)
	}

	port := parsed.Port()
	if port == "" || isDefaultPort(parsed.Scheme, port) {
		return "musher/" + hostname, nil
	}

	return "musher/" + net.JoinHostPort(hostname, port), nil
}

// CredentialFilePath returns the host-scoped credential file path.
func CredentialFilePath(hostID string) (string, error) {
	root, err := dataRoot()
	if err != nil {
		return "", err
	}

	return filepath.Join(root, "credentials", hostID, "api-key"), nil
}

// BundleCacheDir returns the cache directory for a specific bundle version.
func BundleCacheDir(namespace, slug, version string) (string, error) {
	root, err := cacheRoot()
	if err != nil {
		return "", err
	}

	return filepath.Join(root, "bundles", namespace, slug, version), nil
}

// OCIStoreDir returns the OCI store directory for Musher.
func OCIStoreDir() (string, error) {
	root, err := dataRoot()
	if err != nil {
		return "", err
	}

	return filepath.Join(root, "oci"), nil
}

// BlobCacheDir returns the content-addressable blob cache directory.
func BlobCacheDir() (string, error) {
	root, err := cacheRoot()
	if err != nil {
		return "", err
	}

	return filepath.Join(root, "blobs"), nil
}

// ManifestCacheDir returns the bundle manifest cache directory.
func ManifestCacheDir() (string, error) {
	root, err := cacheRoot()
	if err != nil {
		return "", err
	}

	return filepath.Join(root, "manifests"), nil
}

// TranscriptDir returns the session transcript storage directory.
func TranscriptDir() (string, error) {
	root, err := stateRoot()
	if err != nil {
		return "", err
	}

	return filepath.Join(root, "transcripts"), nil
}

// InstalledBundlesDir returns the directory for bundle installation tracking data.
func InstalledBundlesDir() (string, error) {
	root, err := dataRoot()
	if err != nil {
		return "", err
	}

	return filepath.Join(root, "installed"), nil
}

// WorklistFile returns the file that holds this machine's worklists.
func WorklistFile() (string, error) {
	root, err := dataRoot()
	if err != nil {
		return "", err
	}

	return filepath.Join(root, "work", "worklists.db"), nil
}

func isDefaultPort(scheme, port string) bool {
	return (strings.EqualFold(scheme, "https") && port == "443") ||
		(strings.EqualFold(scheme, "http") && port == "80")
}

// ExpandTilde replaces a leading "~/" with the user's home directory.
func ExpandTilde(path string) (string, error) {
	if !strings.HasPrefix(path, "~/") && path != "~" {
		return path, nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "", repoerrors.Errorf("expand home directory: %w", err)
	}

	if path == "~" {
		return home, nil
	}

	return filepath.Join(home, path[2:]), nil
}
