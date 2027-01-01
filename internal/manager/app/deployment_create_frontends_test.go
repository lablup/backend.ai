package app_test

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/manager/app"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// frontendCreateEnv creates deployments and model deployments with a list of ingress frontends.
type frontendCreateEnv struct {
	recipeStartEnv
	t *testing.T
	// The default groups of both purposes, and groups with the port 8443: taken is allowed to the
	// project, closed is not.
	public, authenticated, taken, closed uuid.UUID
	variant, folder                      uuid.UUID
}

func newFrontendCreateEnv(t *testing.T) frontendCreateEnv {
	t.Helper()
	e := frontendCreateEnv{recipeStartEnv: newRecipeStartEnv(t), t: t}
	w := e.w
	project := entity.NewID[entity.ProjectKind](w.Project)
	deploymentType := entity.DeploymentKind{}.Type()
	seed.NewRole(t, e.pool, seed.Role{
		Scope: project.Runtime(), Users: []entity.UserID{entity.NewID[entity.UserKind](w.User)},
		Grants: []seed.Grant{
			{On: deploymentType, Perm: rbac.PermissionCreate}, {On: ingress.Kind{}.Type(), Perm: rbac.PermissionCreate}, {On: deploymentType, Perm: rbac.PermissionRead},
			{On: deploymentType, Perm: rbac.PermissionUpdate}, {On: entity.VFolderKind{}.Type(), Perm: rbac.PermissionRead},
		},
	})
	w.Scan(t, &e.public, `SELECT id FROM ingress_gateway_groups WHERE is_default AND purpose = 'public'`)
	w.Scan(t, &e.authenticated, `SELECT id FROM ingress_gateway_groups WHERE is_default AND purpose = 'authenticated'`)
	group := func(name string) uuid.UUID {
		r := e.post("admin", "/v2/ingress-gateway-groups", map[string]any{
			"name": name, "purpose": "authenticated", "network": "internal", "wildcard_domain": name + ".example.com",
			"https_ports": []any{8443},
		})
		wantStatus(t, name, r, http.StatusCreated)
		return uuid.MustParse(r.body["id"].(string))
	}
	e.taken, e.closed = group("taken"), group("closed")
	w.Exec(t, `INSERT INTO entity_ingress_gateway_group_relations (ingress_gateway_group_id, entity_type, entity_id)
		SELECT @group, h.entity_type, h.entity_id FROM (
			SELECT 'domain' AS entity_type, domain_id AS entity_id FROM projects WHERE id = @project
			UNION ALL SELECT 'project', @project) h`, pgx.NamedArgs{"group": e.taken, "project": w.Project})
	w.Scan(t, &e.variant, `INSERT INTO runtime_variants (name, default_model_definition) VALUES ('rv', @d) RETURNING id`, pgx.NamedArgs{
		"d": `{"models":[{"name":"m","model_path":"/models","service":{"port":8000,"start_command":"serve"}}]}`,
	})
	w.Scan(t, &e.folder, `INSERT INTO vfolders (name, project_id, unmanaged_path, quota_scope_id, usage_mode, cloneable, default_mount_permission, state)
		VALUES ('weights', @p, '/mnt/weights', 'project:x', 'model', false, 'ro', 'ready') RETURNING id`, pgx.NamedArgs{"p": w.Project})
	require.NoError(t, pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(t.Context(), tx, entity.NewID[entity.VFolderKind](e.folder).Runtime(),
			[]entity.RuntimeID{project.Runtime()})
	}))
	return e
}

// deploymentBody is the REST input of a deployment with the ports 8000 and 9000, HTTP, and 5900,
// TCP.
func (e frontendCreateEnv) deploymentBody(name string) map[string]any {
	return map[string]any{
		"project_id": e.w.Project, "resource_group_id": e.w.Group, "name": name,
		"initial_revision": map[string]any{
			"image_id": e.w.Image, "resource_slots": []any{map[string]any{"slot_name": "cpu", "quantity": "1"}},
			"ports": []any{
				map[string]any{"port": 8000, "protocol": "http"}, map[string]any{"port": 9000, "protocol": "http"},
				map[string]any{"port": 5900, "protocol": "tcp"},
			},
		},
	}
}

