package client

import (
	"context"
	"net/http"
)

// The phases of a volume and of a shared volume that a caller waits for.
const (
	VolumeAvailable = "AVAILABLE"
	VolumeAttached  = "ATTACHED"
	VolumeDetaching = "DETACHING"
	VolumeFailed    = "FAILED"
)

// VolumeDetached is the status of an attachment that ended. One that is neither
// that nor VolumeFailed holds the volume.
const VolumeDetached = "DETACHED"

// VolumeAwaitingPlacement is why a volume is not made while its app does not run.
const VolumeAwaitingPlacement = "AWAITING_PLACEMENT"

// volumeCollection is a kind of volume in a route.
type volumeCollection string

const (
	blockVolumes  volumeCollection = "volumes"
	sharedVolumes volumeCollection = "shared-volumes"
)

// Volume is a disk that one replica mounts at a time.
type Volume struct {
	Metadata VolumeMetadata `json:"metadata"`
	Spec     VolumeSpec     `json:"spec"`
	Status   VolumeStatus   `json:"status"`
}

// SharedVolume is storage that all replicas mount at once.
type SharedVolume struct {
	Metadata VolumeMetadata     `json:"metadata"`
	Spec     VolumeSpec         `json:"spec"`
	Status   SharedVolumeStatus `json:"status"`
}

// VolumeMetadata says which volume it is.
type VolumeMetadata struct {
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	DeploymentID   string  `json:"deploymentId"`
	OrganizationID string  `json:"organizationId"`
	CreatedAt      APITime `json:"createdAt"`
}

// VolumeSpec is what was asked for.
type VolumeSpec struct {
	SizeGiB    int    `json:"sizeGib"`
	MountPath  string `json:"mountPath"`
	IsReadOnly bool   `json:"isReadOnly"`
}

// VolumeUsage is how full a volume is.
type VolumeUsage struct {
	UsedBytes      int `json:"usedBytes"`
	AvailableBytes int `json:"availableBytes"`
}

// VolumeStatus is how a volume does.
type VolumeStatus struct {
	// Phase is PENDING, PROVISIONING, AVAILABLE, ATTACHED, DETACHING, FAILED or
	// RETIRED.
	Phase               string             `json:"phase"`
	Health              string             `json:"health"`
	BlockedReason       string             `json:"blockedReason"`
	FailureReason       string             `json:"failureReason"`
	AttachFailureReason string             `json:"attachFailureReason"`
	Attachments         []VolumeAttachment `json:"attachments"`
	Usage               *VolumeUsage       `json:"usage"`
}

// VolumeAttachment is one time a replica had a volume.
type VolumeAttachment struct {
	Status string `json:"status"`
}

// SharedVolumeStatus is how a shared volume does.
type SharedVolumeStatus struct {
	// Phase is PENDING, PROVISIONING, EXPORTING, AVAILABLE, RETIRING, RETIRED or
	// FAILED.
	Phase         string       `json:"phase"`
	Health        string       `json:"health"`
	BlockedReason string       `json:"blockedReason"`
	FailureReason string       `json:"failureReason"`
	Usage         *VolumeUsage `json:"usage"`
}

// CreateVolumeInput adds a volume to a deployment. A shared one cannot be
// read-only.
type CreateVolumeInput struct {
	Name       string `json:"name"`
	SizeGiB    int    `json:"sizeGib"`
	MountPath  string `json:"mountPath"`
	IsReadOnly bool   `json:"isReadOnly,omitempty"`
}

// createSharedVolumeInput is CreateVolumeInput for a shared volume.
type createSharedVolumeInput struct {
	Name      string `json:"name"`
	SizeGiB   int    `json:"sizeGib"`
	MountPath string `json:"mountPath"`
}

// VolumeFilter selects volumes: those of one deployment, or those whose name
// contains Search. The platform cannot do both.
type VolumeFilter struct {
	DeploymentID string
	Search       string
}

func listVolumes[T any](
	ctx context.Context, c *Client, kind volumeCollection, orgID string, filter VolumeFilter, limit int, cursor string,
) (*Page[T], error) {
	path, route := []string{"v1", "organizations", orgID, string(kind)}, "/v1/organizations/{org}/"+string(kind)
	if filter.DeploymentID != "" {
		path = []string{"v1", "organizations", orgID, "deployments", filter.DeploymentID, string(kind)}
		route = "/v1/organizations/{org}/deployments/{id}/" + string(kind)
	}

	page, _, err := do[Page[T]](ctx, c, request{
		method: http.MethodGet,
		path:   path,
		query:  searchQuery(filter.Search, limit, cursor),
		op:     route,
	})

	return page, err
}

