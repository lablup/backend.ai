//go:build integration

package integration

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"os"
	"slices"
	"testing"
	"time"
)

// imageLimit is one resource limit of an image, in the form of either API.
type imageLimit struct {
	SlotName string
	Min      *string
	Max      *string
}

type imageRESTLimit struct {
	SlotName string  `json:"slot_name"`
	Min      *string `json:"min"`
	Max      *string `json:"max"`
}

type imageGraphQLLimit struct {
	SlotName string  `json:"slotName"`
	Min      *string `json:"min"`
	Max      *string `json:"max"`
}

// registryValues are the values of a registry the scenarios set and read back.
type registryValues struct {
	Name      string
	URL       string
	SSLVerify bool
}

type registryRESTItem struct {
	ID           string  `json:"id"`
	RegistryName string  `json:"registry_name"`
	URL          string  `json:"url"`
	SSLVerify    bool    `json:"ssl_verify"`
	State        string  `json:"state"`
	DesiredState *string `json:"desired_state"`
}

type registryGraphQLItem struct {
	EntityID     string  `json:"entityId"`
	RegistryName string  `json:"registryName"`
	URL          string  `json:"url"`
	SSLVerify    bool    `json:"sslVerify"`
	State        string  `json:"state"`
	DesiredState *string `json:"desiredState"`
}

// registryState describes where the purge of a registry stands.
func registryState(state string, desired *string) string {
	if desired == nil {
		return "state=" + state
	}
	return "state=" + state + " desired_state=" + *desired
}

// registryType needs no settings, and nothing contacts the registry without a scan.
const registryType = "docker"

// registryPurgeTimeout bounds the wait for the worker to take a purged registry off the list.
const registryPurgeTimeout = time.Minute

const registryGraphQLFields = `entityId registryName url sslVerify`

func TestImageList(t *testing.T) {
	want := cmp.Or(os.Getenv(envImage), defaultImage)
	for _, protocol := range []Protocol{ProtocolGraphQL, ProtocolREST} {
		t.Run(string(protocol), func(t *testing.T) {
			RunScenario(t, "image.list", protocol, func(t *testing.T, s *Scenario) {
				c := s.Call(PhaseScenario)
				var got []string
				switch protocol {
				case ProtocolGraphQL:
					got = imageNamesByGraphQL(t, c, want)
				case ProtocolREST:
					got = imageNamesByREST(t, c, want)
				}
				if !slices.Equal(got, []string{want}) {
					t.Errorf("image names = %v, want [%s]", got, want)
				}
			})
		})
	}
}

// TestImageEditResourceLimit changes the limits of the shared image and writes the original ones
// back. Two test processes on one server at once are not supported: one can take the values of the
// other for the original ones and leave them.
func TestImageEditResourceLimit(t *testing.T) {
	for _, protocol := range []Protocol{ProtocolGraphQL, ProtocolREST} {
		t.Run(string(protocol), func(t *testing.T) {
			RunScenario(t, "image.edit-resource-limit", protocol, func(t *testing.T, s *Scenario) {
				ctx, setup := t.Context(), s.Call(PhaseSetup)
				id, err := setup.ImageID(ctx)
				if err != nil {
					t.Fatal(err)
				}
				original, err := readImageLimits(ctx, setup, id)
				if err != nil {
					t.Fatal(err)
				}
				// Registered before the request: the server may change the image and the response be lost.
				Cleanup(t, func(ctx context.Context) error {
					return restoreImageLimits(ctx, s.Call(PhaseCleanup), id, original)
				})
				changed := raisedImageMaximum(original)
				var got []imageLimit
				switch protocol {
				case ProtocolGraphQL:
					got = editImageLimitsByGraphQL(t, s.Call(PhaseScenario), id, changed)
				case ProtocolREST:
					got = editImageLimitsByREST(t, s.Call(PhaseScenario), id, changed)
				}
				if !sameImageLimits(got, changed) {
					t.Errorf("resource limits = %s, want %s", formatImageLimits(got), formatImageLimits(changed))
				}
			})
		})
	}
}

