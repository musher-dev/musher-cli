package platform

import (
	"context"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// LibraryAPI reads and changes the components and blueprints of an organization.
type LibraryAPI interface {
	ListLibrary(ctx context.Context, lib client.Library, orgID string, filter client.LibraryFilter, limit int, cursor string) (*client.Page[client.LibraryItem], error)
	GetLibraryItem(ctx context.Context, lib client.Library, id string) (*client.LibraryItem, error)
	RenameLibraryItem(ctx context.Context, lib client.Library, id, slug string) (*client.LibraryItem, error)
	DeleteLibraryItem(ctx context.Context, lib client.Library, id string) error
	ListLibraryVersions(ctx context.Context, lib client.Library, id string, limit int, cursor string) (*client.Page[client.VersionSummary], error)
	WithdrawLibraryVersion(ctx context.Context, lib client.Library, id string, revision int, reason string) error

	CreateBlueprint(ctx context.Context, orgID, slug string, doc any) (*client.BlueprintVersion, error)
	CloneBlueprint(ctx context.Context, orgID, listingID, slug string) (*client.BlueprintVersion, error)
	GetBlueprintVersion(ctx context.Context, blueprintID string, revision int) (*client.BlueprintVersion, error)
	GetBlueprintUsage(ctx context.Context, blueprintID string, revision int) (*client.BlueprintUsage, error)
	ReplaceBlueprintVersion(ctx context.Context, blueprintID string, revision int, doc any, expected *int) (*client.BlueprintVersion, error)
	PublishBlueprintVersion(ctx context.Context, blueprintID string, revision int) (*client.BlueprintVersion, error)

	CreateComponent(ctx context.Context, orgID, slug string, doc any) (*client.ComponentVersion, error)
	CloneComponent(ctx context.Context, orgID, listingID, slug string) (*client.ComponentVersion, error)
	GetComponentVersion(ctx context.Context, componentID string, revision int) (*client.ComponentVersion, error)
	GetComponentUsage(ctx context.Context, componentID string, revision int) (*client.ComponentUsage, error)
	PublishComponentVersion(ctx context.Context, componentID string, revision int) (*client.ComponentVersion, error)
}

// LibraryKind is one of the two kinds of thing in an organization's library.
type LibraryKind string

// The kinds, as a person and the command line name them.
const (
	KindBlueprint LibraryKind = "blueprint"
	KindComponent LibraryKind = "component"
)

func (k LibraryKind) library() client.Library {
	if k == KindComponent {
		return client.ComponentLibrary
	}

	return client.BlueprintLibrary
}

// librarySlug is what the platform takes as the slug of either.
var librarySlug = regexp.MustCompile(`^[a-z][a-z0-9-]{0,61}[a-z0-9]$`)

// LibraryVersion is one version of a component or blueprint.
type LibraryVersion struct {
	Slug         string    `json:"slug"`
	Revision     int       `json:"revision"`
	Status       string    `json:"status"`
	StatusReason string    `json:"statusReason"`
	PublishedAt  time.Time `json:"publishedAt,omitzero"`
	// Problems are what keeps a draft from being published, as far as it is known
	// before trying: the platform says more of a component than of a blueprint.
	Problems []string `json:"problems"`
	// Usage is what uses it. It is nil when that was not read.
	Usage    *VersionUsage   `json:"usage,omitempty"`
	Document json.RawMessage `json:"document,omitempty"`

	kind       LibraryKind
	itemID     string
	rowVersion int
}

// Kind says whether it is of a component or a blueprint.
func (v *LibraryVersion) Kind() LibraryKind { return v.kind }

// String names the version in a sentence.
func (v *LibraryVersion) String() string {
	return "version " + strconv.Itoa(v.Revision) + " of the " + string(v.kind) + " " + v.Slug
}

// VersionUsage is what uses a version: apps and listings that of a blueprint, and
// blueprints that of a component. The other is nil.
type VersionUsage struct {
	*client.BlueprintUsage
	*client.ComponentUsage
}

func blueprintVersion(slug string, version *client.BlueprintVersion, err error) (*LibraryVersion, error) {
	if err != nil {
		return nil, err
	}

	return &LibraryVersion{
		Slug: slug, Revision: version.Revision, Status: version.Status, StatusReason: version.StatusReason,
		PublishedAt: version.PublishedAt.UTC(), Problems: problemsOf(version.Validation, false), Document: version.Document,
		kind: KindBlueprint, itemID: version.BlueprintID, rowVersion: version.RowVersion,
	}, nil
}

func componentVersion(slug string, version *client.ComponentVersion, err error) (*LibraryVersion, error) {
	if err != nil {
		return nil, err
	}

	problems := problemsOf(version.Validation, false)
	if version.PublicationValidation != nil {
		problems = problemsOf(version.PublicationValidation, true)
	}

	return &LibraryVersion{
		Slug: slug, Revision: version.Revision, Status: version.Status, StatusReason: version.StatusReason,
		PublishedAt: version.PublishedAt.UTC(), Problems: problems, Document: version.Document,
		kind: KindComponent, itemID: version.ComponentID, rowVersion: version.RowVersion,
	}, nil
}

// problemsOf are the findings that make a document invalid, one line each. With
// deferred so are the rules that could not be checked, which a verdict on publishing
// counts too.
func problemsOf(result *client.SpecValidationResult, deferred bool) []string {
	problems := []string{}

	found := result.Errors()
	for index := range found {
		problems = append(problems, finding(found[index].Pointer, found[index].Message, found[index].Code))
	}

	if result != nil && deferred {
		problems = append(problems, unchecked(result.Deferred)...)
	}

	return problems
}

func finding(where, message, code string) string {
	return messageOr(where, "the document") + ": " + message + " [" + code + "]"
}

func unchecked(rules []client.SpecDeferredObligation) []string {
	lines := make([]string, 0, len(rules))
	for index := range rules {
		lines = append(lines, finding(rules[index].Pointer, "needs "+rules[index].Missing, rules[index].Rule))
	}

	return lines
}

// libraryFailure is the failure of a request about a component or blueprint, with
// what the platform found wrong in the document, or what uses it, one line each.
func libraryFailure(message string, err error) error {
	failure := Failure(message, err)
	problem := client.ProblemOf(err)

	var cliErr *clierrors.CLIError
	if problem == nil || !clierrors.As(failure, &cliErr) {
		return failure
	}

	switch problem.Slug() {
	case client.SlugSpecDocumentInvalid:
		for index := range problem.Errors {
			item := &problem.Errors[index]
			cliErr.Details = append(cliErr.Details, finding(item.Location(), item.Text(), item.Code))
		}

		cliErr.Details = append(cliErr.Details, unchecked(problem.Deferred)...)
	case client.SlugManagementLocked:
		return cliErr.WithHint("Something other than the CLI manages it, such as a deployment or a codebase. Take it over in the Console first")
	}

	return cliErr
}

// ListLibraryInput selects components or blueprints.
type ListLibraryInput struct {
	PageInput

	// Search keeps those whose slug contains it.
	Search string
}

// ListLibrary lists the organization's components or blueprints, those changed last
// first.
func (s *Service) ListLibrary(
	ctx context.Context, kind LibraryKind, input ListLibraryInput,
) (*client.Page[client.LibraryItem], error) {
	organization, err := s.Organization(ctx)
	if err != nil {
		return nil, err
	}

	page, err := client.Collect(ctx, input.Limit, input.Cursor,
		func(ctx context.Context, limit int, cursor string) (*client.Page[client.LibraryItem], error) {
			return s.api.ListLibrary(ctx, kind.library(), organization.ID, client.LibraryFilter{Search: input.Search}, limit, cursor)
		})
	if err != nil {
		return nil, Failure("Could not list the "+string(kind)+"s", err)
	}

	return page, nil
}

// GetLibraryItem finds a component or blueprint by its slug or ID.
func (s *Service) GetLibraryItem(ctx context.Context, kind LibraryKind, wanted string) (*client.LibraryItem, error) {
	return find(ctx, s, wanted, &resource[client.LibraryItem]{
		kind: string(kind),
		hint: "See what exists with 'musher " + string(kind) + " list'",
		read: func(ctx context.Context, _, id string) (*client.LibraryItem, error) {
			return s.api.GetLibraryItem(ctx, kind.library(), id)
		},
		owner: func(item *client.LibraryItem) string { return item.OrganizationID },
		list: func(ctx context.Context, orgID, wanted string) ([]client.LibraryItem, error) {
			return s.withSlug(ctx, kind, orgID, wanted)
		},
		describe: func(item *client.LibraryItem) named { return named{id: item.ID, names: []string{item.Slug}} },
	})
}

// withSlug is the one with a slug, if there is one. The platform refuses to look for
// what cannot be a slug.
func (s *Service) withSlug(ctx context.Context, kind LibraryKind, orgID, wanted string) ([]client.LibraryItem, error) {
	slug := strings.ToLower(wanted)
	if !librarySlug.MatchString(slug) {
		return nil, nil
	}

	page, err := s.api.ListLibrary(ctx, kind.library(), orgID, client.LibraryFilter{Slug: slug}, 0, "")
	if err != nil {
		return nil, err //nolint:wrapcheck // the caller says what failed
	}

	return page.Data, nil
}

// newSlug checks a slug that is to be given, and returns the organization it is for.
func (s *Service) newSlug(ctx context.Context, kind LibraryKind, slug string) (*client.Organization, error) {
	if !librarySlug.MatchString(slug) {
		return nil, misuse(slug+" cannot be the name of a "+string(kind),
			"Use 2 to 63 lower-case letters, digits and hyphens, starting with a letter")
	}

	organization, err := s.Organization(ctx)
	if err != nil {
		return nil, err
	}

	taken, err := s.withSlug(ctx, kind, organization.ID, slug)
	if err != nil {
		return nil, Failure("Could not look the "+string(kind)+" up", err)
	}

	if len(taken) > 0 {
		return nil, refuse("The organization has a "+string(kind)+" named "+slug, "Use another name")
	}

	return organization, nil
}

// CreateLibraryItem makes a component or blueprint from its document, as a draft. One
// that breaks a rule is kept too, and Problems says what to fix.
func (s *Service) CreateLibraryItem(ctx context.Context, kind LibraryKind, slug string, document any) (*LibraryVersion, error) {
	organization, err := s.newSlug(ctx, kind, slug)
	if err != nil {
		return nil, err
	}

	var draft *LibraryVersion

	if kind == KindComponent {
		version, createErr := s.api.CreateComponent(ctx, organization.ID, slug, document)
		draft, err = componentVersion(slug, version, createErr)
	} else {
		version, createErr := s.api.CreateBlueprint(ctx, organization.ID, slug, document)
		draft, err = blueprintVersion(slug, version, createErr)
	}

	if err != nil {
		return nil, libraryFailure("Could not create the "+string(kind)+" "+slug, err)
	}

	return draft, nil
}

// CopyListing makes a component or blueprint from a listing of the catalog, as a
// draft.
func (s *Service) CopyListing(ctx context.Context, kind LibraryKind, slug, wanted string) (*LibraryVersion, error) {
	listing, err := s.GetListing(ctx, wanted)
	if err != nil {
		return nil, err
	}

	if (kind == KindBlueprint) != (listing.ItemType == client.ListingBlueprint) {
		other := KindBlueprint
		if kind == KindBlueprint {
			other = KindComponent
		}

		return nil, misuse(listing.DisplayName+" is not a "+string(kind),
			"Use 'musher "+string(other)+" create "+slug+" --listing "+listing.Slug+"'")
	}

	// The platform would add the copy to the one that has the name.
	organization, err := s.newSlug(ctx, kind, slug)
	if err != nil {
		return nil, err
	}

	var draft *LibraryVersion

	if kind == KindComponent {
		version, cloneErr := s.api.CloneComponent(ctx, organization.ID, listing.ID, slug)
		draft, err = componentVersion(slug, version, cloneErr)
	} else {
		version, cloneErr := s.api.CloneBlueprint(ctx, organization.ID, listing.ID, slug)
		draft, err = blueprintVersion(slug, version, cloneErr)
	}

	if err != nil {
		return nil, libraryFailure("Could not copy "+listing.DisplayName, err)
	}

	return draft, nil
}

// RenameLibraryItem gives a component or blueprint another slug. The platform allows
// it until a version is published.
func (s *Service) RenameLibraryItem(ctx context.Context, kind LibraryKind, wanted, slug string) (*client.LibraryItem, error) {
	item, err := s.GetLibraryItem(ctx, kind, wanted)
	if err != nil {
		return nil, err
	}

	if item.LatestPublishedVersion != nil {
		return nil, refuse(item.Slug+" keeps its name, because a version of it is published",
			"Make one with the other name: 'musher "+string(kind)+" create "+slug+" --file PATH'")
	}

	if _, slugErr := s.newSlug(ctx, kind, slug); slugErr != nil {
		return nil, slugErr
	}

	renamed, err := s.api.RenameLibraryItem(ctx, kind.library(), item.ID, slug)
	if err != nil {
		return nil, libraryFailure("Could not rename "+item.Slug, err)
	}

	if kind == KindBlueprint && renamed.DraftVersion != nil {
		if draftErr := s.renameDraft(ctx, renamed); draftErr != nil {
			return nil, libraryFailure("Renamed "+item.Slug+" to "+slug+
				", but its draft still says "+item.Slug+" and cannot be published until its metadata.slug is changed", draftErr)
		}
	}

	return renamed, nil
}

// renameDraft writes a blueprint's new slug into its draft. The platform leaves the
// old one there, and then refuses to publish it.
func (s *Service) renameDraft(ctx context.Context, item *client.LibraryItem) error {
	draft, err := s.api.GetBlueprintVersion(ctx, item.ID, item.DraftVersion.Revision)
	if err != nil {
		return err //nolint:wrapcheck // the caller says what failed
	}

	// Raw members keep what this does not touch as it is.
	var document, metadata map[string]json.RawMessage
	if err = json.Unmarshal(draft.Document, &document); err != nil {
		return clierrors.Errorf("read the draft: %w", err)
	}

	if err = json.Unmarshal(document["metadata"], &metadata); err != nil {
		return clierrors.Errorf("read the draft's metadata: %w", err)
	}

	metadata["slug"] = json.RawMessage(strconv.Quote(item.Slug))

	if document["metadata"], err = json.Marshal(metadata); err != nil {
		return clierrors.Errorf("write the draft's metadata: %w", err)
	}

	_, err = s.api.ReplaceBlueprintVersion(ctx, item.ID, draft.Revision, document, &draft.RowVersion)

	return err //nolint:wrapcheck // the caller says what failed
}

// DeleteLibraryItem deletes a component or blueprint with all its versions. The
// platform refuses while something uses one.
func (s *Service) DeleteLibraryItem(ctx context.Context, kind LibraryKind, item *client.LibraryItem) error {
	err := s.api.DeleteLibraryItem(ctx, kind.library(), item.ID)
	if err == nil {
		return nil
	}

	usage := usersOf(client.ProblemOf(err))
	if len(usage) == 0 {
		return libraryFailure("Could not delete "+item.Slug, err)
	}

	hint := "Delete these deployments first, or move them to another blueprint. A listing is withdrawn in the Console"
	if kind == KindComponent {
		hint = "Withdraw or delete these blueprint versions first"
	}

	return &clierrors.CLIError{
		Message: item.Slug + " is in use, so nothing was deleted", Hint: hint, Details: usage, Code: clierrors.ExitConflict,
	}
}

// usersOf lists what a refused delete names as using the thing.
func usersOf(problem *client.Problem) []string {
	if problem == nil {
		return nil
	}

	var usage VersionUsage

	usage.BlueprintUsage, usage.ComponentUsage = &client.BlueprintUsage{}, &client.ComponentUsage{}

	for name, into := range map[string]any{
		"referencingDeployments": &usage.Deployments,
		"referencingListings":    &usage.Listings,
		"referencingBlueprints":  &usage.Blueprints,
	} {
		//nolint:errcheck // one that cannot be read is left out, and the failure says the rest
		_ = json.Unmarshal(problem.Extensions[name], into)
	}

	return usage.Lines()
}

// Lines name each thing that uses the version, one line each.
func (u *VersionUsage) Lines() []string {
	var lines []string

	if u.BlueprintUsage != nil {
		for index := range u.Deployments {
			lines = append(lines, "deployment "+u.Deployments[index].Name)
		}

		for index := range u.Listings {
			lines = append(lines, "listing "+u.Listings[index].Slug)
		}
	}

	if u.ComponentUsage != nil {
		for index := range u.Blueprints {
			user := &u.Blueprints[index]
			lines = append(lines, "blueprint "+user.Slug+", version "+strconv.Itoa(user.Revision))
		}
	}

	return lines
}

// ListLibraryVersions lists the versions of a component or blueprint, newest first.
func (s *Service) ListLibraryVersions(
	ctx context.Context, kind LibraryKind, wanted string, input PageInput,
) (*client.Page[client.VersionSummary], error) {
	item, err := s.GetLibraryItem(ctx, kind, wanted)
	if err != nil {
		return nil, err
	}

	page, err := client.Collect(ctx, input.Limit, input.Cursor,
		func(ctx context.Context, limit int, cursor string) (*client.Page[client.VersionSummary], error) {
			return s.api.ListLibraryVersions(ctx, kind.library(), item.ID, limit, cursor)
		})
	if err != nil {
		return nil, Failure("Could not list the versions of "+item.Slug, err)
	}

	return page, nil
}

// GetLibraryVersion reads one version of a component or blueprint, with its document
// and what uses it.
func (s *Service) GetLibraryVersion(ctx context.Context, kind LibraryKind, wanted string, revision int) (*LibraryVersion, error) {
	item, err := s.GetLibraryItem(ctx, kind, wanted)
	if err != nil {
		return nil, err
	}

	version, err := s.readVersion(ctx, kind, item, revision)
	if err != nil {
		return nil, err
	}

	version.Usage = &VersionUsage{}
	if kind == KindComponent {
		version.Usage.ComponentUsage, err = s.api.GetComponentUsage(ctx, item.ID, revision)
	} else {
		version.Usage.BlueprintUsage, err = s.api.GetBlueprintUsage(ctx, item.ID, revision)
	}

	if err != nil {
		return nil, Failure("Could not read what uses "+version.String(), err)
	}

	return version, nil
}

func (s *Service) readVersion(
	ctx context.Context, kind LibraryKind, item *client.LibraryItem, revision int,
) (version *LibraryVersion, err error) {
	if kind == KindComponent {
		found, readErr := s.api.GetComponentVersion(ctx, item.ID, revision)
		version, err = componentVersion(item.Slug, found, readErr)
	} else {
		found, readErr := s.api.GetBlueprintVersion(ctx, item.ID, revision)
		version, err = blueprintVersion(item.Slug, found, readErr)
	}

	switch {
	case err == nil:
		return version, nil
	case IsNotFound(err):
		return nil, &clierrors.CLIError{
			Message: item.Slug + " has no version " + strconv.Itoa(revision),
			Hint:    "See its versions with 'musher " + string(kind) + " version list --" + string(kind) + " " + item.Slug + "'",
			Code:    clierrors.ExitNotFound,
		}
	default:
		return nil, Failure("Could not read version "+strconv.Itoa(revision)+" of "+item.Slug, err)
	}
}

// PublishableVersion finds a draft that can be published, as far as that is known
// before trying.
func (s *Service) PublishableVersion(ctx context.Context, kind LibraryKind, wanted string, revision int) (*LibraryVersion, error) {
	item, err := s.GetLibraryItem(ctx, kind, wanted)
	if err != nil {
		return nil, err
	}

	version, err := s.readVersion(ctx, kind, item, revision)
	if err != nil {
		return nil, err
	}

	switch {
	case version.Status != client.VersionStatusDraft:
		return nil, refuse(sentence(version)+" is "+strings.ToLower(version.Status)+" and not a draft",
			"See what is with 'musher "+string(kind)+" version list --"+string(kind)+" "+item.Slug+"'")
	case len(version.Problems) > 0:
		return nil, &clierrors.CLIError{
			Message: sentence(version) + " cannot be published yet",
			Hint:    "Fix the draft in the Console, or delete the " + string(kind) + " and create it again from a corrected file",
			Details: version.Problems, Code: clierrors.ExitInvalidSpec,
		}
	default:
		return version, nil
	}
}

// PublishVersion fixes a draft for good, and makes it the version in use.
func (s *Service) PublishVersion(ctx context.Context, draft *LibraryVersion) (*LibraryVersion, error) {
	var (
		published *LibraryVersion
		err       error
	)

	if draft.kind == KindComponent {
		version, publishErr := s.api.PublishComponentVersion(ctx, draft.itemID, draft.Revision)
		published, err = componentVersion(draft.Slug, version, publishErr)
	} else {
		version, publishErr := s.api.PublishBlueprintVersion(ctx, draft.itemID, draft.Revision)
		published, err = blueprintVersion(draft.Slug, version, publishErr)
	}

	if err != nil {
		return nil, libraryFailure("Could not publish "+draft.String(), err)
	}

	return published, nil
}

// WithdrawableVersion finds a version that can be withdrawn, with what uses it.
func (s *Service) WithdrawableVersion(ctx context.Context, kind LibraryKind, wanted string, revision int) (*LibraryVersion, error) {
	version, err := s.GetLibraryVersion(ctx, kind, wanted, revision)
	if err != nil {
		return nil, err
	}

	switch version.Status {
	case client.VersionStatusWithdrawn:
		return nil, refuse(sentence(version)+" is withdrawn already", "Nothing to do")
	case client.VersionStatusDraft:
		return nil, refuse(sentence(version)+" is a draft, which nobody can use yet", "Leave it, or change it in the Console")
	default:
		return version, nil
	}
}

// WithdrawVersion takes a published version out of use for good. What runs it goes
// on running.
func (s *Service) WithdrawVersion(ctx context.Context, version *LibraryVersion, reason string) (*LibraryVersion, error) {
	reason = reasonOr(reason)

	if err := s.api.WithdrawLibraryVersion(ctx, version.kind.library(), version.itemID, version.Revision, reason); err != nil {
		return nil, libraryFailure("Could not withdraw "+version.String(), err)
	}

	withdrawn := *version
	withdrawn.Status, withdrawn.StatusReason = client.VersionStatusWithdrawn, reason

	return &withdrawn, nil
}

// sentence is the name of a version at the start of one.
func sentence(version *LibraryVersion) string {
	return "Version " + strconv.Itoa(version.Revision) + " of " + version.Slug
}

// DeployableVersion finds the version of one of the organization's blueprints to
// deploy: revision, or for 0 the newest that is published.
func (s *Service) DeployableVersion(ctx context.Context, wanted string, revision int) (*LibraryVersion, error) {
	item, err := s.GetLibraryItem(ctx, KindBlueprint, wanted)
	if err != nil {
		return nil, err
	}

	if revision == 0 {
		if item.LatestPublishedVersion == nil {
			return nil, unpublished(item)
		}

		revision = item.LatestPublishedVersion.Revision
	}

	version, err := s.readVersion(ctx, KindBlueprint, item, revision)
	if err != nil {
		return nil, err
	}

	// The platform is meant to refuse any other, and does not say so in these words.
	if version.Status != client.VersionStatusPublished {
		return nil, refuse(sentence(version)+" is "+strings.ToLower(version.Status)+", and only a published one can be deployed",
			"Leave --revision out to deploy the newest that is")
	}

	return version, nil
}

// ItemID is the ID of the component or blueprint it is a version of.
func (v *LibraryVersion) ItemID() string { return v.itemID }

// unpublished is the failure to deploy a blueprint with no published version.
func unpublished(item *client.LibraryItem) error {
	hint := "Each of its versions is withdrawn. Start a new one in the Console"
	if item.DraftVersion != nil {
		hint = "Publish its draft first: 'musher blueprint version publish " +
			strconv.Itoa(item.DraftVersion.Revision) + " --blueprint " + item.Slug + "'"
	}

	return refuse(item.Slug+" has no published version to deploy", hint)
}