func getVolume[T any](ctx context.Context, c *Client, kind volumeCollection, volumeID string) (*T, error) {
	volume, _, err := do[T](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", string(kind), volumeID},
		op:     "/v1/" + string(kind) + "/{id}",
	})

	return volume, err
}

func createVolume[T any](
	ctx context.Context, c *Client, kind volumeCollection, orgID, deploymentID string, input any,
) (*T, error) {
	volume, _, err := do[T](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "organizations", orgID, "deployments", deploymentID, string(kind)},
		body:   input,
		op:     "/v1/organizations/{org}/deployments/{id}/" + string(kind),
	})

	return volume, err
}

func deleteVolume(ctx context.Context, c *Client, kind volumeCollection, volumeID string) error {
	_, err := doNoContent(ctx, c, request{
		method: http.MethodDelete,
		path:   []string{"v1", string(kind), volumeID},
		op:     "/v1/" + string(kind) + "/{id}",
	})

	return err
}

func retryVolume(ctx context.Context, c *Client, kind volumeCollection, volumeID string) error {
	_, err := doNoContent(ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", string(kind), volumeID + ":retry"},
		op:     "/v1/" + string(kind) + "/{id}:retry",
	})

	return err
}

// ListVolumes returns one page of an organization's volumes, newest first.
func (c *Client) ListVolumes(
	ctx context.Context, orgID string, filter VolumeFilter, limit int, cursor string,
) (*Page[Volume], error) {
	return listVolumes[Volume](ctx, c, blockVolumes, orgID, filter, limit, cursor)
}

// GetVolume reads one volume.
func (c *Client) GetVolume(ctx context.Context, volumeID string) (*Volume, error) {
	return getVolume[Volume](ctx, c, blockVolumes, volumeID)
}

// CreateVolume adds a volume to a deployment. It is made after the answer.
func (c *Client) CreateVolume(
	ctx context.Context, orgID, deploymentID string, input CreateVolumeInput,
) (*Volume, error) {
	return createVolume[Volume](ctx, c, blockVolumes, orgID, deploymentID, input)
}

// DeleteVolume deletes a volume and its data for good.
func (c *Client) DeleteVolume(ctx context.Context, volumeID string) error {
	return deleteVolume(ctx, c, blockVolumes, volumeID)
}

// RetryVolume tries to make or attach a volume that failed again.
func (c *Client) RetryVolume(ctx context.Context, volumeID string) error {
	return retryVolume(ctx, c, blockVolumes, volumeID)
}

// ListSharedVolumes returns one page of an organization's shared volumes, newest
// first.
func (c *Client) ListSharedVolumes(
	ctx context.Context, orgID string, filter VolumeFilter, limit int, cursor string,
) (*Page[SharedVolume], error) {
	return listVolumes[SharedVolume](ctx, c, sharedVolumes, orgID, filter, limit, cursor)
}

// GetSharedVolume reads one shared volume.
func (c *Client) GetSharedVolume(ctx context.Context, volumeID string) (*SharedVolume, error) {
	return getVolume[SharedVolume](ctx, c, sharedVolumes, volumeID)
}

// CreateSharedVolume adds a shared volume to a deployment. It is made after the
// answer.
func (c *Client) CreateSharedVolume(
	ctx context.Context, orgID, deploymentID string, input CreateVolumeInput,
) (*SharedVolume, error) {
	return createVolume[SharedVolume](ctx, c, sharedVolumes, orgID, deploymentID, createSharedVolumeInput{
		Name: input.Name, SizeGiB: input.SizeGiB, MountPath: input.MountPath,
	})
}

// DeleteSharedVolume deletes a shared volume and its data for good.
func (c *Client) DeleteSharedVolume(ctx context.Context, volumeID string) error {
	return deleteVolume(ctx, c, sharedVolumes, volumeID)
}

// RetrySharedVolume tries to make a shared volume that failed again.
func (c *Client) RetrySharedVolume(ctx context.Context, volumeID string) error {
	return retryVolume(ctx, c, sharedVolumes, volumeID)
}
