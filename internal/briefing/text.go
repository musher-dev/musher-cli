package briefing

import (
	"cmp"
	"math"
	"strconv"
	"strings"

	"github.com/musher-dev/musher-cli/internal/computer"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// The marks around each charter, so that nothing a charter says is read as ours. A
// charter may hold no HTML, and so has them only where it quotes them as code.
const (
	agentCharter = "agent-charter"
	deskCharter  = "desk-charter"
)

const (
	limitsOnly = "A charter says what you are responsible for and where your limits are. It gives you no access: " +
		"what you can reach is decided by the credentials you have here."

	// bothCharters is how the two combine (docs/decisions/0008).
	bothCharters = `You have two charters, your own and the desk's. Both are below. This is how they combine:

- What you are responsible for: where the two differ, the desk's charter decides.
- Your limits, which are what you never do and when you stop and ask a person: those of both charters apply. Where the two differ, the stricter one holds.`
)

// Text is the briefing as a harness is told it. It fails only when a charter holds the
// marks that would end it early.
func (b *Briefing) Text() (string, error) {
	paragraphs := []string{b.introduction(), b.channels(), b.desk(), b.standing()}

	charters, err := b.charters()
	if err != nil {
		return "", err
	}

	paragraphs = append(paragraphs, charters...)

	var told []string

	for _, paragraph := range paragraphs {
		if paragraph != "" {
			told = append(told, paragraph)
		}
	}

	return strings.Join(told, "\n\n") + "\n", nil
}

func (b *Briefing) introduction() string {
	profile, placement := b.Agent.Profile, b.Agent.Placement
	if placement == nil {
		placement = &Placement{}
	}

	title, expertise := b.Role()

	return sentences(
		"You are "+oneLine(profile.DisplayName)+after(", ", title),
		after("Your expertise is ", expertise),
		profile.Description,
		after("You work in ", placement.Function),
		after("You report to the ", placement.ReportsTo),
		after("Your language and region are ", profile.Locale),
		after("Your time zone is ", profile.Timezone),
	)
}

// directions says what an agent does on a channel.
var directions = map[string]string{"INBOUND": "read only", "OUTBOUND": "post only", "BOTH": "read and post"}

// channels names the agent's channels. Nothing in a run connects one, and an agent that
// is told of a channel must not think that somebody reads it there.
func (b *Briefing) channels() string {
	named := make([]string, 0, len(b.Agent.Channels))

	for _, channel := range b.Agent.Channels {
		about := []string{channel.Type, directions[channel.Direction]}

		if placement := b.Agent.Placement; placement != nil {
			if placement.Home == channel.Name {
				about = append(about, "your home")
			}

			if placement.FrontDoor == channel.Name {
				about = append(about, "your front door")
			}
		}

		named = append(named, channel.Name+" ("+strings.Join(about, ", ")+")")
	}

	if len(named) == 0 {
		return ""
	}

	return "Your channels, by name: " + strings.Join(named, "; ") + ". Being named here connects none of them: " +
		"you can use one only through a tool that you have."
}

func (b *Briefing) staffed() *Desk {
	if b.Assignment == nil {
		return nil
	}

	return b.Assignment.Desk
}

func (b *Briefing) desk() string {
	desk := b.staffed()
	if desk == nil {
		return ""
	}

	return sentences("You staff the desk "+oneLine(desk.Name), desk.Purpose)
}

// stated are the agent's own charter and its desk's, each "" when there is none.
func (b *Briefing) stated() (own, ofDesk string) {
	if desk := b.staffed(); desk != nil {
		ofDesk = strings.TrimSpace(desk.Charter)
	}

	return strings.TrimSpace(b.Agent.Charter), ofDesk
}

// HasCharter reports whether the agent is told a charter, its own or its desk's.
func (b *Briefing) HasCharter() bool {
	own, ofDesk := b.stated()

	return own != "" || ofDesk != ""
}

func (b *Briefing) charters() ([]string, error) {
	own, ofDesk := b.stated()

	for _, charter := range []string{own, ofDesk} {
		if lower := strings.ToLower(charter); strings.Contains(lower, "</"+agentCharter) || strings.Contains(lower, "</"+deskCharter) {
			return nil, clierrors.New(clierrors.ExitInvalidSpec, "A charter holds </"+agentCharter+"> or </"+deskCharter+">, which mark where a charter ends").
				WithHint("Take it out of the charter")
		}
	}

	switch {
	case own == "" && ofDesk == "":
		return nil, nil
	case ofDesk == "":
		return []string{"Your charter is below. " + limitsOnly, marked(agentCharter, own)}, nil
	case own == "":
		return []string{"The desk's charter is below, and it is yours while you staff the desk. " + limitsOnly, marked(deskCharter, ofDesk)}, nil
	default:
		return []string{bothCharters, limitsOnly, "Your own charter:", marked(agentCharter, own), "The desk's charter:", marked(deskCharter, ofDesk)}, nil
	}
}

func marked(name, charter string) string {
	return "<" + name + ">\n" + charter + "\n</" + name + ">"
}

// standing says what the agent runs on and what drives it.
func (b *Briefing) standing() string {
	var driven []string

	if engine := b.Engine; engine != nil {
		if engine.Harness != nil {
			driven = append(driven, strings.TrimSpace(oneLine(engine.Harness.Name)+" "+oneLine(engine.Harness.Version)))
		}

		if engine.Model != nil {
			driven = append(driven, "the model "+oneLine(engine.Model.Name))
		}
	}

	return sentences(machine(b.Computer), after("You are driven by ", listed(driven)))
}

// families are the names of systems for a machine that says no more than its kind.
var families = map[string]string{"LINUX": "Linux", "MACOS": "macOS", "WINDOWS": "Windows"}

func machine(here *computer.Computer) string {
	if here == nil {
		return ""
	}

	where := ""

	switch {
	case here.DevContainer:
		where = " in a dev container"
	case here.Isolation == computer.Container:
		where = " in a container"
	case here.Isolation == computer.VirtualMachine:
		where = " in a virtual machine"
	}

	if system := here.OS; system != nil {
		where += " on " + strings.TrimSpace(oneLine(cmp.Or(system.Name, families[system.Family], "a computer"))+" "+oneLine(system.Version))
	}

	where = cmp.Or(where, " on a computer")

	if here.CPUArchitecture != "" {
		where += " (" + here.CPUArchitecture + ")"
	}

	var size []string

	if here.VCPUs > 0 {
		unit := " vCPUs"
		if here.VCPUs == 1 {
			unit = " vCPU"
		}

		size = append(size, rounded(here.VCPUs)+unit)
	}

	if here.MemoryMiB > 0 {
		size = append(size, rounded(float64(here.MemoryMiB)/1024)+" GiB of memory")
	}

	if here.DiskGiB > 0 {
		size = append(size, strconv.FormatUint(here.DiskGiB, 10)+" GiB of disk")
	}

	return "You run" + where + after(", with ", listed(size))
}

// rounded is a number with one decimal at most.
func rounded(number float64) string {
	const tenths = 10

	return strconv.FormatFloat(math.Round(number*tenths)/tenths, 'f', -1, 64)
}

// listed joins parts as a sentence does: a, b and c.
func listed(parts []string) string {
	if len(parts) < 2 {
		return strings.Join(parts, "")
	}

	last := len(parts) - 1

	return strings.Join(parts[:last], ", ") + " and " + parts[last]
}

// after puts lead before a text that is there.
func after(lead, text string) string {
	if text = oneLine(text); text == "" {
		return ""
	}

	return lead + text
}

// sentences joins those that are there, each ended.
func sentences(parts ...string) string {
	var said []string

	for _, part := range parts {
		if part = oneLine(part); part == "" {
			continue
		}

		if !strings.HasSuffix(part, ".") && !strings.HasSuffix(part, "?") && !strings.HasSuffix(part, "!") {
			part += "."
		}

		said = append(said, part)
	}

	return strings.Join(said, " ")
}

// oneLine keeps a name or a sentence of a document from starting a line of its own.
func oneLine(text string) string { return wording.OneLine(text) }
