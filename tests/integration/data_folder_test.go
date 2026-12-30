//go:build integration

package integration

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

const (
	// The storage volume the folders are made on. The default is that of
	// scripts/k8s-local-stack.sh, which names no default volume on the server.
	envVFolderVolume     = "INTEGRATION_STORAGE_VOLUME"
	defaultVFolderVolume = "local"

	vfolderStateTimeout = 2 * time.Minute

	vfolderCreating = "creating"
	vfolderReady    = "ready"
	vfolderFailed   = "failed"
	vfolderDeleted  = "deleted"
	vfolderPurging  = "purging"

	vfolderPurgeRequested = "purged"
)

// scenarioVFolder is a data folder as both protocols answer it. The values of the enums are in
// lower case.
type scenarioVFolder struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	State        string `json:"state"`
	DesiredState string `json:"desired_state"`
}

// vfolderAPI makes the data folder calls of one phase with one protocol. A folder of the
// scenarios is in the personal project of the caller.
type vfolderAPI struct {
	c        Caller
	protocol Protocol
	// volume is the storage volume of the folders create makes.
	volume string
}

func TestDataCreate(t *testing.T) {
	runVFolderScenario(t, "data.create", func(t *testing.T, s *Scenario, protocol Protocol) {
		api, name := vfolderAPI{c: s.Call(PhaseScenario), protocol: protocol}, s.Name("it-data")
		id := createScenarioVFolder(t, s, api, name)
		got := awaitReadyVFolder(t, api, id)
		if got.Name != name {
			t.Errorf("name = %q, want %q", got.Name, name)
		}
	})
}

