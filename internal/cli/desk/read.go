package desk

import (
	"context"
	"strings"
	"time"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/config"
	"github.com/musher-dev/musher-cli/internal/deskwork"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/wording"
	"github.com/musher-dev/musher-cli/internal/worksync"
)

// Where a worklist was read from, as --json says it.
const (
	fromThisMachine = "THIS_MACHINE"
	fromMusher      = "MUSHER"
)

// readFrom says which of a desk's two worklists was read, and how far the other one
// is behind.
type readFrom struct {
	Source string `json:"source"`
	// LastSyncedAt is when the two were last the same. It is absent where only Musher
	// has one.
	LastSyncedAt client.APITime `json:"lastSyncedAt,omitzero"`
	// UnsentChanges is known only on the machine that keeps the list.
	UnsentChanges *int `json:"unsentChanges,omitempty"`

	// writer is who keeps the list, when it was read from Musher.
	writer *client.DeskWriter
	// note is something else about the choice.
	note string
}

// workReader reads the worklist of a desk: this machine's when it keeps it, and
// Musher's otherwise.
type workReader struct {
	kept    *worksync.Kept
	service *platform.Service
	from    readFrom
	close   func()
}

// readWork finds out where to read. It signs in only when it has to, because this
// machine's list is there also when Musher is not.
func readWork(ctx context.Context, signIn signedIn, wanted string) (*workReader, error) {
	reader := &workReader{close: func() {}, from: readFrom{Source: fromMusher}}

	lists, closeFile, err := openWorklists(ctx, false)
	if err != nil {
		reader.from.note = "The worklists on this machine could not be read: " + wording.OneLine(err.Error())
	}

	var kept []worksync.Kept

	if lists != nil {
		reader.close = closeFile

		if kept, err = worksync.KeptLists(ctx, lists, apiURL(ctx)); err != nil {
			reader.close()

			return nil, err //nolint:wrapcheck // it says what failed
		}
	}

	if err := reader.choose(ctx, signIn, wanted, kept); err != nil {
		reader.close()

		return nil, err
	}

	if reader.kept == nil && lists != nil && reader.from.note == "" {
		reader.from.note = unclaimedNote(ctx, lists, wanted)
	}

	return reader, nil
}

func (r *workReader) choose(ctx context.Context, signIn signedIn, wanted string, kept []worksync.Kept) (err error) {
	organization := config.FromContext(ctx).Organization()

	var named *worksync.Kept

	for i := range kept {
		if kept[i].Names(wanted) {
			named = &kept[i]
		}
	}

	if named != nil && (organization == "" || organization == named.Organization) {
		r.keep(named)

		return nil
	}

	r.service, err = signIn(ctx)
	if err == nil && len(kept) > 0 {
		err = r.lookUp(ctx, wanted, kept)
	}

	// The handle is right, and nobody can say whether the organization is.
	var cliErr *clierrors.CLIError
	if named != nil && clierrors.As(err, &cliErr) && cliErr.Code == clierrors.ExitNetwork {
		r.keep(named)

		return nil
	}

	return err
}

// lookUp asks Musher which desk is meant, by its name or in another organization, and
// takes this machine's list when it is of that one.
func (r *workReader) lookUp(ctx context.Context, wanted string, kept []worksync.Kept) error {
	desk, err := r.service.DeskCopy(ctx, wanted)
	if err != nil {
		return err //nolint:wrapcheck // it says what failed
	}

	for i := range kept {
		if kept[i].Desk == desk.DeskID {
			r.keep(&kept[i])
		}
	}

	return nil
}

func (r *workReader) keep(kept *worksync.Kept) {
	r.kept = kept
	r.from = readFrom{
		Source: fromThisMachine, LastSyncedAt: client.APITime{Time: kept.SyncedAt}, UnsentChanges: &kept.Unsent,
	}
}

// unclaimedNote says that this machine has a list of the same handle which Musher
// was never told of.
func unclaimedNote(ctx context.Context, lists *deskwork.Service, wanted string) string {
	desk := strings.ToLower(strings.TrimSpace(wanted))

	list, err := lists.List(ctx, desk, 1)
	if err != nil || len(list.Items) == 0 {
		return ""
	}

	return "This machine has a worklist of " + desk + " too, which is not sent to Musher. " +
		"'musher desk work list --local --desk " + desk + "' shows it, and 'musher desk work sync --desk " + desk + "' sends it"
}

// ask completes what is said of Musher's list with who keeps it.
func (r *workReader) ask(ctx context.Context, wanted string) {
	if r.kept != nil {
		return
	}

	if r.from.writer = r.service.WorkWriter(ctx, wanted); r.from.writer != nil {
		r.from.LastSyncedAt = r.from.writer.LastSyncedAt
	}
}

