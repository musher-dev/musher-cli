package platform

import (
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// VolumeAPI reads and changes the disks that one replica mounts at a time.
type VolumeAPI interface {
	ListVolumes(ctx context.Context, orgID string, filter client.VolumeFilter, limit int, cursor string) (*client.Page[client.Volume], error)
	GetVolume(ctx context.Context, volumeID string) (*client.Volume, error)
	CreateVolume(ctx context.Context, orgID, deploymentID string, input client.CreateVolumeInput) (*client.Volume, error)
	DeleteVolume(ctx context.Context, volumeID string) error
	RetryVolume(ctx context.Context, volumeID string) error
}

// SharedVolumeAPI reads and changes the storage that all replicas mount at once.
type SharedVolumeAPI interface {
	ListSharedVolumes(ctx context.Context, orgID string, filter client.VolumeFilter, limit int, cursor string) (*client.Page[client.SharedVolume], error)
	GetSharedVolume(ctx context.Context, volumeID string) (*client.SharedVolume, error)
	CreateSharedVolume(ctx context.Context, orgID, deploymentID string, input client.CreateVolumeInput) (*client.SharedVolume, error)
	DeleteSharedVolume(ctx context.Context, volumeID string) error
	RetrySharedVolume(ctx context.Context, volumeID string) error
}

// VolumeKind is one of the two kinds of storage a deployment has.
type VolumeKind string

// The kinds, as a person and the command line name them.
const (
	BlockVolume  VolumeKind = "volume"
	SharedVolume VolumeKind = "shared-volume"
)

// String is the kind in a sentence.
func (k VolumeKind) String() string {
	if k == SharedVolume {
		return "shared volume"
	}

	return "volume"
}

// VolumeInfo is a volume of either kind.
type VolumeInfo struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	DeploymentID string `json:"deploymentId"`
	// Deployment is its name, or the ID when the deployment is gone.
	Deployment string `json:"deployment"`
	SizeGiB    int    `json:"sizeGib"`
	MountPath  string `json:"mountPath"`
	IsReadOnly bool   `json:"isReadOnly"`
	Phase      string `json:"phase"`
	Health     string `json:"health"`
	// Problem says why it is not usable yet, or empty.
	Problem string `json:"problem"`
	// IsAttached says whether a replica has it now. It is null for a shared volume,
	// where the platform does not say.
	IsAttached *bool               `json:"isAttached"`
	Usage      *client.VolumeUsage `json:"usage"`
	CreatedAt  time.Time           `json:"createdAt"`

	kind           VolumeKind
	organizationID string
}

func volumeInfo(metadata *client.VolumeMetadata, spec *client.VolumeSpec) *VolumeInfo {
	return &VolumeInfo{
		ID: metadata.ID, Name: metadata.Name, DeploymentID: metadata.DeploymentID, Deployment: metadata.DeploymentID,
		SizeGiB: spec.SizeGiB, MountPath: spec.MountPath, IsReadOnly: spec.IsReadOnly,
		CreatedAt: metadata.CreatedAt.UTC(), organizationID: metadata.OrganizationID,
	}
}

func blockVolumeInfo(volume *client.Volume) *VolumeInfo {
	status := &volume.Status
	attached := slices.ContainsFunc(status.Attachments, func(attachment client.VolumeAttachment) bool {
		return attachment.Status != client.VolumeDetached && attachment.Status != client.VolumeFailed
	})

	info := volumeInfo(&volume.Metadata, &volume.Spec)
	info.kind, info.Phase, info.Health, info.Usage, info.IsAttached = BlockVolume, status.Phase, status.Health, status.Usage, &attached
	info.Problem = messageOr(messageOr(status.FailureReason, status.AttachFailureReason), blockedText[status.BlockedReason])

	return info
}

func sharedVolumeInfo(volume *client.SharedVolume) *VolumeInfo {
	status := &volume.Status

	info := volumeInfo(&volume.Metadata, &volume.Spec)
	info.kind, info.Phase, info.Health, info.Usage = SharedVolume, status.Phase, status.Health, status.Usage
	info.Problem = messageOr(status.FailureReason, blockedText[status.BlockedReason])

	return info
}

// blockedText says what a volume waits for before it is made.
var blockedText = map[string]string{
	client.VolumeAwaitingPlacement: "It is made once the app runs",
	"INSUFFICIENT_STORAGE_NODES":   "Musher has too little storage free for it now, and goes on trying",
	"STORAGE_FLEET_UNAVAILABLE":    "Musher's storage cannot be reached now, and it goes on trying",
}

// The calls of both kinds, with one answer.