// deploymentGQL is deploymentBody of the GraphQL input.
func (e frontendCreateEnv) deploymentGQL(name string) map[string]any {
	return map[string]any{
		"projectId": e.w.Project, "resourceGroupId": e.w.Group, "name": name,
		"initialRevision": map[string]any{
			"imageId": e.w.Image, "resourceSlots": []any{e.slot("cpu", "1")},
			"ports": []any{
				map[string]any{"port": 8000, "protocol": "HTTP"}, map[string]any{"port": 9000, "protocol": "HTTP"},
				map[string]any{"port": 5900, "protocol": "TCP"},
			},
		},
	}
}

func (e frontendCreateEnv) modelBody(name string, revision map[string]any) map[string]any {
	first := map[string]any{
		"runtime_variant_id": e.variant, "image_id": e.w.Image, "model_mount_config": map[string]any{"vfolder_id": e.folder},
		"resource_slots": []any{map[string]any{"slot_name": "cpu", "quantity": "1"}},
	}
	for k, v := range revision {
		first[k] = v
	}
	return map[string]any{"project_id": e.w.Project, "resource_group_id": e.w.Group, "name": name, "initial_revision": first}
}

func (e frontendCreateEnv) modelGQL(name string, revision map[string]any) map[string]any {
	first := map[string]any{
		"runtimeVariantId": e.variant, "imageId": e.w.Image, "modelMountConfig": map[string]any{"vfolderId": e.folder},
		"resourceSlots": []any{e.slot("cpu", "1")},
	}
	for k, v := range revision {
		first[k] = v
	}
	return map[string]any{"projectId": e.w.Project, "resourceGroupId": e.w.Group, "name": name, "initialRevision": first}
}

func (e frontendCreateEnv) gql(mutation string, input map[string]any) reply {
	e.t.Helper()
	r := e.post("user", "/admin/gql", map[string]any{"query": mutation, "variables": map[string]any{"input": input}})
	wantStatus(e.t, "graphql", r, http.StatusOK)
	return r
}

const (
	createDeploymentMutation      = `mutation ($input: CreateDeploymentInput!) { createDeployment(input: $input) { entityId } }`
	createModelDeploymentMutation = `mutation ($input: CreateModelDeploymentInput!) { createModelDeployment(input: $input) { entityId } }`
)

// restCreated is the id of a deployment created over REST.
func (e frontendCreateEnv) restCreated(path string, body map[string]any) string {
	e.t.Helper()
	r := e.post("user", path, body)
	wantStatus(e.t, body["name"].(string), r, http.StatusCreated)
	return r.body["id"].(string)
}

func (e frontendCreateEnv) gqlCreated(mutation, field string, input map[string]any) string {
	e.t.Helper()
	r := e.gql(mutation, input)
	require.Nil(e.t, r.body["errors"], e.text(r.body))
	return r.body["data"].(map[string]any)[field].(map[string]any)["entityId"].(string)
}

// frontends lists the frontends of a deployment as `port group`.
func (e frontendCreateEnv) frontends(deployment string) []string {
	e.t.Helper()
	rows, err := e.pool.Query(e.t.Context(), `SELECT coalesce(b.port::text, '-') || ' ' ||
			CASE f.ingress_gateway_group_id WHEN $2 THEN 'public' WHEN $3 THEN 'authenticated' WHEN $4 THEN 'taken' ELSE 'other' END
		FROM ingress_frontends f JOIN ingress_backends b ON b.ingress_id = f.ingress_id WHERE b.entity_id = $1 ORDER BY 1`,
		deployment, e.public, e.authenticated, e.taken)
	require.NoError(e.t, err)
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(e.t, err)
	return out
}

