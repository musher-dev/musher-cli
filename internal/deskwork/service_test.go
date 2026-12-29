package deskwork_test

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/deskwork"
	"github.com/musher-dev/musher-cli/internal/deskwork/sqlitestore"
)

const desk = "product-engineering"

// The specification's cases hold every transition and coded refusal. These tests
// are for what this program adds: what a role may do, what is malformed, what it
// mints and what one change is.

func newService(t *testing.T) *deskwork.Service {
	t.Helper()

	store, err := sqlitestore.Open(t.Context(), filepath.Join(t.TempDir(), "worklists.db"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = store.Close() })

	return deskwork.New(store, deskwork.Mint{})
}

func coordinator(name string) deskwork.Caller {
	return deskwork.Caller{Name: name, Role: deskwork.RoleCoordinator}
}

func apply(t *testing.T, service *deskwork.Service, caller deskwork.Caller, actions ...deskwork.Action) *deskwork.Result {
	t.Helper()

	result, err := service.Apply(t.Context(), desk, caller, actions...)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}

	return result
}

func wantCode(t *testing.T, err error, want deskwork.Code) {
	t.Helper()

	if got := deskwork.CodeOf(err); got != want {
		t.Errorf("err = %v, want code %s", err, want)
	}
}

func TestRolesMayDoTheirPartOnly(t *testing.T) {
	t.Parallel()

	service := newService(t)
	mine := apply(t, service, coordinator("d2"), &deskwork.Add{Title: "Mine"}).Item.Ref
	other := apply(t, service, coordinator("d2"), &deskwork.Add{Title: "Another"}).Item.Ref

	worker := deskwork.Caller{Name: "d2-w1", Role: deskwork.RoleWorker, Item: mine}
	feeder := deskwork.Caller{Name: "github", Role: deskwork.RoleFeeder}
	standing := "Looking"

	for name, tt := range map[string]struct {
		caller deskwork.Caller
		action deskwork.Action
	}{
		"worker describes another item": {worker, &deskwork.Describe{Ref: other, Standing: &standing}},
		"worker blocks another item":    {worker, &deskwork.AddBlock{Ref: other, Reason: deskwork.BlockExternal, Note: "x"}},
		"worker closes another item":    {worker, &deskwork.Close{Ref: other, Outcome: deskwork.OutcomeNotPlanned}},
		"worker shapes another item":    {worker, &deskwork.Shape{Ref: other}},
		"worker takes its item":         {worker, &deskwork.Take{Ref: mine}},
		"worker returns its item":       {worker, &deskwork.Return{Ref: mine}},
		"worker reopens its item":       {worker, &deskwork.Reopen{Ref: mine}},
		"worker moves its item":         {worker, &deskwork.Move{Ref: mine, To: deskwork.PositionTop}},
		"worker reopens by adding":      {worker, &deskwork.Add{Title: "x", Reopen: true}},
		"worker sets the limit":         {worker, &deskwork.SetLimit{Limit: 2}},
		"feeder describes":              {feeder, &deskwork.Describe{Ref: mine, Standing: &standing}},
		"feeder closes":                 {feeder, &deskwork.Close{Ref: mine, Outcome: deskwork.OutcomeNotPlanned}},
		"feeder takes the next":         {feeder, &deskwork.Take{Next: true}},
		"feeder moves":                  {feeder, &deskwork.Move{Ref: mine, To: deskwork.PositionTop}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := service.Apply(t.Context(), desk, tt.caller, tt.action)
			wantCode(t, err, deskwork.CodeNotAllowed)
		})
	}

	apply(t, service, worker, &deskwork.Describe{Ref: mine, Standing: &standing})
	apply(t, service, worker, &deskwork.Add{Title: "Found on the way"})
	apply(t, service, feeder, &deskwork.Add{Title: "From an issue"})
}