func (s *Service) volumePage(
	ctx context.Context, kind VolumeKind, orgID string, filter client.VolumeFilter, limit int, cursor string,
) (*client.Page[*VolumeInfo], error) {
	if kind == SharedVolume {
		page, err := s.api.ListSharedVolumes(ctx, orgID, filter, limit, cursor)

		return infoPage(page, err, sharedVolumeInfo)
	}

	page, err := s.api.ListVolumes(ctx, orgID, filter, limit, cursor)

	return infoPage(page, err, blockVolumeInfo)
}

func infoPage[T any](page *client.Page[T], err error, info func(*T) *VolumeInfo) (*client.Page[*VolumeInfo], error) {
	if err != nil {
		return nil, err
	}

	list := &client.Page[*VolumeInfo]{Data: make([]*VolumeInfo, 0, len(page.Data)), Meta: page.Meta}
	for index := range page.Data {
		list.Data = append(list.Data, info(&page.Data[index]))
	}

	return list, nil
}

func (s *Service) readVolume(ctx context.Context, kind VolumeKind, volumeID string) (*VolumeInfo, error) {
	if kind == SharedVolume {
		volume, err := s.api.GetSharedVolume(ctx, volumeID)
		if err != nil {
			return nil, err //nolint:wrapcheck // the caller says what failed
		}

		return sharedVolumeInfo(volume), nil
	}

	volume, err := s.api.GetVolume(ctx, volumeID)
	if err != nil {
		return nil, err //nolint:wrapcheck // the caller says what failed
	}

	return blockVolumeInfo(volume), nil
}

func (s *Service) makeVolume(
	ctx context.Context, kind VolumeKind, target *DeploymentTarget, input client.CreateVolumeInput,
) (*VolumeInfo, error) {
	orgID := target.Deployment.Metadata.OrganizationID

	if kind == SharedVolume {
		volume, err := s.api.CreateSharedVolume(ctx, orgID, target.ID(), input)
		if err != nil {
			return nil, err //nolint:wrapcheck // the caller says what failed
		}

		return sharedVolumeInfo(volume), nil
	}

	volume, err := s.api.CreateVolume(ctx, orgID, target.ID(), input)
	if err != nil {
		return nil, err //nolint:wrapcheck // the caller says what failed
	}

	return blockVolumeInfo(volume), nil
}

// ListVolumesInput selects volumes of the organization.
type ListVolumesInput struct {
	PageInput

	// Deployment keeps those of one deployment, by its name or ID, and Search those
	// whose name contains it. The platform takes one of the two.
	Deployment string
	Search     string
}

// ListVolumes lists the organization's volumes of a kind, newest first.
func (s *Service) ListVolumes(
	ctx context.Context, kind VolumeKind, input ListVolumesInput,
) (*client.Page[*VolumeInfo], error) {
	organization, err := s.Organization(ctx)
	if err != nil {
		return nil, err
	}

	target, err := s.optionalDeployment(ctx, input.Deployment)
	if err != nil {
		return nil, err
	}

	filter := client.VolumeFilter{Search: input.Search}
	if target != nil {
		filter.DeploymentID = target.ID()
	}

	page, err := client.Collect(ctx, input.Limit, input.Cursor,
		func(ctx context.Context, limit int, cursor string) (*client.Page[*VolumeInfo], error) {
			return s.volumePage(ctx, kind, organization.ID, filter, limit, cursor)
		})
	if err != nil {
		return nil, Failure("Could not list the "+kind.String()+"s", err)
	}

	s.nameDeployments(ctx, organization.ID, target, page.Data)

	return page, nil
}

func (s *Service) optionalDeployment(ctx context.Context, wanted string) (*DeploymentTarget, error) {
	if wanted == "" {
		return nil, nil //nolint:nilnil // no deployment was asked for
	}

	return s.FindDeployment(ctx, wanted)
}

// nameDeployments writes the names of the deployments that volumes are of. It is
// best effort: a volume that shows an ID is still worth showing.
func (s *Service) nameDeployments(ctx context.Context, orgID string, known *DeploymentTarget, volumes []*VolumeInfo) {
	names := map[string]string{}

	switch {
	case len(volumes) == 0:
		return
	case known != nil:
		names[known.ID()] = known.Name()
	case len(volumes) == 1:
		if deployment, err := s.api.GetDeployment(ctx, volumes[0].DeploymentID); err == nil {
			names[deployment.Metadata.ID] = deployment.Metadata.Name
		}
	default:
		//nolint:errcheck // without the names the IDs stay
		deployments, _ := all(ctx, func(ctx context.Context, limit int, cursor string) (*client.Page[client.Deployment], error) {
			return s.api.ListDeployments(ctx, orgID, client.DeploymentFilter{}, limit, cursor)
		})

		for index := range deployments {
			names[deployments[index].Metadata.ID] = deployments[index].Metadata.Name
		}
	}

	for _, volume := range volumes {
		volume.Deployment = messageOr(names[volume.DeploymentID], volume.DeploymentID)
	}
}