func TestRegistryCreate(t *testing.T) {
	for _, protocol := range []Protocol{ProtocolGraphQL, ProtocolREST} {
		t.Run(string(protocol), func(t *testing.T) {
			RunScenario(t, "registry.create", protocol, func(t *testing.T, s *Scenario) {
				want := newRegistryValues(s)
				_, got := createRegistry(t, s.Call(PhaseScenario), protocol, want)
				if got != want {
					t.Errorf("registry = %+v, want %+v", got, want)
				}
			})
		})
	}
}

func TestRegistryEdit(t *testing.T) {
	for _, protocol := range []Protocol{ProtocolGraphQL, ProtocolREST} {
		t.Run(string(protocol), func(t *testing.T) {
			RunScenario(t, "registry.edit", protocol, func(t *testing.T, s *Scenario) {
				want := newRegistryValues(s)
				id, _ := createRegistry(t, s.Call(PhaseSetup), ProtocolREST, want)
				want.URL += "/edited"
				want.SSLVerify = true
				var got registryValues
				switch protocol {
				case ProtocolGraphQL:
					got = editRegistryByGraphQL(t, s.Call(PhaseScenario), id, want)
				case ProtocolREST:
					got = editRegistryByREST(t, s.Call(PhaseScenario), id, want)
				}
				if got != want {
					t.Errorf("registry = %+v, want %+v", got, want)
				}
			})
		})
	}
}

func TestRegistryDelete(t *testing.T) {
	for _, protocol := range []Protocol{ProtocolGraphQL, ProtocolREST} {
		t.Run(string(protocol), func(t *testing.T) {
			RunScenario(t, "registry.delete", protocol, func(t *testing.T, s *Scenario) {
				want := newRegistryValues(s)
				id, _ := createRegistry(t, s.Call(PhaseSetup), ProtocolREST, want)
				c := s.Call(PhaseScenario)
				switch protocol {
				case ProtocolGraphQL:
					deleteRegistryByGraphQL(t, c, id, want.Name)
				case ProtocolREST:
					deleteRegistryByREST(t, c, id, want.Name)
				}
			})
		})
	}
}