// left counts the rows a create of a deployment writes.
func (e frontendCreateEnv) left() []int {
	e.t.Helper()
	var out []int
	for _, from := range []string{
		"deployments", "deployment_revisions", "model_revisions", "ingresses", "ingress_frontends", "virtual_entities",
	} {
		var n int
		require.NoError(e.t, e.pool.QueryRow(e.t.Context(), "SELECT count(*) FROM "+from).Scan(&n))
		out = append(out, n)
	}
	return out
}

// Both creates of a deployment take a list of ingress frontends over both APIs: left out it is
// the default, an empty one makes no address.
func TestServerCreatesADeploymentWithIngressFrontends(t *testing.T) {
	t.Parallel()
	e := newFrontendCreateEnv(t)
	item := func(port int, group uuid.UUID) map[string]any {
		return map[string]any{"target_port": port, "ingress_gateway_group_id": group}
	}
	itemGQL := func(port int, group uuid.UUID) map[string]any {
		return map[string]any{"targetPort": port, "ingressGatewayGroupId": group}
	}
	for name, c := range map[string]struct {
		rest, graphql []any
		want          []string
	}{
		"public":    {[]any{item(9000, e.public)}, []any{itemGQL(9000, e.public)}, []string{"9000 public"}},
		"two-ports": {[]any{item(8000, e.public), item(9000, e.taken)}, []any{itemGQL(8000, e.public), itemGQL(9000, e.taken)}, []string{"8000 public", "9000 taken"}},
		"left-out":  {nil, nil, []string{"- authenticated"}},
		"empty":     {[]any{}, []any{}, []string{}},
	} {
		rest, graphql := e.deploymentBody("rest-"+name), e.deploymentGQL("gql-"+name)
		if c.rest != nil {
			rest["ingress_frontends"], graphql["ingressFrontends"] = c.rest, c.graphql
		}
		require.Equal(t, c.want, e.frontends(e.restCreated("/v2/deployments", rest)), "rest "+name)
		require.Equal(t, c.want, e.frontends(e.gqlCreated(createDeploymentMutation, "createDeployment", graphql)), "graphql "+name)
	}
	null := e.deploymentBody("rest-null")
	null["ingress_frontends"] = nil
	require.Equal(t, []string{"- authenticated"}, e.frontends(e.restCreated("/v2/deployments", null)))
	nullGQL := e.deploymentGQL("gql-null")
	nullGQL["ingressFrontends"] = nil
	require.Equal(t, []string{"- authenticated"}, e.frontends(e.gqlCreated(createDeploymentMutation, "createDeployment", nullGQL)))

	// A model deployment, without and with a public preset.
	preset := e.post("admin", "/v2/deployment-revision-presets", map[string]any{
		"runtime_variant_id": e.variant, "name": "public", "image_id": e.w.Image,
		"deployment_defaults": map[string]any{"ingress_frontends": []any{map[string]any{"ingress_gateway_group_id": e.public}}},
	})
	wantStatus(t, "preset", preset, http.StatusCreated)
	presetID := preset.body["id"]
	for name, c := range map[string]struct {
		preset        bool
		rest, graphql []any
		want          []string
	}{
		"plain":           {false, nil, nil, []string{"- authenticated"}},
		"listed":          {false, []any{item(8000, e.taken)}, []any{itemGQL(8000, e.taken)}, []string{"8000 taken"}},
		"none":            {false, []any{}, []any{}, []string{}},
		"preset":          {true, nil, nil, []string{"- public"}},
		"preset-and-list": {true, []any{item(8000, e.taken)}, []any{itemGQL(8000, e.taken)}, []string{"8000 taken"}},
		"preset-and-none": {true, []any{}, []any{}, []string{}},
	} {
		var revision, revisionGQL map[string]any
		if c.preset {
			revision, revisionGQL = map[string]any{"revision_preset_id": presetID}, map[string]any{"revisionPresetId": presetID}
		}
		rest, graphql := e.modelBody("rest-model-"+name, revision), e.modelGQL("gql-model-"+name, revisionGQL)
		if c.rest != nil {
			rest["ingress_frontends"], graphql["ingressFrontends"] = c.rest, c.graphql
		}
		require.Equal(t, c.want, e.frontends(e.restCreated("/v2/model-deployments", rest)), "rest "+name)
		require.Equal(t, c.want, e.frontends(e.gqlCreated(createModelDeploymentMutation, "createModelDeployment", graphql)), "graphql "+name)
	}

	// The update takes neither the public setting nor the port of the route, and a change of
	// another field leaves the addresses.
	body := e.deploymentBody("updated")
	body["ingress_frontends"] = []any{item(8000, e.public)}
	id := e.restCreated("/v2/deployments", body)
	before := e.frontends(id)
	patch := func(in map[string]any) reply {
		return as(t, "user").do(http.MethodPatch, e.base+app.APIPrefix+"/v2/deployments/"+id, e.text(in))
	}
	for _, in := range []map[string]any{{"open_to_public": false}, {"open_to_public": nil}, {"route_port": nil}} {
		wantStatus(t, "update", patch(in), http.StatusBadRequest)
		bulk := map[string]any{"items": []any{map[string]any{"id": id, "input": in}}}
		wantStatus(t, "bulk update", e.post("user", "/v2/deployments/partial-bulk-update", bulk), http.StatusBadRequest)
	}
	wantStatus(t, "name", patch(map[string]any{"name": "renamed"}), http.StatusOK)
	require.Equal(t, before, e.frontends(id))
}

