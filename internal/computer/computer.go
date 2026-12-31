// Package computer reads what is known of the machine that musher runs on: what it is,
// for the briefing of an agent started here (agent v2 §10.2), and how much of it is in
// use, for the health report.
//
// Every fact is observed. One that cannot be read, or that would be a guess, is left
// out. Nothing here uses the network or starts a program.
package computer

import (
	"os"
	"strings"
	"unicode/utf8"
)

// Computer is one running computer as its host observes it. Its shape is the
// specification's interfaces/computer.schema.json, without the accelerators, which
// only a program of their maker's can name.
type Computer struct {
	Isolation Isolation `json:"isolation,omitempty"`
	// DevContainer is only ever true: that a container was not made from a
	// devcontainer.json cannot be told from inside it.
	DevContainer    bool             `json:"devContainer,omitempty"`
	OS              *OperatingSystem `json:"os,omitempty"`
	CPUArchitecture string           `json:"cpuArchitecture,omitempty"`
	// VCPUs and MemoryMiB are what a program here may use, which a limit may set below
	// what the machine has.
	VCPUs     float64 `json:"vcpus,omitempty"`
	MemoryMiB uint64  `json:"memoryMiB,omitempty"`
	// DiskGiB is the size of the disk that holds the folder the work is in.
	DiskGiB uint64 `json:"diskGiB,omitempty"`
}

// Isolation is the innermost layer that a program runs in.
type Isolation string

// The layers that can be told from inside.
const (
	NoIsolation    Isolation = "NONE"
	Container      Isolation = "CONTAINER"
	VirtualMachine Isolation = "VIRTUAL_MACHINE"
)

// OperatingSystem is the system that a program sees, which in a container is the
// container's.
type OperatingSystem struct {
	Family  string `json:"family"`
	Name    string `json:"name,omitempty"`
	Version string `json:"version,omitempty"`
}

// The families the specification knows and this program runs on. Any other is OTHER.
const (
	familyLinux   = "LINUX"
	familyMacOS   = "MACOS"
	familyWindows = "WINDOWS"
	familyOther   = "OTHER"
)

const (
	kibibyte = 1 << 10
	mebibyte = 1 << 20
	gibibyte = 1 << 30

	// The specification's limits, in characters.
	longestName    = 200
	longestVersion = 100
)

// Read observes this computer. work is the folder the agent works in.
func Read(work string) *Computer {
	return readUnder("/", work)
}

// architectures are the instruction sets the specification names, by Go's name. It is
// what this program runs on, so an emulated one is what every program here sees.
var architectures = map[string]string{"amd64": "x86_64", "arm64": "arm64"}

func exists(path string) bool {
	_, err := os.Stat(path)

	return err == nil
}

// systemOf reads who made a Linux system, and its version, from its os-release file.
func systemOf(release string) *OperatingSystem {
	stated := map[string]string{}

	for line := range strings.Lines(release) {
		if name, value, found := strings.Cut(strings.TrimSpace(line), "="); found {
			stated[name] = strings.Trim(value, `"'`)
		}
	}

	return &OperatingSystem{
		Family: familyLinux, Name: known(stated["NAME"], longestName), Version: known(stated["VERSION_ID"], longestVersion),
	}
}

// known is a text the briefing can hold, or "".
func known(text string, longest int) string {
	text = strings.Join(strings.Fields(text), " ")
	if utf8.RuneCountInString(text) > longest {
		return ""
	}

	return text
}
