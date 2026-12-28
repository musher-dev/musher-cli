package configure

import (
	"context"
	"fmt"
	"testing"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/platform"
)

// fakeVolumes is an organization with volumes of both kinds. A changed one is in
// phase ends the next time it is read.
type fakeVolumes struct {
	*clitest.Deployed
	clitest.Recorder

	blocks []client.Volume
	shared []client.SharedVolume
	ends   string
	parts  []string
}

func aVolume(id, name, deployment, phase string, attachments ...string) client.Volume {
	volume := client.Volume{
		Metadata: client.VolumeMetadata{ID: id, Name: name, DeploymentID: deployment, OrganizationID: "org-1"},
		Spec:     client.VolumeSpec{SizeGiB: 10, MountPath: "/data"},
		Status:   client.VolumeStatus{Phase: phase},
	}

	for _, status := range attachments {
		volume.Status.Attachments = append(volume.Status.Attachments, client.VolumeAttachment{Status: status})
	}

	return volume
}

func someVolumes() *fakeVolumes {
	free := aVolume("vol-2", "cache", clitest.DeploymentID, "AVAILABLE", "DETACHED", "FAILED")
	free.Status.Usage = &client.VolumeUsage{UsedBytes: 3 << 30}

	failed := aVolume("vol-3", "broken", clitest.DeploymentID, "FAILED")
	failed.Status.FailureReason = "The storage refused it"

	return &fakeVolumes{
		Deployed: clitest.Running(), ends: "ATTACHED", parts: []string{"web"},
		blocks: []client.Volume{
			aVolume("vol-1", "data", clitest.DeploymentID, "ATTACHED", "DETACHED", "ATTACHED"), free, failed,
			aVolume("vol-4", "data", "gone", "AVAILABLE"),
			aVolume("vol-5", "leaving", clitest.DeploymentID, "DETACHING", "DETACHING"),
		},
		shared: []client.SharedVolume{
			{
				Metadata: client.VolumeMetadata{ID: "shr-1", Name: "files", DeploymentID: clitest.DeploymentID, OrganizationID: "org-1"},
				Spec:     client.VolumeSpec{SizeGiB: 20, MountPath: "/files"}, Status: client.SharedVolumeStatus{Phase: "AVAILABLE"},
			},
			{
				Metadata: client.VolumeMetadata{ID: "shr-2", Name: "lost", DeploymentID: clitest.DeploymentID, OrganizationID: "org-1"},
				Status:   client.SharedVolumeStatus{Phase: "FAILED"},
			},
		},
	}
}

func (f *fakeVolumes) ListDeployments(
	ctx context.Context, _ string, _ client.DeploymentFilter, _ int, _ string,
) (*client.Page[client.Deployment], error) {
	deployment, err := f.GetDeployment(ctx, clitest.DeploymentID)

	return &client.Page[client.Deployment]{Data: []client.Deployment{*deployment}}, err //nolint:wrapcheck // a test's own fake
}

func (f *fakeVolumes) GetRollout(context.Context, string) (*client.Rollout, error) {
	rollout := &client.Rollout{Nodes: []client.RolloutNode{
		{Node: "migrate", ComponentType: "JOB"}, {Node: "db", ComponentType: "EXTERNAL"},
	}}
	for _, part := range f.parts {
		rollout.Nodes = append(rollout.Nodes, client.RolloutNode{Node: part, ComponentType: "SERVICE"})
	}

	return rollout, nil
}

func (f *fakeVolumes) ListVolumes(
	_ context.Context, _ string, filter client.VolumeFilter, _ int, _ string,
) (*client.Page[client.Volume], error) {
	page := &client.Page[client.Volume]{}

	for index := range f.blocks {
		if filter.DeploymentID == "" || f.blocks[index].Metadata.DeploymentID == filter.DeploymentID {
			page.Data = append(page.Data, f.blocks[index])
		}
	}

	return page, nil
}

func (f *fakeVolumes) ListSharedVolumes(
	context.Context, string, client.VolumeFilter, int, string,
) (*client.Page[client.SharedVolume], error) {
	return &client.Page[client.SharedVolume]{Data: f.shared}, nil
}