// A create that a frontend refuses names the field of the item and leaves nothing.
func TestServerRefusesADeploymentWithItsIngressFrontends(t *testing.T) {
	t.Parallel()
	e := newFrontendCreateEnv(t)
	holder := e.deploymentBody("holder")
	holder["ingress_frontends"] = []any{map[string]any{"target_port": 8000, "ingress_gateway_group_id": e.taken, "port": 8443, "subdomain": "held"}}
	e.restCreated("/v2/deployments", holder)
	before := e.left()

	for name, c := range map[string]struct {
		group          uuid.UUID
		target         int
		more, moreGQL  map[string]any
		status         int
		field, inGraph string
	}{
		"a port in use": {
			group: e.taken, target: 9000, more: map[string]any{"port": 8443, "port_enforcement": "strict"},
			moreGQL: map[string]any{"port": 8443, "portEnforcement": "STRICT"}, status: http.StatusConflict,
			field: "ingress_frontends[0].port", inGraph: "ingressFrontends[0].port",
		},
		"a name in use": {
			group: e.taken, target: 9000, more: map[string]any{"subdomain": "held"}, moreGQL: map[string]any{"subdomain": "held"},
			status: http.StatusConflict, field: "ingress_frontends[0].subdomain", inGraph: "ingressFrontends[0].subdomain",
		},
		"a group that is not allowed": {
			group: e.closed, target: 9000, status: http.StatusBadRequest,
			field: "ingress_frontends[0]", inGraph: "ingressFrontends[0]",
		},
		"a port that is not HTTP": {
			group: e.public, target: 5900, status: http.StatusBadRequest,
			field: "ingress_frontends[0].target_port", inGraph: "ingressFrontends[0].targetPort",
		},
	} {
		item := map[string]any{"target_port": c.target, "ingress_gateway_group_id": c.group}
		itemGQL := map[string]any{"targetPort": c.target, "ingressGatewayGroupId": c.group}
		for k, v := range c.more {
			item[k] = v
		}
		for k, v := range c.moreGQL {
			itemGQL[k] = v
		}
		body, input := e.deploymentBody("refused"), e.deploymentGQL("refused")
		body["ingress_frontends"], input["ingressFrontends"] = []any{item}, []any{itemGQL}
		r := e.post("user", "/v2/deployments", body)
		wantStatus(t, name, r, c.status)
		require.Equal(t, c.field, r.body["data"].(map[string]any)["errors"].([]any)[0].(map[string]any)["field"], name)
		gql := e.gql(createDeploymentMutation, input)
		require.Equal(t, r.body["error_code"], gqlExtensions(t, gql)["code"], name)
		require.Equal(t, c.inGraph, gqlExtensions(t, gql)["errors"].([]any)[0].(map[string]any)["field"], name)
		require.Equal(t, before, e.left(), name)

		if c.target != 9000 {
			item["target_port"], itemGQL["targetPort"] = c.target, c.target
		} else {
			item["target_port"], itemGQL["targetPort"] = 8000, 8000
		}
		model, modelInput := e.modelBody("refused", nil), e.modelGQL("refused", nil)
		model["ingress_frontends"], modelInput["ingressFrontends"] = []any{item}, []any{itemGQL}
		r = e.post("user", "/v2/model-deployments", model)
		wantStatus(t, "model "+name, r, c.status)
		require.Equal(t, c.field, r.body["data"].(map[string]any)["errors"].([]any)[0].(map[string]any)["field"], "model "+name)
		gql = e.gql(createModelDeploymentMutation, modelInput)
		require.Equal(t, c.inGraph, gqlExtensions(t, gql)["errors"].([]any)[0].(map[string]any)["field"], "model "+name)
		require.Equal(t, before, e.left(), "model "+name)
	}
}