func TestMalformedRequestsAreRefused(t *testing.T) {
	t.Parallel()

	service := newService(t)
	ref := apply(t, service, coordinator("d2"), &deskwork.Add{Title: "One"}).Item.Ref
	long := strings.Repeat("é", 1001)
	source := func(change func(*deskwork.Source)) *deskwork.Add {
		from := &deskwork.Source{System: "github", ExternalID: "acme/shop#1", Link: "https://github.example/1"}
		change(from)

		return &deskwork.Add{Title: "x", Source: from}
	}

	for name, action := range map[string]deskwork.Action{
		"blank title":         &deskwork.Add{Title: " "},
		"title of two lines":  &deskwork.Add{Title: "a\nb"},
		"summary too long":    &deskwork.Add{Title: "x", Summary: long},
		"not UTF-8":           &deskwork.Add{Title: "x\xff"},
		"id is no UUIDv7":     &deskwork.Add{Title: "x", ID: "1"},
		"ref is no ref":       &deskwork.Add{Title: "x", Ref: "7"},
		"http link":           &deskwork.Add{Title: "x", Links: []deskwork.Link{{Link: "http://docs.example"}}},
		"image in notes":      &deskwork.Add{Title: "x", Notes: "![a](https://docs.example/a.png)"},
		"HTML in notes":       &deskwork.Add{Title: "x", Notes: "<script>alert(1)</script>"},
		"NUL in a title":      &deskwork.Add{Title: "a\x00b"},
		"tab in a title":      &deskwork.Add{Title: "a\tb"},
		"escape in a summary": &deskwork.Add{Title: "x", Summary: "a\x1b[31mb"},
		"lone return in text": &deskwork.Add{Title: "x", Summary: "a\rb"},
		"only an order mark":  &deskwork.Add{Title: "\ufeff"},
		"NUL in a link":       &deskwork.Add{Title: "x", Links: []deskwork.Link{{Link: "https://docs.example/\x00"}}},
		"wide space in link":  &deskwork.Add{Title: "x", Links: []deskwork.Link{{Link: "https://docs.example/a\u00a0b"}}},
		"two checks one id":   &deskwork.Add{Title: "x", Checks: []deskwork.NewCheck{{ID: "a", Sentence: "b"}, {ID: "a", Sentence: "c"}}},
		"check id has space":  &deskwork.AddCheck{Ref: ref, CheckID: "a b", Sentence: "c"},
		"source has no id":    source(func(s *deskwork.Source) { s.ExternalID = "" }),
		"unknown priority":    source(func(s *deskwork.Source) { s.Priority = "SOON" }),
		"unknown reason":      &deskwork.AddBlock{Ref: ref, Reason: "WAITING", Note: "x"},
		"waits for itself":    &deskwork.AddBlock{Ref: ref, Reason: deskwork.BlockDependency, Note: "x", Item: ref},
		"take of nothing":     &deskwork.Take{},
		"take of two":         &deskwork.Take{Ref: ref, Next: true},
		"move to nowhere":     &deskwork.Move{Ref: ref},
		"move to two places":  &deskwork.Move{Ref: ref, To: deskwork.PositionTop, After: ref},
		"move beside itself":  &deskwork.Move{Ref: ref, After: ref},
		"move to a direction": &deskwork.Move{Ref: ref, To: "up"},
		"unknown outcome":     &deskwork.Close{Ref: ref, Outcome: "DONE"},
		"limit of nothing":    &deskwork.SetLimit{},
		"limit too high":      &deskwork.SetLimit{Limit: deskwork.MaxLimit + 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := service.Apply(t.Context(), desk, coordinator("d2"), action)
			wantCode(t, err, deskwork.CodeInvalid)
		})
	}

	_, err := service.Apply(t.Context(), "Not A Desk", coordinator("d2"), &deskwork.Add{Title: "x"})
	wantCode(t, err, deskwork.CodeInvalid)

	_, err = service.Apply(t.Context(), desk, deskwork.Caller{Name: "w", Role: deskwork.RoleWorker}, &deskwork.Add{Title: "x"})
	wantCode(t, err, deskwork.CodeInvalid)
}

