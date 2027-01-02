// Package healthreport is the shape of an agent's health report and its words, as both
// APIs of the platform that take one have it: the public one, and the relay of an agent
// that is hosted on Musher. It makes no request, so that what reports to one of them
// reaches nothing of the other's.
package healthreport

// The words of an agent health report. It has no others: a report never holds
// text that somebody wrote.
const (
	// These are the kinds of the harnesses this CLI reads.
	HarnessClaudeCode = "CLAUDE_CODE"
	HarnessCodex      = "CODEX"
	// HarnessOpenClaw is one that the platform takes no reports of yet.
	HarnessOpenClaw = "OPENCLAW"
	// HarnessHermes is another.
	HarnessHermes = "HERMES"

	SystemLinux   = "LINUX"
	SystemMacOS   = "MACOS"
	SystemWindows = "WINDOWS"

	AgentWorks   = "WORKING"
	AgentWaits   = "WAITING"
	AgentIdle    = "IDLE"
	AgentUnknown = "UNKNOWN"

	// A condition is true when all is well.
	ConditionTrue    = "TRUE"
	ConditionFalse   = "FALSE"
	ConditionUnknown = "UNKNOWN"
)

// What the conditions of an agent health report are about.
const (
	HarnessReady     = "HARNESS_READY"
	HarnessSignedIn  = "HARNESS_SIGNED_IN"
	WithinUsageLimit = "WITHIN_USAGE_LIMIT"
	MachineHealthy   = "MACHINE_HEALTHY"
	ChannelConnected = "CHANNEL_CONNECTED"
	WorkBackedUp     = "WORK_BACKED_UP"
)

// Why a condition of an agent health report is false.
const (
	ReasonNotInstalled  = "NotInstalled"
	ReasonNotAnswering  = "NotAnswering"
	ReasonSignedOut     = "SignedOut"
	ReasonSignInExpired = "SignInExpired"
	ReasonLimitReached  = "LimitReached"
	ReasonDiskLow       = "DiskLow"
	ReasonMemoryLow     = "MemoryLow"
	ReasonDisconnected  = "Disconnected"
	ReasonOverdue       = "Overdue"
)

// TakesReportsOf reports whether the platform takes a report from an agent on a kind of
// harness. It refuses the whole report for a kind it does not have. contract_test.go holds
// this to the released API, so a kind joins here with the contract that has it.
func TakesReportsOf(kind string) bool {
	return kind == HarnessClaudeCode || kind == HarnessCodex
}

// AgentHealthReport is how a self-hosted agent is, as the CLI beside it
// last read it. A time that is not known is null.
type AgentHealthReport struct {
	Reporter   AgentReporter    `json:"reporter"`
	Harness    AgentHarness     `json:"harness"`
	Working    AgentWorking     `json:"working"`
	Conditions []AgentCondition `json:"conditions"`
	// Computer is null when nothing was read of it.
	Computer *AgentComputer `json:"computer"`
	// Charter is left out by a reporter that does not know.
	Charter    *AgentCharter `json:"charter,omitempty"`
	ObservedAt APITime       `json:"observedAt"`
}

// The most of each that the platform takes. It refuses the whole report for a figure
// above, and for more in use than there is.
const (
	AgentMostVCPUs = 4096
	AgentMostBytes = 1 << 50
)

// AgentComputer is how much the agent has of its computer, and uses. What was not read
// is null.
type AgentComputer struct {
	VCPUs            *float64 `json:"vcpus"`
	CPUUsedPercent   *float64 `json:"cpuUsedPercent"`
	MemoryTotalBytes *int64   `json:"memoryTotalBytes"`
	MemoryUsedBytes  *int64   `json:"memoryUsedBytes"`
	DiskTotalBytes   *int64   `json:"diskTotalBytes"`
	DiskUsedBytes    *int64   `json:"diskUsedBytes"`
}

// What a report says of an agent's charter.
const (
	CharterTold    = "TOLD"
	CharterNotTold = "NOT_TOLD"
	CharterUnknown = "UNKNOWN"

	CharterNoSpec      = "NO_SPEC"
	CharterSettingsOff = "SETTINGS_OFF"
	CharterTooLong     = "TOO_LONG"
)

// AgentCharter is whether the harness was told the agent's charter when it started.
type AgentCharter struct {
	State string `json:"state"`
	// Reason is null unless State is CharterNotTold.
	Reason *string `json:"reason"`
	ReadAt APITime `json:"readAt"`
}

// AgentReporter is the running copy of this CLI that reports.
type AgentReporter struct {
	ReporterID      string  `json:"reporterId"`
	StartedAt       APITime `json:"startedAt"`
	Version         string  `json:"version"`
	OperatingSystem string  `json:"operatingSystem"`
}

// AgentHarness is the program that runs the agent's conversations.
type AgentHarness struct {
	Kind string `json:"kind"`
	// Version is null when the harness did not say.
	Version         *string `json:"version"`
	SignInExpiresAt APITime `json:"signInExpiresAt"`
}

// AgentWorking is what the agent's conversations are doing, taken together.
type AgentWorking struct {
	State                string  `json:"state"`
	Since                APITime `json:"since"`
	ConversationsWorking int     `json:"conversationsWorking"`
	ConversationsWaiting int     `json:"conversationsWaiting"`
	ConversationsIdle    int     `json:"conversationsIdle"`
}

// AgentCondition is one thing that was checked beside the agent.
type AgentCondition struct {
	Type   string `json:"type"`
	Status string `json:"status"`
	// Reason is null unless Status is ConditionFalse, and may be null then too.
	Reason   *string `json:"reason"`
	Since    APITime `json:"since"`
	ResetsAt APITime `json:"resetsAt"`
}

// AgentHealthReceipt says how long a report stands, and when to send the next.
type AgentHealthReceipt struct {
	InForceUntil           APITime `json:"inForceUntil"`
	NextReportAfterSeconds int     `json:"nextReportAfterSeconds"`
}