// say tells a person where the list was read.
func (f *readFrom) say(out *output.Writer) {
	switch {
	case f.UnsentChanges != nil:
		out.Info("Read from this machine. Last synced %s, %s not sent", syncedAge(f.LastSyncedAt),
			wording.Counted(*f.UnsentChanges, "change", "changes"))
	case f.writer != nil:
		out.Info("Read from Musher, which has a copy. The worklist is kept by %s", platform.WriterText(f.writer))
	case f.Source == fromThisMachine:
		out.Info("Read from this machine. Musher was never told of this list")
	default:
		out.Info("Read from Musher")
	}

	if f.note != "" {
		out.Info("%s", f.note)
	}
}

func syncedAge(at client.APITime) string {
	if at.IsZero() {
		return "never"
	}

	return wording.RelativeAge(at.Time, time.Now())
}

// notApplied is a change that Musher did not take, as --json says it.
type notApplied struct {
	ID     string `json:"id,omitempty"`
	Ref    string `json:"ref,omitempty"`
	Reason string `json:"reason"`
	Detail string `json:"detail,omitempty"`
}

func notAppliedOf(missed *deskwork.NotApplied) *notApplied {
	if missed == nil {
		return nil
	}

	return &notApplied{Reason: string(missed.Reason), Detail: missed.Detail}
}

// workList is a page of a desk's work, and where it was read.
type workList struct {
	*client.Page[platform.WorkRecord]

	Worklist   readFrom     `json:"worklist"`
	NotApplied []notApplied `json:"notApplied,omitempty"`
}

func (l *workList) records() *client.Page[platform.WorkRecord] { return l.Page }

func (*workList) show(*output.Writer) bool { return false }

func listWork(ctx context.Context, signIn signedIn, input platform.ListWorkInput) (*workList, error) {
	reader, err := readWork(ctx, signIn, input.Desk)
	if err != nil {
		return nil, err
	}
	defer reader.close()

	list := &workList{}

	if reader.kept == nil {
		if list.Page, err = reader.service.ListWork(ctx, input); err != nil {
			return nil, err //nolint:wrapcheck // the use case says what failed
		}

		reader.ask(ctx, input.Desk)
		list.Worklist = reader.from

		return list, nil
	}

	kept, err := reader.kept.Items(ctx)
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what failed
	}

	items := make([]client.WorkItem, len(kept))
	for i := range kept {
		items[i] = kept[i].WorkItem

		if missed := notAppliedOf(kept[i].NotApplied); missed != nil {
			missed.ID, missed.Ref = kept[i].ID, kept[i].Ref
			list.NotApplied = append(list.NotApplied, *missed)
		}
	}

	list.Worklist = reader.from
	list.Page, err = platform.SelectWork(items, &input)

	return list, err //nolint:wrapcheck // it says what to change
}

// say tells a person where the list was read, and what Musher has otherwise.
func (l *workList) say(out *output.Writer) {
	l.Worklist.say(out)

	for i := range l.NotApplied {
		missed := &l.NotApplied[i]
		out.Info("Musher did not apply the last change of %s: %s", missed.Ref, missed.text())
	}
}

func (n *notApplied) text() string {
	text := wording.PlainWord(n.Reason)
	if n.Detail != "" {
		text += " (" + n.Detail + ")"
	}

	return wording.OneLine(strings.ReplaceAll(text, "-", " "))
}

// workItem is a piece of a desk's work, and where it was read.
type workItem struct {
	*client.WorkItem

	HeldBy     string      `json:"heldBy,omitempty"`
	NotApplied *notApplied `json:"notApplied,omitempty"`
	Worklist   readFrom    `json:"worklist"`

	// These are of an item that is read with --local.
	Desk        string               `json:"desk,omitempty"`
	AddedByName string               `json:"addedByName,omitempty"`
	History     []deskwork.Operation `json:"history,omitempty"`

	record *deskwork.Record
}

func getWork(ctx context.Context, signIn signedIn, wanted, work string) (*workItem, error) {
	reader, err := readWork(ctx, signIn, wanted)
	if err != nil {
		return nil, err
	}
	defer reader.close()

	if reader.kept == nil {
		item, getErr := reader.service.GetWork(ctx, wanted, work)
		if getErr != nil {
			return nil, getErr //nolint:wrapcheck // the use case says what failed
		}

		reader.ask(ctx, wanted)

		return &workItem{WorkItem: item, Worklist: reader.from}, nil
	}

	item, err := reader.kept.Item(ctx, work)
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what failed
	}

	if item == nil {
		return nil, platform.NoSuchWork(wanted, work) //nolint:wrapcheck // it says what to do
	}

	return &workItem{WorkItem: &item.WorkItem, HeldBy: item.HeldBy, NotApplied: notAppliedOf(item.NotApplied), Worklist: reader.from}, nil
}