func TestDataRename(t *testing.T) {
	runVFolderScenario(t, "data.rename", func(t *testing.T, s *Scenario, protocol Protocol) {
		id := createReadyVFolder(t, s)
		api, name := vfolderAPI{c: s.Call(PhaseScenario), protocol: protocol}, s.Name("it-data-renamed")
		if err := api.rename(t.Context(), id, name); err != nil {
			t.Fatal(err)
		}
		got, err := api.read(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		if got.Name != name {
			t.Errorf("name = %q, want %q", got.Name, name)
		}
	})
}

func TestDataTrashRestore(t *testing.T) {
	runVFolderScenario(t, "data.trash-restore", func(t *testing.T, s *Scenario, protocol Protocol) {
		id := createReadyVFolder(t, s)
		api := vfolderAPI{c: s.Call(PhaseScenario), protocol: protocol}
		if err := api.trash(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		trashed, err := api.read(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		if trashed.State != vfolderDeleted {
			t.Fatalf("state = %q, want %q", trashed.State, vfolderDeleted)
		}
		if err := api.restore(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		awaitReadyVFolder(t, api, id)
	})
}

func TestDataPurge(t *testing.T) {
	runVFolderScenario(t, "data.purge", func(t *testing.T, s *Scenario, protocol Protocol) {
		setup := vfolderAPI{c: s.Call(PhaseSetup), protocol: ProtocolREST}
		name := s.Name("it-data")
		id := createScenarioVFolder(t, s, setup, name)
		awaitReadyVFolder(t, setup, id)
		if err := setup.trash(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		api := vfolderAPI{c: s.Call(PhaseScenario), protocol: protocol}
		match := map[string]any{"name": map[string]any{"equals": name}}
		// The list shows the trashed folder, so that its absence later tells of the purge.
		trashed, err := api.list(t.Context(), match)
		if err != nil {
			t.Fatal(err)
		}
		if len(trashed) != 1 {
			t.Fatalf("vfolders before the purge = %+v, want the trashed one", trashed)
		}
		if err := api.purge(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		if err := api.waitGone(t.Context(), match); err != nil {
			t.Fatal(err)
		}
	})
}

func runVFolderScenario(t *testing.T, name string, body func(*testing.T, *Scenario, Protocol)) {
	t.Helper()
	for _, protocol := range []Protocol{ProtocolGraphQL, ProtocolREST} {
		t.Run(string(protocol), func(t *testing.T) {
			RunScenario(t, name, protocol, func(t *testing.T, s *Scenario) {
				body(t, s, protocol)
			})
		})
	}
}

// createScenarioVFolder creates a data folder that the cleanup purges.
func createScenarioVFolder(t *testing.T, s *Scenario, api vfolderAPI, name string) string {
	t.Helper()
	volume, err := s.Call(PhaseSetup).idByName(t.Context(), "/v2/storage-volumes/search", cmp.Or(os.Getenv(envVFolderVolume), defaultVFolderVolume))
	if err != nil {
		t.Fatalf("storage volume (set %s to its name): %v", envVFolderVolume, err)
	}
	api.volume = volume
	var id string
	// Registered before the request: the server may create it and the response be lost.
	Cleanup(t, func(ctx context.Context) error {
		// The id holds after a rename, the name stands in when no id came back.
		filter := map[string]any{"name": map[string]any{"equals": name}}
		if id != "" {
			filter = map[string]any{"id": map[string]any{"equals": id}}
		}
		return vfolderAPI{c: s.Call(PhaseCleanup), protocol: ProtocolREST}.remove(ctx, filter)
	})
	created, err := api.create(t.Context(), name)
	if err != nil {
		t.Fatal(err)
	}
	id = created
	return id
}

// createReadyVFolder prepares a data folder that is ready.
func createReadyVFolder(t *testing.T, s *Scenario) string {
	t.Helper()
	setup := vfolderAPI{c: s.Call(PhaseSetup), protocol: ProtocolREST}
	id := createScenarioVFolder(t, s, setup, s.Name("it-data"))
	awaitReadyVFolder(t, setup, id)
	return id
}

// awaitReadyVFolder waits for the folder to be ready and fails the test when it fails instead.
func awaitReadyVFolder(t *testing.T, api vfolderAPI, id string) scenarioVFolder {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), vfolderStateTimeout)
	defer cancel()
	var last scenarioVFolder
	err := Wait(ctx, func(ctx context.Context) (bool, error) {
		got, err := api.read(ctx, id)
		if err != nil {
			return false, err
		}
		last = got
		return got.State == vfolderReady || got.State == vfolderFailed, nil
	})
	if err != nil {
		t.Fatalf("vfolder %s, last state %q: %v", id, last.State, err)
	}
	if last.State != vfolderReady {
		t.Fatalf("state = %q, want %q", last.State, vfolderReady)
	}
	return last
}

func vfolderRoute(method, id, suffix string) Route {
	return Route{Method: method, Path: "/v2/vfolders/{vfolder_id}" + suffix, Args: []string{id}}
}

func (a vfolderAPI) create(ctx context.Context, name string) (string, error) {
	if a.protocol == ProtocolREST {
		in := map[string]any{"name": name, "storage_volume_id": a.volume}
		var created scenarioVFolder
		err := a.c.REST(ctx, Route{Method: http.MethodPost, Path: "/v2/vfolders"}, in, &created)
		return created.ID, err
	}
	var created struct {
		EntityID string `json:"entityId"`
	}
	in := map[string]any{"name": name, "storageVolumeId": a.volume}
	err := a.c.GraphQL(ctx, Operation{
		Field:     "createVFolder",
		Query:     `mutation($input: CreateVFolderInput!) { createVFolder(input: $input) { entityId } }`,
		Variables: map[string]any{"input": in},
	}, &created)
	return created.EntityID, err
}

func (a vfolderAPI) read(ctx context.Context, id string) (scenarioVFolder, error) {
	var got scenarioVFolder
	if a.protocol == ProtocolREST {
		err := a.c.REST(ctx, vfolderRoute(http.MethodGet, id, ""), nil, &got)
		return got, err
	}
	err := a.c.GraphQL(ctx, Operation{
		Field:     "vfolder",
		Query:     `query($id: UUID!) { vfolder(id: $id) { name state } }`,
		Variables: map[string]any{"id": id},
	}, &got)
	got.ID, got.State = id, strings.ToLower(got.State)
	return got, err
}

func (a vfolderAPI) rename(ctx context.Context, id, name string) error {
	in := map[string]any{"name": name}
	if a.protocol == ProtocolREST {
		return a.c.REST(ctx, vfolderRoute(http.MethodPatch, id, ""), in, nil)
	}
	return a.c.GraphQL(ctx, Operation{
		Field:     "updateVFolder",
		Query:     `mutation($id: UUID!, $input: UpdateVFolderInput!) { updateVFolder(id: $id, input: $input) { name } }`,
		Variables: map[string]any{"id": id, "input": in},
	}, nil)
}

// trash soft deletes the folder.
func (a vfolderAPI) trash(ctx context.Context, id string) error {
	if a.protocol == ProtocolREST {
		return a.c.REST(ctx, vfolderRoute(http.MethodPost, id, "/delete"), nil, nil)
	}
	return a.c.GraphQL(ctx, Operation{
		Field:     "deleteVFolder",
		Query:     `mutation($id: UUID!) { deleteVFolder(id: $id) { state } }`,
		Variables: map[string]any{"id": id},
	}, nil)
}

func (a vfolderAPI) restore(ctx context.Context, id string) error {
	if a.protocol == ProtocolREST {
		return a.c.REST(ctx, vfolderRoute(http.MethodPost, id, "/restore"), nil, nil)
	}
	return a.c.GraphQL(ctx, Operation{
		Field:     "restoreVFolder",
		Query:     `mutation($id: UUID!) { restoreVFolder(id: $id) { state } }`,
		Variables: map[string]any{"id": id},
	}, nil)
}

// purge requests the permanent deletion, which the worker finishes later.
func (a vfolderAPI) purge(ctx context.Context, id string) error {
	if a.protocol == ProtocolREST {
		return a.c.REST(ctx, vfolderRoute(http.MethodPost, id, "/purge"), map[string]any{}, nil)
	}
	return a.c.GraphQL(ctx, Operation{
		Field:     "purgeVFolder",
		Query:     `mutation($id: UUID!) { purgeVFolder(id: $id) { desiredState } }`,
		Variables: map[string]any{"id": id},
	}, nil)
}

// list returns the folders of the caller that match the filter, in any state: the search leaves
// all but the ready ones out without a state. match holds keys of the protocol's filter.
func (a vfolderAPI) list(ctx context.Context, match map[string]any) ([]scenarioVFolder, error) {
	states := []string{vfolderCreating, vfolderReady, vfolderFailed, vfolderDeleted, vfolderPurging}
	if a.protocol == ProtocolGraphQL {
		for i, state := range states {
			states[i] = strings.ToUpper(state)
		}
	}
	filter := map[string]any{"state": map[string]any{"in": states}}
	for key, value := range match {
		filter[key] = value
	}
	var page struct {
		Items []scenarioVFolder `json:"items"`
	}
	if a.protocol == ProtocolREST {
		err := a.c.REST(ctx, Route{Method: http.MethodPost, Path: "/v2/vfolders/my/search"}, map[string]any{"filter": filter}, &page)
		return page.Items, err
	}
	err := a.c.GraphQL(ctx, Operation{
		Field:     "myVFolders",
		Query:     `query($filter: ScopedVFolderFilter) { myVFolders(filter: $filter) { items { id: entityId name state desired_state: desiredState } } }`,
		Variables: map[string]any{"filter": filter},
	}, &page)
	for i := range page.Items {
		page.Items[i].State = strings.ToLower(page.Items[i].State)
		page.Items[i].DesiredState = strings.ToLower(page.Items[i].DesiredState)
	}
	return page.Items, err
}

// waitGone lists the folders until none matches, and tells the state it saw last when the time
// is up.
func (a vfolderAPI) waitGone(ctx context.Context, match map[string]any) error {
	ctx, cancel := context.WithTimeout(ctx, vfolderStateTimeout)
	defer cancel()
	var last []scenarioVFolder
	err := Wait(ctx, func(ctx context.Context) (bool, error) {
		got, err := a.list(ctx, match)
		if err != nil {
			return false, err
		}
		last = got
		return len(got) == 0, nil
	})
	if err != nil {
		return fmt.Errorf("vfolders %+v remain: %w", last, err)
	}
	return nil
}

// remove purges the folders that match from whatever state they are in, and waits until they are
// gone.
func (a vfolderAPI) remove(ctx context.Context, match map[string]any) error {
	found, err := a.list(ctx, match)
	if err != nil {
		return err
	}
	for _, folder := range found {
		err = errors.Join(err, a.removeOne(ctx, folder))
	}
	if err != nil {
		return err
	}
	return a.waitGone(ctx, match)
}

func (a vfolderAPI) removeOne(ctx context.Context, folder scenarioVFolder) error {
	if folder.State == vfolderPurging || folder.DesiredState == vfolderPurgeRequested {
		return nil
	}
	// A folder that is being created is not deleted until the worker is done with it.
	if folder.State == vfolderCreating {
		ctx, cancel := context.WithTimeout(ctx, vfolderStateTimeout)
		defer cancel()
		err := Wait(ctx, func(ctx context.Context) (bool, error) {
			got, err := a.read(ctx, folder.ID)
			if err != nil {
				return false, err
			}
			folder.State = got.State
			return got.State != vfolderCreating, nil
		})
		if err != nil {
			return fmt.Errorf("vfolder %s, last state %q: %w", folder.ID, folder.State, err)
		}
	}
	if folder.State != vfolderDeleted {
		if err := a.trash(ctx, folder.ID); err != nil {
			return err
		}
	}
	return a.purge(ctx, folder.ID)
}