func (f *fakeVolumes) GetVolume(_ context.Context, id string) (*client.Volume, error) {
	volume := aVolume(id, "data", clitest.DeploymentID, f.ends)
	volume.Status.FailureReason = "The storage is full"

	return &volume, nil
}

func (f *fakeVolumes) GetSharedVolume(_ context.Context, id string) (*client.SharedVolume, error) {
	volume := f.shared[0]
	volume.Metadata.ID, volume.Status.Phase = id, f.ends

	return &volume, nil
}

func (f *fakeVolumes) CreateVolume(_ context.Context, _, id string, input client.CreateVolumeInput) (*client.Volume, error) {
	volume := aVolume("vol-9", input.Name, id, "PENDING")
	volume.Status.BlockedReason = client.VolumeAwaitingPlacement

	f.Record("create %+v", input)

	return &volume, f.Refuse
}

func (f *fakeVolumes) CreateSharedVolume(_ context.Context, _, _ string, input client.CreateVolumeInput) (*client.SharedVolume, error) {
	f.Record("create shared %+v", input)

	return &f.shared[0], f.Refuse
}

func (f *fakeVolumes) DeleteVolume(_ context.Context, id string) error {
	f.Record("delete %s", id)

	return f.Refuse
}

func (f *fakeVolumes) DeleteSharedVolume(_ context.Context, id string) error {
	f.Record("delete %s", id)

	return f.Refuse
}

func (f *fakeVolumes) RetryVolume(_ context.Context, id string) error {
	f.Record("retry %s", id)

	return f.Refuse
}

func (f *fakeVolumes) RetrySharedVolume(_ context.Context, id string) error {
	f.ends = "AVAILABLE"

	f.Record("retry %s", id)

	return f.Refuse
}

func TestVolumeRead(t *testing.T) {
	stdout, _, err := runAgainst(t, someVolumes(), "volume", "list")
	if err != nil {
		t.Fatal(err)
	}

	// A volume outlives the name of its deployment.
	clitest.WantAll(t, stdout, "MOUNTED AT", "data     api         10 GiB", "3.0 GiB", "data     gone")

	stdout, _, err = runAgainst(t, someVolumes(), "volume", "list", "--deployment", "api", "--json")
	if err != nil {
		t.Fatal(err)
	}

	clitest.WantAll(t, stdout, `"deployment":"api"`, `"isAttached":true`)
	clitest.WantNone(t, stdout, "gone")

	stdout, _, err = runAgainst(t, someVolumes(), "volume", "get", "broken")
	if err != nil {
		t.Fatal(err)
	}

	clitest.WantAll(t, stdout, "The storage refused it", "Attached:", "no")

	stdout, _, err = runAgainst(t, someVolumes(), "volume", "get", clitest.ReplicaID, "--json")
	if err != nil {
		t.Fatal(err)
	}

	clitest.WantAll(t, stdout, `"id":"`+clitest.ReplicaID+`"`, `"deployment":"api"`)

	stdout, _, err = runAgainst(t, someVolumes(), "shared-volume", "get", "files", "--json")
	if err != nil {
		t.Fatal(err)
	}

	clitest.WantAll(t, stdout, `"id":"shr-1"`, `"isAttached":null`)
}

func TestVolumeOfTheSameNameIsNotGuessed(t *testing.T) {
	_, _, err := runAgainst(t, someVolumes(), "volume", "get", "data")
	clitest.WantAll(t, clitest.ExitError(t, err, clierrors.ExitUsage).Message, "2 volumes are named data", "vol-1  data  of api", "vol-4  data  of gone")

	if _, _, err = runAgainst(t, someVolumes(), "volume", "get", "data", "--deployment", "api"); err != nil {
		t.Error(err)
	}
}