// The creates no longer take the public setting and the port of the route: REST answers bad
// request, as the decoder would drop them, and GraphQL has no such field.
func TestServerRefusesTheRemovedInputsOfADeploymentCreate(t *testing.T) {
	t.Parallel()
	e := newFrontendCreateEnv(t)
	before := e.left()
	for field, value := range map[string]any{"open_to_public": false, "route_port": 8000, "Open_To_Public": true} {
		for path, body := range map[string]map[string]any{
			"/v2/deployments": e.deploymentBody("old"), "/v2/model-deployments": e.modelBody("old", nil),
		} {
			body[field] = value
			r := e.post("user", path, body)
			wantStatus(t, path+" "+field, r, http.StatusBadRequest)
			require.Contains(t, e.text(r.body), "ingress_frontends", path+" "+field)
		}
	}
	for field, value := range map[string]any{"openToPublic": false, "routePort": 8000} {
		for mutation, input := range map[string]map[string]any{
			createDeploymentMutation: e.deploymentGQL("old"), createModelDeploymentMutation: e.modelGQL("old", nil),
		} {
			input[field] = value
			r := e.post("user", "/admin/gql", map[string]any{"query": mutation, "variables": map[string]any{"input": input}})
			wantStatus(t, field, r, http.StatusUnprocessableEntity)
			require.Contains(t, e.text(r.body), field)
		}
	}
	require.Equal(t, before, e.left())
}

// recipeOfList is a deployment recipe with the list of ingress frontends in its common settings.
func (e frontendCreateEnv) recipeOfList(name, kind string, list []any) string {
	revision := map[string]any{"imageId": e.w.Image, "resourceSlots": []any{e.slot("cpu", "1")}}
	inputs := []any{}
	if kind == "deployment" {
		revision["ports"] = []any{map[string]any{"port": 8000, "protocol": "HTTP"}, map[string]any{"port": 9000, "protocol": "HTTP"}}
	} else {
		revision["runtimeVariantId"] = e.variant
		inputs = []any{map[string]any{"name": "model", "type": "vfolder", "default_vfolder_id": e.folder,
			"target": map[string]any{"mount_destination": "/models"}}}
	}
	common := map[string]any{"initialRevision": revision}
	if list != nil {
		common["ingressFrontends"] = list
	}
	return e.made(name, kind, common, inputs, e.configuration("cpu", map[string]any{"type": "cpu"}, map[string]any{}))
}

