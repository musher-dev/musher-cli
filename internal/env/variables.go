package env

// Variable is an environment variable that a person may set.
type Variable struct {
	Name        string
	Description string
}

// Variables are the environment variables that people may set, for the product docs.
// Each configuration key has one as well, which internal/config names. The test beside
// this lists the variables that are left out.
func Variables() []Variable {
	return []Variable{
		{APIKey, "The API key to sign in with. It wins over a stored sign-in"},
		{Org, "The organization to act in, like --org"},
		{Environment, "The environment to deploy into"},
		{Profile, "The configuration profile, like --profile"},
		{BuildKitHost, "The address of a separate BuildKit server"},
		{JSON, "1 prints JSON, like --json"},
		{Quiet, "1 prints less, like --quiet"},
		{NoInput, "1 never asks a question, like --no-input"},
		{NoTUI, "1 keeps musher on its own from opening the interactive screen, like --no-tui"},
		{UpdateDisabled, "1 turns off the search for new versions, and the updates"},
		{LogLevel, "How much is logged: error, warn, info or debug"},
		{LogFormat, "How the log is written: json or text"},
		{LogFile, "A file to write the log to"},
		{LogStderr, "Whether the log goes to standard error: auto, on or off"},
		{Home, "The folder that holds config, data, state, cache and run, as an absolute path"},
		{ConfigHome, "The folder of the configuration, as an absolute path"},
		{DataHome, "The folder of the stored credentials when there is no keyring, as an absolute path"},
		{StateHome, "The folder of the log, as an absolute path"},
		{CacheHome, "The folder of what can be fetched again, as an absolute path"},
		{RuntimeDir, "The folder of what lasts until the machine restarts, as an absolute path"},
		{CI, "true or 1 stops musher from asking questions and from updating itself"},
		{NoColor, "Any value turns colors off"},
		{Browser, "The command that opens a link"},
		{GitHubToken, "A GitHub token for update checks, which GitHub limits without one"},
		{DockerHost, "The Docker Engine to build with, as for docker"},
		{DockerContext, "The Docker context to build with, as for docker"},
		{DockerConfig, "The folder of Docker's configuration and registry logins, as for docker"},
		{GenericBuildKitHost, "The address of a separate BuildKit server, as for buildctl"},
		{SourceDateEpoch, "The time a built image carries, in seconds since 1970"},
	}
}
