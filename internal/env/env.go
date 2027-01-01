// Package env centralizes environment variable access for musher.
//
// All production reads of process environment variables go through this
// package so that the set of variables musher consults is greppable in one
// place and so that lint rules can forbid stray os.Getenv calls.
//
// Test code (_test.go) is exempt and may use os.Getenv / t.Setenv directly.
package env

import "os"

// Known environment variables read by musher. Keep this list as the single
// source of truth — add a constant here before introducing a new env var.
const (
	// APIKey is the API token used to authenticate against the Musher API.
	APIKey = "MUSHER_API_KEY" //nolint:gosec // G101: env var name, not a credential
	// Home overrides the root for musher's XDG-style directories.
	Home = "MUSHER_HOME"
	// ConfigHome, DataHome, StateHome and CacheHome override one directory each.
	ConfigHome = "MUSHER_CONFIG_HOME"
	DataHome   = "MUSHER_DATA_HOME"
	StateHome  = "MUSHER_STATE_HOME"
	CacheHome  = "MUSHER_CACHE_HOME"
	// RuntimeDir overrides the per-user runtime directory.
	RuntimeDir = "MUSHER_RUNTIME_DIR"
	// UpdateDisabled, when set to a truthy value, disables self-update checks.
	UpdateDisabled = "MUSHER_UPDATE_DISABLED"
	// Profile selects the active configuration profile.
	Profile = "MUSHER_PROFILE"
	// Org selects the organization to act in.
	Org = "MUSHER_ORG"
	// Environment selects the deployment environment to target.
	Environment = "MUSHER_ENV"

	// JSON forces machine-readable output.
	JSON = "MUSHER_JSON"
	// Quiet suppresses non-essential diagnostics.
	Quiet = "MUSHER_QUIET"
	// NoInput disables interactive prompts.
	NoInput = "MUSHER_NO_INPUT"
	// NoTUI keeps a bare `musher` from opening the interactive terminal UI.
	NoTUI = "MUSHER_NO_TUI"

	// LogLevel sets the structured log level.
	LogLevel = "MUSHER_LOG_LEVEL"
	// LogFormat selects the structured log encoding.
	LogFormat = "MUSHER_LOG_FORMAT"
	// LogFile sets an optional structured log sink.
	LogFile = "MUSHER_LOG_FILE"
	// LogStderr controls whether structured logs also go to stderr.
	LogStderr = "MUSHER_LOG_STDERR"

	// APIURL is the Musher API endpoint. In runner mode it is the only source
	// of the API URL besides the guest's inputs file.
	APIURL = "MUSHER_API_URL"
	// InputsFile is the guest's inputs file (runner mode): a JSON object with
	// api_url and snapshot_id or build_id, written by the host agent.
	InputsFile = "MUSHER_INPUTS_FILE"
	// ResultsFile is where a runner command writes its results for the host
	// agent (runner mode).
	ResultsFile = "MUSHER_RESULTS_FILE"
	// RegistryHost is the registry `musher runner self-test` probes.
	RegistryHost = "MUSHER_REGISTRY_HOST"
	// ChatRelayURL is the address of the relay between a hosted agent and Musher.
	ChatRelayURL = "MUSHER_CHAT_RELAY_URL"
	// ChatKey is the key of that relay, and ChatKeyFile a file that holds it.
	ChatKey     = "MUSHER_CHAT_KEY"
	ChatKeyFile = "MUSHER_CHAT_KEY_FILE"
	// HermesHome is where a Hermes agent keeps its files, and HermesManagedDir where an
	// organization keeps settings of Hermes that count for more.
	HermesHome       = "HERMES_HOME"
	HermesManagedDir = "HERMES_MANAGED_DIR"
	// OpenClawStateDir is where an OpenClaw agent keeps its files, and OpenClawPassword
	// the password of its gateway.
	OpenClawStateDir = "OPENCLAW_STATE_DIR"
	OpenClawPassword = "OPENCLAW_GATEWAY_PASSWORD"
	// OpenCodePassword is the password of an OpenCode agent's server.
	OpenCodePassword = "OPENCODE_PASSWORD"
	// AgentBriefed is set by `musher agent run` for the harness it starts, and read by
	// nobody here. It says that the harness was handed an agent's briefing, and holds the
	// agent's slug, so that what else would introduce the agent can leave it out.
	AgentBriefed = "MUSHER_AGENT_BRIEFED"
	// CodexHome is where Codex keeps a person's sign-in and settings.
	CodexHome = "CODEX_HOME"
	// OpenClawConfigPath is the file of OpenClaw's settings.
	OpenClawConfigPath = "OPENCLAW_CONFIG_PATH"
	// OpenClawIncludeRoots are the folders that OpenClaw may include settings from.
	OpenClawIncludeRoots = "OPENCLAW_INCLUDE_ROOTS"
	// TmpDir is the process's scratch directory; the guest points it at /scratch.
	TmpDir = "TMPDIR"

	// XDGRuntimeDir is the standard XDG runtime directory.
	XDGRuntimeDir = "XDG_RUNTIME_DIR"

	// Browser is the command that opens a link, where there is one to prefer.
	Browser = "BROWSER"
	// SSHConnection is set in a session that came in over SSH.
	SSHConnection = "SSH_CONNECTION"
	// Display and WaylandDisplay are set where a Linux desktop can be reached.
	Display        = "DISPLAY"
	WaylandDisplay = "WAYLAND_DISPLAY"
	// WSLDistro is set inside the Windows Subsystem for Linux.
	WSLDistro = "WSL_DISTRO_NAME"

	// CI is set by virtually every continuous-integration runner.
	CI = "CI"
	// SudoUser is set by sudo and used to detect privilege escalation.
	SudoUser = "SUDO_USER"
	// NoColor disables colorized output when set (any value).
	NoColor = "NO_COLOR"
	// Term is the terminal type, consulted to detect dumb terminals.
	Term = "TERM"

	// GitHubToken is consulted by the self-updater to avoid rate limits.
	GitHubToken = "GITHUB_TOKEN" //nolint:gosec // G101: env var name, not a credential

	// BuildKitHost is the musher-specific address of a standalone buildkitd. It
	// outranks the generic BUILDKIT_HOST.
	BuildKitHost = "MUSHER_BUILDKIT_HOST"
	// GenericBuildKitHost is the address of a standalone buildkitd, as read by
	// buildctl and buildx.
	GenericBuildKitHost = "BUILDKIT_HOST"
	// SourceDateEpoch is the reproducible-builds convention for the time a build
	// gives its output, in seconds since 1970.
	SourceDateEpoch = "SOURCE_DATE_EPOCH"
	// DockerHost is the Docker Engine endpoint, as read by the docker CLI.
	DockerHost = "DOCKER_HOST"
	// DockerContext selects a docker CLI context by name.
	DockerContext = "DOCKER_CONTEXT"
	// DockerConfig is the docker configuration directory; runner mode points
	// it at a private directory on the scratch disk.
	DockerConfig = "DOCKER_CONFIG"
)

// Get returns the value of the named environment variable, or "" if unset.
func Get(key string) string {
	return os.Getenv(key)
}

// Lookup returns the value of the named environment variable and whether it
// was present in the environment (matching os.LookupEnv semantics).
func Lookup(key string) (string, bool) {
	return os.LookupEnv(key)
}

// GetDefault returns the value of the named environment variable, or fallback
// if it is unset or empty.
func GetDefault(key, fallback string) string {
	if v := Get(key); v != "" {
		return v
	}

	return fallback
}