// suggested counts the suggestions of a recipe in the project.
func (e frontendCreateEnv) suggested(recipe string) int {
	e.t.Helper()
	r := e.post("user", "/v2/recipes/suggestions", map[string]any{"recipe_id": recipe, "project_id": e.w.Project})
	wantStatus(e.t, "suggestions", r, http.StatusOK)
	list, _ := r.body["suggestions"].([]any)
	return len(list)
}

func (e frontendCreateEnv) changed(deployment string) []string {
	e.t.Helper()
	var out []string
	require.NoError(e.t, e.pool.QueryRow(e.t.Context(),
		`SELECT coalesce(recipe_changed_fields, '{}') FROM deployment_revisions WHERE deployment_id = $1`, deployment).Scan(&out))
	return out
}

// The list of a recipe makes the addresses of a deployment, twice too; the list of a request
// replaces it as a whole, and without a list the preset and the default apply.
func TestServerCreatesTheIngressFrontendsOfARecipe(t *testing.T) {
	t.Parallel()
	e := newFrontendCreateEnv(t)
	item := func(port int, group uuid.UUID) map[string]any {
		return map[string]any{"targetPort": port, "ingressGatewayGroupId": group}
	}
	using := func(name, recipe string) map[string]any {
		return map[string]any{"project_id": e.w.Project, "name": name, "recipe": map[string]any{"recipe_id": recipe}}
	}
	listed := e.recipeOfList("listed", "deployment", []any{item(9000, e.public)})
	require.Equal(t, 1, e.suggested(listed))
	for _, name := range []string{"first", "second"} {
		id := e.restCreated("/v2/deployments", using(name, listed))
		require.Equal(t, []string{"9000 public"}, e.frontends(id), name)
		require.NotContains(t, e.changed(id), "ingressFrontends")
	}

	requested := using("requested", listed)
	requested["ingress_frontends"] = []any{map[string]any{"target_port": 8000, "ingress_gateway_group_id": e.authenticated}}
	id := e.restCreated("/v2/deployments", requested)
	require.Equal(t, []string{"8000 authenticated"}, e.frontends(id))
	require.Contains(t, e.changed(id), "ingressFrontends")
	none := using("none", listed)
	none["ingress_frontends"] = []any{}
	require.Equal(t, []string{}, e.frontends(e.restCreated("/v2/deployments", none)))
	null := using("null", listed)
	null["ingress_frontends"] = nil
	require.Equal(t, []string{"9000 public"}, e.frontends(e.restCreated("/v2/deployments", null)))
	graphql := e.gqlCreated(createDeploymentMutation, "createDeployment", map[string]any{
		"projectId": e.w.Project, "name": "gql", "recipe": map[string]any{"recipeId": listed},
	})
	require.Equal(t, []string{"9000 public"}, e.frontends(graphql))

	// Without a port the item is on the first one; an empty list and no list.
	first := e.recipeOfList("first-port", "deployment", []any{map[string]any{"ingressGatewayGroupId": e.public}})
	require.Equal(t, []string{"- public"}, e.frontends(e.restCreated("/v2/deployments", using("first-port", first))))
	empty := e.recipeOfList("empty", "deployment", []any{})
	require.Equal(t, []string{}, e.frontends(e.restCreated("/v2/deployments", using("empty", empty))))
	unset := e.recipeOfList("unset", "deployment", nil)
	require.Equal(t, []string{"- authenticated"}, e.frontends(e.restCreated("/v2/deployments", using("unset", unset))))

	model := e.recipeOfList("model", "model_deployment", []any{item(8000, e.public)})
	require.Equal(t, 1, e.suggested(model))
	require.Equal(t, []string{"8000 public"}, e.frontends(e.restCreated("/v2/model-deployments", using("model", model))))
}