// GetVolume finds a volume by its name or ID, in one deployment or, when that is
// empty, in the whole organization. A name is unique only within a deployment.
func (s *Service) GetVolume(ctx context.Context, kind VolumeKind, wanted, deployment string) (*VolumeInfo, error) {
	target, err := s.optionalDeployment(ctx, deployment)
	if err != nil {
		return nil, err
	}

	found, err := find(ctx, s, wanted, &resource[*VolumeInfo]{
		kind: kind.String(),
		in:   target,
		hint: "See what exists with 'musher " + string(kind) + " list'",
		read: func(ctx context.Context, _, id string) (**VolumeInfo, error) {
			volume, readErr := s.readVolume(ctx, kind, id)

			return &volume, readErr
		},
		owner: func(item **VolumeInfo) string { return (*item).organizationID },
		list: func(ctx context.Context, orgID, wanted string) ([]*VolumeInfo, error) {
			filter := client.VolumeFilter{Search: wanted}
			if target != nil {
				filter = client.VolumeFilter{DeploymentID: target.ID()}
			}

			volumes, listErr := all(ctx, func(ctx context.Context, limit int, cursor string) (*client.Page[*VolumeInfo], error) {
				return s.volumePage(ctx, kind, orgID, filter, limit, cursor)
			})

			s.nameDeployments(ctx, orgID, target, volumes)

			return volumes, listErr
		},
		describe: func(item **VolumeInfo) named {
			return named{id: (*item).ID, names: []string{(*item).Name}, where: (*item).Deployment}
		},
	})
	if err != nil {
		return nil, err
	}

	if (*found).Deployment == (*found).DeploymentID {
		s.nameDeployments(ctx, (*found).organizationID, target, []*VolumeInfo{*found})
	}

	return *found, nil
}

// VolumeEvents receives the progress of a volume that is made.
type VolumeEvents interface {
	// Making reports that the platform took the request, before the wait.
	Making(volume *VolumeInfo)
	// VolumeChanged reports the phase a volume is in, once for each change.
	VolumeChanged(at time.Time, volume *VolumeInfo)
}

// CreateVolume adds a volume to a deployment, and waits until it can be used.
func (s *Service) CreateVolume(
	ctx context.Context, kind VolumeKind, target *DeploymentTarget, input client.CreateVolumeInput, opts WaitOptions, events VolumeEvents,
) (*VolumeInfo, error) {
	if kind == BlockVolume {
		if err := s.checkOnePart(ctx, target); err != nil {
			return nil, err
		}
	}

	volume, err := s.makeVolume(ctx, kind, target, input)
	if err != nil {
		return nil, Failure("Could not create the "+kind.String()+" "+input.Name+" for "+target.Name(), err)
	}

	volume.Deployment = target.Name()

	// What does not run gets its volume when it does.
	if opts.Detach || !runs(target.Phase()) {
		return volume, nil
	}

	return s.followVolume(ctx, volume, opts, events)
}

// checkOnePart refuses to add a volume to an app with several parts. The platform
// would make it, and bill it, and never mount it: a volume added this way belongs
// to no part, so it goes only to an app that has one.
func (s *Service) checkOnePart(ctx context.Context, target *DeploymentTarget) error {
	rollout, err := s.api.GetRollout(ctx, target.ID())
	if err != nil {
		return Failure("Could not read the parts of "+target.Name(), err)
	}

	parts := 0

	for _, node := range rollout.Nodes {
		if node.ComponentType != componentTypeJob && node.ComponentType != componentTypeExternal {
			parts++
		}
	}

	if parts < 2 {
		return nil
	}

	return refuse(
		target.Name()+" has "+strconv.Itoa(parts)+" parts, and Musher cannot tell which one should have the volume",
		"Add a volume to the part's component and deploy again, or use 'musher shared-volume create', which all parts mount")
}