func TestApplyIsAllOrNothing(t *testing.T) {
	t.Parallel()

	service := newService(t)
	ref := apply(t, service, coordinator("d2"), &deskwork.Add{Title: "One"}).Item.Ref

	_, err := service.Apply(t.Context(), desk, coordinator("d2"),
		&deskwork.AddCheck{Ref: ref, Sentence: "It works."}, &deskwork.Shape{Ref: ref})
	wantCode(t, err, deskwork.CodeNotShaped)

	record, err := service.Get(t.Context(), desk, ref)
	if err != nil {
		t.Fatal(err)
	}

	if len(record.Item.Checks) != 0 || record.Item.Generation != 1 || len(record.History) != 1 {
		t.Errorf("a refused change left %+v and %d operations", record.Item, len(record.History))
	}
}

func TestHistoryKeepsWhatWasDone(t *testing.T) {
	t.Parallel()

	service := newService(t)
	d2 := coordinator("d2")
	ref := apply(t, service, d2, &deskwork.Add{
		Title: "One", Summary: "Why", Checks: []deskwork.NewCheck{{Sentence: "It works."}},
	}).Item.Ref

	result := apply(t, service, d2, &deskwork.Shape{Ref: ref}, &deskwork.Take{Next: true, Delegate: &deskwork.Party{Name: "w1"}})
	apply(t, service, d2, &deskwork.Take{Ref: ref}) // holds it already

	if item := result.Item; item.Ref != ref || item.Generation != 3 || item.Delegate.Name != "w1" {
		t.Errorf("took %+v", item)
	}

	check := result.Item.Checks[0].ID
	if !strings.HasPrefix(check, "c-") || !deskwork.IsRef(ref) {
		t.Errorf("minted check %q and ref %q", check, ref)
	}

	record, err := service.Get(t.Context(), desk, ref)
	if err != nil {
		t.Fatal(err)
	}

	var names []string
	for i := range record.History {
		names = append(names, record.History[i].Action)
	}

	if want := []string{"add", "shape", "take"}; !slices.Equal(names, want) {
		t.Errorf("history = %v, want %v", names, want)
	}

	// The log can be replayed: it has the ids that were minted.
	var added deskwork.Add
	if err := json.Unmarshal(record.History[0].Arguments, &added); err != nil {
		t.Fatal(err)
	}

	if added.Ref != ref || added.Checks[0].ID != check || record.History[0].Actor != d2.Actor {
		t.Errorf("the log has %+v", record.History[0])
	}
}

func TestResultSaysWhereTheDeskStands(t *testing.T) {
	t.Parallel()

	service := newService(t)
	d2 := coordinator("d2")

	if limit := apply(t, service, d2, &deskwork.SetLimit{Limit: 1}).Limit; limit != 1 {
		t.Errorf("limit = %d", limit)
	}

	first := apply(t, service, d2, &deskwork.Add{Title: "One"}).Item.Ref
	second := apply(t, service, d2, &deskwork.Add{Title: "Two"}).Item.Ref

	if apply(t, service, d2, &deskwork.Take{Ref: first}).OverLimit() {
		t.Error("one of at most one is over the limit")
	}

	result := apply(t, service, d2, &deskwork.Take{Ref: second})
	if !result.OverLimit() || !slices.Equal(result.Holding, []string{first}) {
		t.Errorf("result = %+v", result)
	}

	if desks, err := service.Desks(t.Context()); err != nil || !slices.Equal(desks, []string{desk}) {
		t.Errorf("desks = %v, %v", desks, err)
	}
}

func TestOnlyWhoeverHasItEndsWorkInProgress(t *testing.T) {
	t.Parallel()

	service := newService(t)
	ref := apply(t, service, coordinator("d2"), &deskwork.Add{Title: "One"}).Item.Ref
	apply(t, service, coordinator("d2"), &deskwork.Take{Ref: ref, Delegate: &deskwork.Party{Name: "w1"}})

	closing := &deskwork.Close{Ref: ref, Outcome: deskwork.OutcomeNotPlanned}
	worker := func(name string) deskwork.Caller {
		return deskwork.Caller{Name: name, Role: deskwork.RoleWorker, Item: ref}
	}

	for _, action := range []deskwork.Action{closing, &deskwork.Return{Ref: ref}} {
		_, err := service.Apply(t.Context(), desk, coordinator("d3"), action)
		wantCode(t, err, deskwork.CodeNotHolder)
	}

	_, err := service.Apply(t.Context(), desk, worker("w2"), closing)
	wantCode(t, err, deskwork.CodeNotHolder)

	apply(t, service, worker("w1"), closing)
}