// What a suggestion leaves out a create refuses, and a list of the request takes the recipe.
func TestServerRefusesTheIngressFrontendsOfARecipeAsItSuggests(t *testing.T) {
	t.Parallel()
	e := newFrontendCreateEnv(t)
	item := func(port int, group uuid.UUID) map[string]any {
		return map[string]any{"targetPort": port, "ingressGatewayGroupId": group}
	}
	cases := map[string]string{
		"a-port-the-revision-lacks":    e.recipeOfList("lacks", "deployment", []any{item(7000, e.public)}),
		"a-group-not-allowed":          e.recipeOfList("closed", "deployment", []any{item(9000, e.closed)}),
		"a-group-that-was-deleted":     e.recipeOfList("deleted", "deployment", []any{item(9000, e.taken)}),
		"a-model-port-the-model-lacks": e.recipeOfList("model-lacks", "model_deployment", []any{item(7000, e.public)}),
	}
	_, err := e.pool.Exec(t.Context(), `DELETE FROM entity_ingress_gateway_group_relations WHERE ingress_gateway_group_id = $1`, e.taken)
	require.NoError(t, err)
	_, err = e.pool.Exec(t.Context(), `DELETE FROM ingress_gateway_groups WHERE id = $1`, e.taken)
	require.NoError(t, err)

	before := e.left()
	for name, recipe := range cases {
		path := "/v2/deployments"
		if name == "a-model-port-the-model-lacks" {
			path = "/v2/model-deployments"
		}
		body := map[string]any{"project_id": e.w.Project, "name": name, "recipe": map[string]any{"recipe_id": recipe}}
		require.Zero(t, e.suggested(recipe), name)
		wantStatus(t, name, e.post("user", path, body), http.StatusBadRequest)
	}
	require.Equal(t, before, e.left())
	listed := map[string]any{"project_id": e.w.Project, "name": "replaced", "recipe": map[string]any{"recipe_id": cases["a-group-that-was-deleted"]},
		"ingress_frontends": []any{map[string]any{"target_port": 8000, "ingress_gateway_group_id": e.public}}}
	require.Equal(t, []string{"8000 public"}, e.frontends(e.restCreated("/v2/deployments", listed)))

	for field, value := range map[string]any{"subdomain": "a", "port": 8443, "portEnforcement": "STRICT"} {
		bad := item(9000, e.public)
		bad[field] = value
		r := e.post("admin", "/v2/recipes", map[string]any{
			"name": "bad-" + field, "kind": "deployment", "scope": map[string]any{"project_id": e.w.Project},
			"common_settings": map[string]any{"ingressFrontends": []any{bad}}, "inputs": []any{},
			"configurations": []any{e.configuration("cpu", map[string]any{"type": "cpu"}, map[string]any{})},
		})
		wantStatus(t, field, r, http.StatusBadRequest)
	}
}

// A recipe with no list needs the default authenticated group, allowed to the project, for the
// frontend the create makes; a request with a list does not.
func TestServerSuggestsNoRecipeWithNoDefaultGroupToUse(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"the-project-unlinked": `DELETE FROM entity_ingress_gateway_group_relations WHERE ingress_gateway_group_id = $1`,
		"no-default-group":     `UPDATE ingress_gateway_groups SET is_default = false WHERE id = $1`,
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			e := newFrontendCreateEnv(t)
			unset := e.recipeOfList("unset", "deployment", nil)
			require.Equal(t, 1, e.suggested(unset))
			_, err := e.pool.Exec(t.Context(), change, e.authenticated)
			require.NoError(t, err)

			require.Zero(t, e.suggested(unset))
			body := map[string]any{"project_id": e.w.Project, "name": name, "recipe": map[string]any{"recipe_id": unset}}
			wantStatus(t, name, e.post("user", "/v2/deployments", body), http.StatusBadRequest)
			body["ingress_frontends"] = []any{}
			require.Equal(t, []string{}, e.frontends(e.restCreated("/v2/deployments", body)))
		})
	}
}