// followVolume waits until a volume is made and, for one that a replica mounts, has
// been.
func (s *Service) followVolume(
	ctx context.Context, volume *VolumeInfo, opts WaitOptions, events VolumeEvents,
) (*VolumeInfo, error) {
	ready, phase := client.VolumeAttached, ""
	if volume.kind == SharedVolume {
		ready = client.VolumeAvailable
	}

	events.Making(volume)

	last, err := poll(ctx, opts,
		func(now *VolumeInfo) bool { return now.Phase == ready || now.Phase == client.VolumeFailed },
		func(ctx context.Context) (*VolumeInfo, error) {
			now, readErr := s.readVolume(ctx, volume.kind, volume.ID)
			if readErr != nil {
				return nil, Failure("Could not read how "+volume.Name+" does", readErr)
			}

			now.Deployment = volume.Deployment

			if now.Phase != phase {
				phase = now.Phase
				events.VolumeChanged(time.Now(), now)
			}

			return now, nil
		})
	if err != nil {
		return nil, err
	}

	switch last.Phase {
	case ready:
		return last, nil
	case client.VolumeFailed:
		return nil, &clierrors.CLIError{
			Message: "The " + last.kind.String() + " " + last.Name + " of " + last.Deployment + " failed: " +
				messageOr(last.Problem, "the platform does not say why"),
			Hint:      "Try again with 'musher " + string(last.kind) + " retry " + last.Name + " --deployment " + last.Deployment + "'",
			Code:      clierrors.ExitGeneral,
			ErrorCode: "ERR-VOLUME-FAILED",
		}
	default:
		message := "Timed out waiting for the " + last.kind.String() + " " + last.Name + ", which is " + last.Phase
		if last.Problem != "" {
			message += ": " + last.Problem
		}

		return nil, &clierrors.CLIError{
			Message:   message,
			Hint:      "It goes on without this command. Look with 'musher " + string(last.kind) + " get " + last.Name + " --deployment " + last.Deployment + "'",
			Code:      clierrors.ExitTimeout,
			ErrorCode: "ERR-VOLUME-TIMEOUT",
		}
	}
}

// VolumeToDelete finds a volume to delete, and refuses one that a replica has. The
// platform does not delete that, and does not say why.
func (s *Service) VolumeToDelete(ctx context.Context, kind VolumeKind, wanted, deployment string) (*VolumeInfo, error) {
	volume, err := s.GetVolume(ctx, kind, wanted, deployment)
	if err != nil {
		return nil, err
	}

	switch {
	case volume.IsAttached == nil || !*volume.IsAttached:
		return volume, nil
	case volume.Phase == client.VolumeDetaching:
		return nil, refuse("The volume "+volume.Name+" of "+volume.Deployment+" is being released by a replica",
			"Wait until 'musher volume get "+volume.Name+"' says that it is not attached, and try again")
	default:
		return nil, refuse("The volume "+volume.Name+" is attached to a replica of "+volume.Deployment,
			"Stop the app first with 'musher deployment suspend "+volume.Deployment+"'")
	}
}

// DeleteVolume deletes a volume and its data for good.
func (s *Service) DeleteVolume(ctx context.Context, volume *VolumeInfo) (*VolumeInfo, error) {
	remove := s.api.DeleteVolume
	if volume.kind == SharedVolume {
		remove = s.api.DeleteSharedVolume
	}

	if err := remove(ctx, volume.ID); err != nil {
		return nil, Failure("Could not delete the "+volume.kind.String()+" "+volume.Name, err)
	}

	return volume, nil
}

// RetryVolume tries to make or attach a volume that failed again, and waits for
// that.
func (s *Service) RetryVolume(
	ctx context.Context, kind VolumeKind, wanted, deployment string, opts WaitOptions, events VolumeEvents,
) (*VolumeInfo, error) {
	volume, err := s.GetVolume(ctx, kind, wanted, deployment)
	if err != nil {
		return nil, err
	}

	if volume.Phase != client.VolumeFailed {
		return nil, refuse("The "+kind.String()+" "+volume.Name+" of "+volume.Deployment+" did not fail. It is "+volume.Phase,
			"Only a failed one can be tried again")
	}

	retry := s.api.RetryVolume
	if kind == SharedVolume {
		retry = s.api.RetrySharedVolume
	}

	if err = retry(ctx, volume.ID); err != nil {
		return nil, Failure("Could not try the "+kind.String()+" "+volume.Name+" again", err)
	}

	again, err := s.readVolume(ctx, kind, volume.ID)
	if err != nil {
		return nil, Failure("Could not read how "+volume.Name+" does", err)
	}

	again.Deployment = volume.Deployment

	// What does not run gets its volume when it does.
	of, ofErr := s.api.GetDeployment(ctx, volume.DeploymentID)
	if opts.Detach || (ofErr == nil && !runs(of.Status.Phase)) {
		return again, nil
	}

	return s.followVolume(ctx, again, opts, events)
}

// IsReady says whether a volume can be used now.
func (v *VolumeInfo) IsReady() bool {
	return v.Phase == client.VolumeAttached || (v.kind == SharedVolume && v.Phase == client.VolumeAvailable)
}