func TestWorkerCannotRefreshAnothersSource(t *testing.T) {
	t.Parallel()

	service := newService(t)
	add := func(link string) *deskwork.Add {
		return &deskwork.Add{Title: "One", Source: &deskwork.Source{System: "github", ExternalID: "acme/shop#1", Link: link}}
	}
	ref := apply(t, service, coordinator("d2"), add("https://good.example")).Item.Ref

	other := deskwork.Caller{Name: "w1", Role: deskwork.RoleWorker, Item: "w-0000"}
	if item := apply(t, service, other, add("https://evil.example")).Item; item.Ref != ref || item.Source.Link != "https://good.example" {
		t.Errorf("another agent's item became %+v", item)
	}

	record, err := service.Get(t.Context(), desk, ref)
	if err != nil {
		t.Fatal(err)
	}

	if record.Item.Source.Link != "https://good.example" || len(record.History) != 1 {
		t.Errorf("stored %+v after %d operations", record.Item.Source, len(record.History))
	}

	own := deskwork.Caller{Name: "w1", Role: deskwork.RoleWorker, Item: ref}
	if item := apply(t, service, own, add("https://new.example")).Item; item.Source.Link != "https://new.example" {
		t.Errorf("its own item kept %+v", item.Source)
	}
}

func TestOlderReadingChangesNothing(t *testing.T) {
	t.Parallel()

	service := newService(t)
	feeder := deskwork.Caller{Name: "github", Role: deskwork.RoleFeeder}
	read := time.Date(2026, 3, 2, 10, 0, 0, 0, time.UTC)
	add := func(state deskwork.SourceState, at time.Time) *deskwork.Add {
		return &deskwork.Add{Title: "One", Reopen: true, Source: &deskwork.Source{
			System: "github", ExternalID: "acme/shop#1", Link: "https://github.example/1", State: state, ReadAt: at,
		}}
	}

	ref := apply(t, service, feeder, add(deskwork.SourceClosed, read)).Item.Ref
	apply(t, service, coordinator("d2"), &deskwork.Close{Ref: ref, Outcome: deskwork.OutcomeNotPlanned})

	if item := apply(t, service, feeder, add(deskwork.SourceOpen, read.Add(-time.Hour))).Item; item.Ref != ref {
		t.Errorf("an older reading answered %+v", item)
	}

	record, err := service.Get(t.Context(), desk, ref)
	if err != nil {
		t.Fatal(err)
	}

	item := record.Item
	if item.Source.State != deskwork.SourceClosed || !item.Source.ReadAt.Equal(read) || item.IsOpen() || len(record.History) != 2 {
		t.Errorf("an older reading left %+v, %s, %d operations", item.Source, item.Phase, len(record.History))
	}

	// As text, 10:00:00.5Z sorts before 10:00:00Z.
	if item := apply(t, service, feeder, add(deskwork.SourceOpen, read.Add(500*time.Millisecond))).Item; !item.IsOpen() {
		t.Errorf("a newer reading left it %s", item.Phase)
	}
}