func TestVolumeChanges(t *testing.T) {
	const created = "create {Name:data SizeGiB:10 MountPath:/data IsReadOnly:%v}"

	clitest.WantChanges(t, runAgainst, someVolumes, map[string]string{
		"volume create data --deployment api --size 10 --mount-path /data":                       fmt.Sprintf(created, false),
		"volume create data --deployment api --size 10 --mount-path /data --read-only --no-wait": fmt.Sprintf(created, true),
		"volume delete cache --yes": "delete vol-2",
		"volume retry broken":       "retry vol-3",
		"shared-volume create files --deployment api --size 20 --mount-path /files --no-wait": "create shared {Name:files SizeGiB:20 MountPath:/files IsReadOnly:false}",
		"shared-volume delete files --deployment api --yes":                                   "delete shr-1",
		"shared-volume retry lost":                                                            "retry shr-2",
	})
}

func TestVolumeRefusals(t *testing.T) {
	clitest.WantRefusals(t, runAgainst, someVolumes, map[string]int{
		"volume create data --deployment api --mount-path /data":                          clierrors.ExitUsage,
		"volume create data --deployment api --size 99999 --mount-path /data":             clierrors.ExitUsage,
		"volume create data --deployment api --size 1 --mount-path data":                  clierrors.ExitUsage,
		"volume create Data --deployment api --size 1 --mount-path /data":                 clierrors.ExitUsage,
		"shared-volume create data --deployment api --size 1 --mount-path /d --read-only": clierrors.ExitUsage,
		"volume list --deployment api --search data":                                      clierrors.ExitUsage,
		// One that a replica has cannot go, and nobody is asked.
		"volume delete data --deployment api":       clierrors.ExitConflict,
		"volume delete data --deployment api --yes": clierrors.ExitConflict,
		"volume delete leaving --yes":               clierrors.ExitConflict,
		"volume delete data --yes":                  clierrors.ExitUsage,
		"volume delete cache":                       clierrors.ExitConfirmation,
		"volume delete nothing --yes":               clierrors.ExitNotFound,
		"volume retry cache":                        clierrors.ExitConflict,
		"shared-volume delete files":                clierrors.ExitConfirmation,
	})
}

func TestVolumeDeletionQuestion(t *testing.T) {
	_, _, err := runAgainst(t, someVolumes(), "volume", "delete", "cache")
	clitest.WantAll(t, clitest.ExitError(t, err, clierrors.ExitConfirmation).Message, "cache of api (10 GiB, 3.0 GiB used, mounted at /data)",
		"lost for good", "No replica has it now")

	_, _, err = runAgainst(t, someVolumes(), "shared-volume", "delete", "files")
	clitest.WantAll(t, clitest.ExitError(t, err, clierrors.ExitConfirmation).Message, "files of api", "loses it at once")
}

func TestVolumeCreateFollows(t *testing.T) {
	args := []string{"volume", "create", "data", "--deployment", "api", "--size", "10", "--mount-path", "/data", "--timeout", "10ms"}

	_, stderr, err := runAgainst(t, someVolumes(), args...)
	if err != nil {
		t.Fatal(err)
	}

	clitest.WantAll(t, stderr, "Created the volume data of api, and a replica has it at /data")

	api := someVolumes()
	api.ends = "FAILED"

	_, _, err = runAgainst(t, api, args...)
	failure := clitest.ExitError(t, err, clierrors.ExitGeneral)
	clitest.WantAll(t, failure.Message, "The storage is full")
	clitest.WantAll(t, failure.Hint, "musher volume retry data --deployment api")

	api = someVolumes()
	api.ends = "AVAILABLE"

	_, _, err = runAgainst(t, api, args...)
	clitest.ExitError(t, err, clierrors.ExitTimeout)

	// What does not run gets its volume later, and nobody waits for that.
	api = someVolumes()
	api.Status.Phase = platform.PhaseSuspended

	_, stderr, err = runAgainst(t, api, args...)
	if err != nil {
		t.Fatal(err)
	}

	clitest.WantAll(t, stderr, "Accepted, and not finished yet", "It is made once the app runs")

	// It would be billed and never mounted.
	api = someVolumes()
	api.parts = []string{"web", "worker"}

	_, _, err = runAgainst(t, api, args...)
	clitest.WantAll(t, clitest.ExitError(t, err, clierrors.ExitConflict).Hint, "musher shared-volume create")

	if len(api.Recorded()) != 0 {
		t.Errorf("sent = %q, want nothing", api.Recorded())
	}
}