func imageNamesByGraphQL(t *testing.T, c Caller, name string) []string {
	t.Helper()
	list := Operation{
		Field:     "adminImages",
		Query:     `query($filter: AdminImageFilter) { adminImages(filter: $filter) { items { name } } }`,
		Variables: map[string]any{"filter": map[string]any{"name": map[string]any{"equals": name}}},
	}
	var page struct {
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	if err := c.GraphQL(t.Context(), list, &page); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, item := range page.Items {
		names = append(names, item.Name)
	}
	return names
}

func imageNamesByREST(t *testing.T, c Caller, name string) []string {
	t.Helper()
	var page struct {
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	in := map[string]any{"filter": map[string]any{"name": map[string]any{"equals": name}}}
	if err := c.REST(t.Context(), Route{Method: http.MethodPost, Path: "/v2/images/search"}, in, &page); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, item := range page.Items {
		names = append(names, item.Name)
	}
	return names
}

func imageRoute(method, id string) Route {
	return Route{Method: method, Path: "/v2/images/{image_id}", Args: []string{id}}
}

func readImageLimits(ctx context.Context, c Caller, id string) ([]imageLimit, error) {
	var got struct {
		ResourceLimits []imageRESTLimit `json:"resource_limits"`
	}
	if err := c.REST(ctx, imageRoute(http.MethodGet, id), nil, &got); err != nil {
		return nil, err
	}
	var limits []imageLimit
	for _, l := range got.ResourceLimits {
		limits = append(limits, imageLimit(l))
	}
	return limits, nil
}

func updateImageLimits(ctx context.Context, c Caller, id string, limits []imageLimit) error {
	// Not nil: the server leaves the limits as they are for a null list.
	in := make([]imageRESTLimit, 0, len(limits))
	for _, l := range limits {
		in = append(in, imageRESTLimit(l))
	}
	return c.REST(ctx, imageRoute(http.MethodPatch, id), map[string]any{"resource_limits": in}, nil)
}

// restoreImageLimits writes the limits the image had and checks that it has them.
func restoreImageLimits(ctx context.Context, c Caller, id string, original []imageLimit) error {
	if err := updateImageLimits(ctx, c, id, original); err != nil {
		return err
	}
	got, err := readImageLimits(ctx, c, id)
	if err != nil {
		return err
	}
	if !sameImageLimits(got, original) {
		return errors.New("resource limits are " + formatImageLimits(got) + " after the restore, want " + formatImageLimits(original))
	}
	return nil
}

// raisedImageMaximum returns the limits with another cpu maximum, far above what a session asks
// for, so that the sessions of other scenarios are still accepted.
func raisedImageMaximum(original []imageLimit) []imageLimit {
	maximum := "1024"
	changed := slices.Clone(original)
	i := slices.IndexFunc(changed, func(l imageLimit) bool { return l.SlotName == "cpu" })
	if i < 0 {
		return append(changed, imageLimit{SlotName: "cpu", Max: &maximum})
	}
	if sameImageBound(changed[i].Max, &maximum) {
		maximum = "1023"
	}
	changed[i].Max = &maximum
	return changed
}

// sameImageBound compares two bounds as numbers: the server may write one in another form.
func sameImageBound(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	x, okx := new(big.Rat).SetString(*a)
	y, oky := new(big.Rat).SetString(*b)
	return okx && oky && x.Cmp(y) == 0
}

func sameImageLimits(a, b []imageLimit) bool {
	bySlot := func(x, y imageLimit) int { return cmp.Compare(x.SlotName, y.SlotName) }
	return slices.EqualFunc(slices.SortedFunc(slices.Values(a), bySlot), slices.SortedFunc(slices.Values(b), bySlot), func(x, y imageLimit) bool {
		return x.SlotName == y.SlotName && sameImageBound(x.Min, y.Min) && sameImageBound(x.Max, y.Max)
	})
}

func formatImageLimits(limits []imageLimit) string {
	text := "["
	for _, l := range limits {
		lo, hi := "-", "-"
		if l.Min != nil {
			lo = *l.Min
		}
		if l.Max != nil {
			hi = *l.Max
		}
		text += " " + l.SlotName + ":" + lo + ".." + hi
	}
	return text + " ]"
}

// editImageLimitsByGraphQL changes the limits and returns those read back.
func editImageLimitsByGraphQL(t *testing.T, c Caller, id string, limits []imageLimit) []imageLimit {
	t.Helper()
	in := make([]imageGraphQLLimit, 0, len(limits))
	for _, l := range limits {
		in = append(in, imageGraphQLLimit(l))
	}
	update := Operation{
		Field:     "updateImage",
		Query:     `mutation($id: UUID!, $input: UpdateImageInput!) { updateImage(id: $id, input: $input) { entityId } }`,
		Variables: map[string]any{"id": id, "input": map[string]any{"resourceLimits": in}},
	}
	if err := c.GraphQL(t.Context(), update, nil); err != nil {
		t.Fatal(err)
	}
	read := Operation{
		Field:     "image",
		Query:     `query($id: UUID!) { image(id: $id) { resourceLimits { slotName min max } } }`,
		Variables: map[string]any{"id": id},
	}
	var got struct {
		ResourceLimits []imageGraphQLLimit `json:"resourceLimits"`
	}
	if err := c.GraphQL(t.Context(), read, &got); err != nil {
		t.Fatal(err)
	}
	var out []imageLimit
	for _, l := range got.ResourceLimits {
		out = append(out, imageLimit(l))
	}
	return out
}

// editImageLimitsByREST changes the limits and returns those read back.
func editImageLimitsByREST(t *testing.T, c Caller, id string, limits []imageLimit) []imageLimit {
	t.Helper()
	if err := updateImageLimits(t.Context(), c, id, limits); err != nil {
		t.Fatal(err)
	}
	got, err := readImageLimits(t.Context(), c, id)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func newRegistryValues(s *Scenario) registryValues {
	// The .invalid domain never resolves.
	name := s.Name("it-registry") + ".invalid"
	// Not the server default (true), so that reading it back shows it was stored.
	return registryValues{Name: name, URL: "https://" + name, SSLVerify: false}
}

func registryRoute(method, suffix, id string) Route {
	return Route{Method: method, Path: "/v2/container-registries/{container_registry_id}" + suffix, Args: []string{id}}
}

// createRegistry creates a registry that the cleanup purges, and returns its id and the values
// read back.
func createRegistry(t *testing.T, c Caller, protocol Protocol, in registryValues) (string, registryValues) {
	t.Helper()
	ctx, s := t.Context(), c.s
	var id string
	// Registered before the request: the server may create it and the response be lost.
	Cleanup(t, func(ctx context.Context) error {
		c := s.Call(PhaseCleanup)
		if id != "" {
			return removeRegistry(ctx, c, id)
		}
		ids, err := registryIDs(ctx, c, in.Name)
		for _, found := range ids {
			err = errors.Join(err, removeRegistry(ctx, c, found))
		}
		return err
	})
	if protocol == ProtocolGraphQL {
		create := Operation{
			Field: "adminCreateContainerRegistry",
			Query: `mutation($input: CreateContainerRegistryInput!) { adminCreateContainerRegistry(input: $input) { entityId } }`,
			Variables: map[string]any{"input": map[string]any{
				"registryName": in.Name, "url": in.URL, "type": registryType, "sslVerify": in.SSLVerify,
			}},
		}
		var created registryGraphQLItem
		if err := c.GraphQL(ctx, create, &created); err != nil {
			t.Fatal(err)
		}
		id = created.EntityID
		return id, readRegistryByGraphQL(t, c, id)
	}
	body := map[string]any{"registry_name": in.Name, "url": in.URL, "type": registryType, "ssl_verify": in.SSLVerify}
	var created registryRESTItem
	if err := c.REST(ctx, Route{Method: http.MethodPost, Path: "/v2/container-registries"}, body, &created); err != nil {
		t.Fatal(err)
	}
	id = created.ID
	return id, readRegistryByREST(t, c, id)
}

func readRegistryByGraphQL(t *testing.T, c Caller, id string) registryValues {
	t.Helper()
	read := Operation{
		Field:     "containerRegistry",
		Query:     `query($id: UUID!) { containerRegistry(id: $id) { ` + registryGraphQLFields + ` } }`,
		Variables: map[string]any{"id": id},
	}
	var got registryGraphQLItem
	if err := c.GraphQL(t.Context(), read, &got); err != nil {
		t.Fatal(err)
	}
	return registryValues{Name: got.RegistryName, URL: got.URL, SSLVerify: got.SSLVerify}
}

func readRegistryByREST(t *testing.T, c Caller, id string) registryValues {
	t.Helper()
	var got registryRESTItem
	if err := c.REST(t.Context(), registryRoute(http.MethodGet, "", id), nil, &got); err != nil {
		t.Fatal(err)
	}
	return registryValues{Name: got.RegistryName, URL: got.URL, SSLVerify: got.SSLVerify}
}

func editRegistryByGraphQL(t *testing.T, c Caller, id string, to registryValues) registryValues {
	t.Helper()
	update := Operation{
		Field:     "updateContainerRegistry",
		Query:     `mutation($id: UUID!, $input: UpdateContainerRegistryInput!) { updateContainerRegistry(id: $id, input: $input) { entityId } }`,
		Variables: map[string]any{"id": id, "input": map[string]any{"url": to.URL, "sslVerify": to.SSLVerify}},
	}
	if err := c.GraphQL(t.Context(), update, nil); err != nil {
		t.Fatal(err)
	}
	return readRegistryByGraphQL(t, c, id)
}

func editRegistryByREST(t *testing.T, c Caller, id string, to registryValues) registryValues {
	t.Helper()
	body := map[string]any{"url": to.URL, "ssl_verify": to.SSLVerify}
	if err := c.REST(t.Context(), registryRoute(http.MethodPatch, "", id), body, nil); err != nil {
		t.Fatal(err)
	}
	return readRegistryByREST(t, c, id)
}

// deleteRegistryByGraphQL purges the registry and reads the list until it is not there.
func deleteRegistryByGraphQL(t *testing.T, c Caller, id, name string) {
	t.Helper()
	list := Operation{
		Field:     "adminContainerRegistries",
		Query:     `query($filter: AdminContainerRegistryFilter) { adminContainerRegistries(filter: $filter) { items { state desiredState } } }`,
		Variables: map[string]any{"filter": map[string]any{"registryName": map[string]any{"equals": name}}},
	}
	listed := func(ctx context.Context) ([]string, error) {
		var page struct {
			Items []registryGraphQLItem `json:"items"`
		}
		if err := c.GraphQL(ctx, list, &page); err != nil {
			return nil, err
		}
		var states []string
		for _, item := range page.Items {
			states = append(states, registryState(item.State, item.DesiredState))
		}
		return states, nil
	}
	requireRegistryListed(t, listed)
	purge := Operation{
		Field:     "purgeContainerRegistry",
		Query:     `mutation($id: UUID!) { purgeContainerRegistry(id: $id) { entityId } }`,
		Variables: map[string]any{"id": id},
	}
	if err := c.GraphQL(t.Context(), purge, nil); err != nil {
		t.Fatal(err)
	}
	waitRegistryUnlisted(t, listed)
}

// deleteRegistryByREST purges the registry and reads the list until it is not there.
func deleteRegistryByREST(t *testing.T, c Caller, id, name string) {
	t.Helper()
	listed := func(ctx context.Context) ([]string, error) {
		items, err := searchRegistries(ctx, c, name)
		var states []string
		for _, item := range items {
			states = append(states, registryState(item.State, item.DesiredState))
		}
		return states, err
	}
	requireRegistryListed(t, listed)
	if err := c.REST(t.Context(), registryRoute(http.MethodPost, "/purge", id), nil, nil); err != nil {
		t.Fatal(err)
	}
	waitRegistryUnlisted(t, listed)
}

// requireRegistryListed checks that the list shows the registry: without it, a list that is always
// empty would pass for the delete.
func requireRegistryListed(t *testing.T, list func(context.Context) ([]string, error)) {
	t.Helper()
	states, err := list(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(states) != 1 {
		t.Fatalf("the list shows %v before the delete, want one registry", states)
	}
}

// waitRegistryUnlisted waits until list returns nothing: the purge request does not wait for the
// worker, so the registry stays on the list until the worker takes it up.
func waitRegistryUnlisted(t *testing.T, list func(context.Context) ([]string, error)) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), registryPurgeTimeout)
	defer cancel()
	var last []string
	err := Wait(ctx, func(ctx context.Context) (bool, error) {
		states, err := list(ctx)
		if err != nil {
			return false, err
		}
		last = states
		return len(states) == 0, nil
	})
	if err != nil {
		t.Fatalf("the registry is still listed %v: %v", last, err)
	}
}

func searchRegistries(ctx context.Context, c Caller, name string) ([]registryRESTItem, error) {
	var page struct {
		Items []registryRESTItem `json:"items"`
	}
	in := map[string]any{"filter": map[string]any{"registry_name": map[string]any{"equals": name}}}
	err := c.REST(ctx, Route{Method: http.MethodPost, Path: "/v2/container-registries/search"}, in, &page)
	return page.Items, err
}

func registryIDs(ctx context.Context, c Caller, name string) ([]string, error) {
	items, err := searchRegistries(ctx, c, name)
	var ids []string
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	return ids, err
}

// removeRegistry purges the registry unless a purge is under way, and waits until it is gone.
func removeRegistry(ctx context.Context, c Caller, id string) error {
	var got registryRESTItem
	err := c.REST(ctx, registryRoute(http.MethodGet, "", id), nil, &got)
	if isRegistryGone(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if got.DesiredState == nil {
		if err := c.REST(ctx, registryRoute(http.MethodPost, "/purge", id), nil, nil); err != nil {
			return err
		}
	}
	err = Wait(ctx, func(ctx context.Context) (bool, error) {
		err := c.REST(ctx, registryRoute(http.MethodGet, "", id), nil, &got)
		if isRegistryGone(err) {
			return true, nil
		}
		return false, err
	})
	if err != nil {
		return fmt.Errorf("registry %s is not gone, %s: %w", id, registryState(got.State, got.DesiredState), err)
	}
	return nil
}

func isRegistryGone(err error) bool {
	call, ok := errors.AsType[*CallError](err)
	return ok && call.Status == http.StatusNotFound
}