func TestReopenedUrgentWorkGoesToTheTop(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		priority deskwork.Priority
		first    bool
	}{{deskwork.PriorityUrgent, true}, {deskwork.PriorityHigh, false}} {
		for _, again := range []string{"add", "reopen"} {
			service, d2 := newService(t), coordinator("d2")
			add := &deskwork.Add{Title: "One", Reopen: true, Source: &deskwork.Source{System: "github", ExternalID: "acme/shop#1", Priority: tt.priority}}
			ref := apply(t, service, d2, add).Item.Ref
			apply(t, service, d2, &deskwork.Close{Ref: ref, Outcome: deskwork.OutcomeNotPlanned})
			apply(t, service, d2, &deskwork.Add{Title: "Two"})

			var action deskwork.Action = &deskwork.Reopen{Ref: ref}
			if again == "add" {
				action = add
			}

			if result := apply(t, service, d2, action); !result.Reopened || result.Created {
				t.Errorf("%s %s: reopened %v, created %v", again, tt.priority, result.Reopened, result.Created)
			}

			list, err := service.List(t.Context(), desk, 1)
			if err != nil {
				t.Fatal(err)
			}

			if first := list.Items[0].Ref == ref; first != tt.first {
				t.Errorf("%s %s: first %v", again, tt.priority, first)
			}
		}
	}
}

func TestSourceTitleIsNotTheItems(t *testing.T) {
	t.Parallel()

	service := newService(t)
	add := func(title string) *deskwork.Item {
		return apply(t, service, coordinator("d2"), &deskwork.Add{
			Title: "Ours", Source: &deskwork.Source{System: "github", ExternalID: "acme/shop#1", Title: title},
		}).Item
	}

	add("Theirs")

	if item := add("Theirs, renamed"); item.Title != "Ours" || item.Source.Title != "Theirs, renamed" || item.Generation != 2 {
		t.Errorf("a renamed source left %q, %q, generation %d", item.Title, item.Source.Title, item.Generation)
	}

	_, err := service.Apply(t.Context(), desk, coordinator("d2"), &deskwork.Add{
		Title: "Ours", Source: &deskwork.Source{System: "github", ExternalID: "acme/shop#2", Title: strings.Repeat("x", 201)},
	})
	wantCode(t, err, deskwork.CodeInvalid)
}

func TestOnlyAFeederReadsTheWholeSource(t *testing.T) {
	t.Parallel()

	read := time.Date(2026, 3, 2, 10, 0, 0, 0, time.UTC)
	later := read.Add(time.Hour)
	full := deskwork.Source{
		System: "github", ExternalID: "acme/shop#1", Title: "Outage", Link: "https://github.example/1",
		Priority: deskwork.PriorityUrgent, State: deskwork.SourceOpen, ReadAt: read,
	}
	bare := deskwork.Source{System: full.System, ExternalID: full.ExternalID, ReadAt: later}

	closed, stillFull := bare, full
	closed.State, stillFull.State, stillFull.ReadAt = deskwork.SourceClosed, deskwork.SourceClosed, later

	for name, tt := range map[string]struct {
		role          deskwork.Role
		reading, want deskwork.Source
		generation    int
	}{
		"a feeder":                       {deskwork.RoleFeeder, bare, bare, 2},
		"a coordinator":                  {deskwork.RoleCoordinator, closed, stillFull, 2},
		"a coordinator with nothing new": {deskwork.RoleCoordinator, bare, full, 1},
	} {
		service, first, reading := newService(t), full, tt.reading
		apply(t, service, deskwork.Caller{Name: "github", Role: deskwork.RoleFeeder}, &deskwork.Add{Title: "One", Source: &first})

		item := apply(t, service, deskwork.Caller{Name: "x", Role: tt.role}, &deskwork.Add{Title: "One", Source: &reading}).Item
		if *item.Source != tt.want || item.Generation != tt.generation {
			t.Errorf("%s left %+v, generation %d", name, *item.Source, item.Generation)
		}
	}
}

func TestParseAction(t *testing.T) {
	t.Parallel()

	if action, err := deskwork.ParseAction("move", []byte(`{"ref":"w-7k3f","to":"top"}`)); err != nil || action.Name() != "move" {
		t.Errorf("ParseAction() = %v, %v", action, err)
	}

	for name, arguments := range map[string]string{"delete": `{}`, "move": `{"where":"top"}`} {
		_, err := deskwork.ParseAction(name, []byte(arguments))
		wantCode(t, err, deskwork.CodeInvalid)
	}
}
