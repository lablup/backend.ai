package resolver_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/resourcegroupapi/resourcegroupapitest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
)

func notNull(t *testing.T, r response, field string) {
	t.Helper()
	if len(r.Errors) != 0 {
		t.Fatalf("errors = %+v", r.Errors)
	}
	if v := string(r.Data[field]); v == "" || v == "null" {
		t.Fatalf("%s is %q", field, v)
	}
}

func TestLinkConvertsThePairAndNamesTheNode(t *testing.T) {
	f := resourcegroupapitest.New()
	domain, group := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	r := postResourceGroup(t, f, `mutation { linkDomainResourceGroup(input: {domainId: "`+domain.String()+`", resourceGroupId: "`+group.String()+`"}) { id domainId resourceGroupId } }`)
	notNull(t, r, "linkDomainResourceGroup")
	var got struct {
		ID              string `json:"id"`
		DomainID        string `json:"domainId"`
		ResourceGroupID string `json:"resourceGroupId"`
	}
	if err := json.Unmarshal(r.Data["linkDomainResourceGroup"], &got); err != nil {
		t.Fatal(err)
	}
	if got.DomainID != domain.String() || got.ResourceGroupID != group.String() {
		t.Errorf("got = %+v", got)
	}
	if got.ID != compat.EncodePairID("DomainResourceGroup", domain, group) {
		t.Errorf("id = %q", got.ID)
	}
	if len(f.Domains.Linked) != 1 || f.Domains.Linked[0].ScopeID.UUID() != domain {
		t.Errorf("linked = %+v", f.Domains.Linked)
	}
}

func TestLinkAnswersTheErrorOfTheStore(t *testing.T) {
	f := resourcegroupapitest.New()
	f.Users.Err = errcode.NewEntity(resourcegroup.Type(), errcode.Create, errcode.Conflict)
	r := postResourceGroup(t, f, `mutation { linkUserResourceGroup(input: {userId: "`+uuid.Must(uuid.NewV7()).String()+`", resourceGroupId: "`+uuid.Must(uuid.NewV7()).String()+`"}) { id } }`)
	if len(r.Errors) != 1 || r.Errors[0].Extensions["code"] != "resource-group_create_conflict" {
		t.Errorf("errors = %+v", r.Errors)
	}
}

func TestPartialBulkUnlinkAnswersFailedPairs(t *testing.T) {
	f := resourcegroupapitest.New()
	good := resourcegroup.Relation[entity.ProjectKind]{ScopeID: entity.NewID[entity.ProjectKind](uuid.Must(uuid.NewV7())), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](uuid.Must(uuid.NewV7()))}
	bad := resourcegroup.Relation[entity.ProjectKind]{ScopeID: entity.NewID[entity.ProjectKind](uuid.Must(uuid.NewV7())), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](uuid.Must(uuid.NewV7()))}
	f.Projects.Failing = map[resourcegroup.Relation[entity.ProjectKind]]error{bad: errcode.NewEntity(resourcegroup.Type(), errcode.Purge, errcode.NotFound).WithMsg("not related")}
	item := func(r resourcegroup.Relation[entity.ProjectKind]) string {
		return `{projectId: "` + r.ScopeID.String() + `", resourceGroupId: "` + r.ResourceGroupID.String() + `"}`
	}
	r := postResourceGroup(t, f, `mutation { partialBulkUnlinkProjectResourceGroup(input: {items: [`+item(good)+`, `+item(bad)+`]}) { successes { purgedId } failed { projectId message } } }`)
	notNull(t, r, "partialBulkUnlinkProjectResourceGroup")
	var got struct {
		Successes []struct{ PurgedID string } `json:"successes"`
		Failed    []struct {
			ProjectID string `json:"projectId"`
			Message   string `json:"message"`
		} `json:"failed"`
	}
	if err := json.Unmarshal(r.Data["partialBulkUnlinkProjectResourceGroup"], &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Successes) != 1 || len(got.Failed) != 1 || got.Failed[0].ProjectID != bad.ScopeID.String() || got.Failed[0].Message != "not related" {
		t.Errorf("got = %+v", got)
	}
}

func TestAdminRelationSearchConvertsTheFilter(t *testing.T) {
	f := resourcegroupapitest.New()
	group := uuid.Must(uuid.NewV7())
	f.Users.Items = []resourcegroup.Relation[entity.UserKind]{{ScopeID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](group)}}
	r := postResourceGroup(t, f, `{ adminUserResourceGroups(filter: {resourceGroupId: {equals: "`+group.String()+`"}}, limit: 4) { totalCount items { resourceGroupId } } }`)
	notNull(t, r, "adminUserResourceGroups")
	in := f.Users.Searched
	if in.Filter.ResourceGroupID == nil || *in.Filter.ResourceGroupID.Equals != group || *in.Page.Limit != 4 {
		t.Errorf("input = %+v", in)
	}
}

func TestScopedResourceGroupsConvertsTheScopes(t *testing.T) {
	f := resourcegroupapitest.New()
	domain, project := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	r := postResourceGroup(t, f, `{ scopedResourceGroups(scope: {domainIds: ["`+domain.String()+`"], projectIds: ["`+project.String()+`"]}, filter: {name: {equals: "gpu"}}, limit: 3) { totalCount items { name } } }`)
	notNull(t, r, "scopedResourceGroups")
	if len(f.Scoped) != 2 || f.Scoped[0].Runtime().UUID != domain || f.Scoped[1].Runtime().UUID != project {
		t.Errorf("scopes = %+v", f.Scoped)
	}
	if f.ScopedIn.Filter.Name == nil || *f.ScopedIn.Page.Limit != 3 {
		t.Errorf("input = %+v", f.ScopedIn)
	}
}

func TestScopedResourceGroupsConvertsTheRelationFilters(t *testing.T) {
	f := resourcegroupapitest.New()
	r := postResourceGroup(t, f, `{ scopedResourceGroups(scope: {domainIds: ["`+uuid.Must(uuid.NewV7()).String()+`"]}, filter: {domains: {exists: true}, sessions: {some: {name: {equals: "s1"}}}, deployments: {none: {name: {equals: "d1"}, managedBy: {equals: MODEL_DEPLOYMENT}}}}) { totalCount } }`)
	notNull(t, r, "scopedResourceGroups")
	fl := f.ScopedIn.Filter
	if fl.Domains == nil || fl.Domains.Exists == nil || !*fl.Domains.Exists {
		t.Errorf("domains = %+v", fl.Domains)
	}
	if fl.Sessions == nil || fl.Sessions.Some == nil || fl.Sessions.Some.Name == nil {
		t.Errorf("sessions = %+v", fl.Sessions)
	}
	if fl.Deployments == nil || fl.Deployments.None == nil || fl.Deployments.None.Name == nil ||
		fl.Deployments.None.ManagedBy == nil || fl.Deployments.None.ManagedBy.Equals == nil || *fl.Deployments.None.ManagedBy.Equals != "model_deployment" {
		t.Errorf("deployments = %+v", fl.Deployments)
	}
}

func TestReplaceAssignmentsConvertsTheItems(t *testing.T) {
	f := resourcegroupapitest.New()
	user, group, policy := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	r := postResourceGroup(t, f, `mutation { replaceUserResourceGroupAssignments(userId: "`+user.String()+`", input: {items: [{resourceGroupId: "`+group.String()+`", resourcePolicyId: "`+policy.String()+`"}]}) { userId resourceGroupId resourcePolicyId sessionProfileId } }`)
	notNull(t, r, "replaceUserResourceGroupAssignments")
	var got []struct {
		UserID           string  `json:"userId"`
		ResourcePolicyID string  `json:"resourcePolicyId"`
		SessionProfileID *string `json:"sessionProfileId"`
	}
	if err := json.Unmarshal(r.Data["replaceUserResourceGroupAssignments"], &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].UserID != user.String() || got[0].ResourcePolicyID != policy.String() || got[0].SessionProfileID != nil {
		t.Errorf("got = %+v", got)
	}
	if in := f.UserAssignments.Replaced; in.ScopeID.UUID() != user || len(in.Items) != 1 {
		t.Errorf("input = %+v", in)
	}
}

func TestReplaceAssignmentsAnswersTheDeniedError(t *testing.T) {
	f := resourcegroupapitest.New()
	f.DomainAssignments.Err = errcode.NewEntity(resourcegroup.Type(), errcode.Update, errcode.Forbidden)
	r := postResourceGroup(t, f, `mutation { replaceDomainResourceGroupAssignments(domainId: "`+uuid.Must(uuid.NewV7()).String()+`", input: {items: []}) { domainId } }`)
	if len(r.Errors) != 1 || r.Errors[0].Extensions["code"] != "resource-group_update_forbidden" {
		t.Errorf("errors = %+v", r.Errors)
	}
}

func TestResourceGroupRelationFieldsReadTheListUnderTheGroup(t *testing.T) {
	f := resourcegroupapitest.New()
	f.Domains.Items = []resourcegroup.Relation[entity.DomainKind]{{ScopeID: entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7())), ResourceGroupID: f.RG.ID}}
	f.Volumes.Items = []resourcegroup.StorageVolumeRelation{{StorageVolumePair: resourcegroup.StorageVolumePair{ResourceGroupID: f.RG.ID, StorageVolumeID: entity.NewID[entity.StorageVolumeKind](uuid.Must(uuid.NewV7()))}, Enabled: true}}
	r := postResourceGroup(t, f, `{ resourceGroup(id: "`+f.RG.ID.String()+`") { domains(limit: 2) { totalCount items { domainId } } storageVolumes { items { enabled isDefault } } } }`)
	notNull(t, r, "resourceGroup")
	if len(f.Domains.Listed.ResourceGroups) != 1 || f.Domains.Listed.ResourceGroups[0] != f.RG.ID || *f.Domains.Listed.Page.Limit != 2 {
		t.Errorf("listed = %+v", f.Domains.Listed)
	}
	if len(f.Volumes.Listed.ResourceGroups) != 1 {
		t.Errorf("listed volumes = %+v", f.Volumes.Listed)
	}
}

func TestResourceGroupRelationFieldsOfOneArgumentSetShareARead(t *testing.T) {
	f := resourcegroupapitest.New()
	r := postResourceGroupWithin(t, f, 100*time.Millisecond, `{ a: resourceGroup(id: "`+f.RG.ID.String()+`") { domains { totalCount } } b: resourceGroup(id: "`+f.RG.ID.String()+`") { domains { totalCount } } }`)
	if len(r.Errors) != 0 {
		t.Fatalf("errors = %+v", r.Errors)
	}
	if f.Domains.ListCalls != 1 {
		t.Errorf("List calls = %d, want 1", f.Domains.ListCalls)
	}
}

func TestStorageVolumeMutations(t *testing.T) {
	f := resourcegroupapitest.New()
	group, volume := uuid.Must(uuid.NewV7()).String(), uuid.Must(uuid.NewV7()).String()
	pair := `resourceGroupId: "` + group + `", storageVolumeId: "` + volume + `"`
	for field, q := range map[string]string{
		"linkResourceGroupStorageVolume":    `mutation { linkResourceGroupStorageVolume(input: {` + pair + `, isDefault: true}) { enabled isDefault } }`,
		"updateResourceGroupStorageVolume":  `mutation { updateResourceGroupStorageVolume(input: {` + pair + `, isDefault: true}) { isDefault } }`,
		"enableResourceGroupStorageVolume":  `mutation { enableResourceGroupStorageVolume(input: {` + pair + `}) { enabled } }`,
		"disableResourceGroupStorageVolume": `mutation { disableResourceGroupStorageVolume(input: {` + pair + `}) { enabled } }`,
		"unlinkResourceGroupStorageVolume":  `mutation { unlinkResourceGroupStorageVolume(input: {` + pair + `}) { purgedId } }`,
	} {
		notNull(t, postResourceGroup(t, f, q), field)
	}
	if f.Volumes.Linked.IsDefault == nil || !*f.Volumes.Linked.IsDefault || f.Volumes.Updated.IsDefault == nil {
		t.Errorf("linked = %+v, updated = %+v", f.Volumes.Linked, f.Volumes.Updated)
	}
}

func TestRelationNodesResolveByPairID(t *testing.T) {
	f := resourcegroupapitest.New()
	domain, group := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	id := compat.EncodePairID("DomainResourceGroup", domain, group)
	r := postResourceGroup(t, f, `{ node(id: "`+id+`") { id ... on DomainResourceGroup { domainId resourceGroupId } } }`)
	if len(r.Errors) != 0 {
		t.Fatalf("errors = %+v", r.Errors)
	}
	var got struct {
		ID       string `json:"id"`
		DomainID string `json:"domainId"`
	}
	if err := json.Unmarshal(r.Data["node"], &got); err != nil {
		t.Fatal(err)
	}
	if got.ID != id || got.DomainID != domain.String() {
		t.Errorf("node = %+v", got)
	}
}

func TestAdminResourceGroupsConvertsTheRelationFilters(t *testing.T) {
	f := resourcegroupapitest.New()
	project := uuid.Must(uuid.NewV7())
	r := postResourceGroup(t, f, `{ adminResourceGroups(filter: {
		projects: {some: {projectId: {equals: "`+project.String()+`"}}},
		sessions: {every: {state: {equals: RUNNING}}},
		deployments: {none: {state: {in: [READY, PENDING]}}}
	}) { totalCount } }`)
	notNull(t, r, "adminResourceGroups")
	fl := f.Searched.Filter
	if fl.Projects == nil || fl.Projects.Some == nil || fl.Projects.Some.ScopeID == nil || *fl.Projects.Some.ScopeID.Equals != project {
		t.Errorf("projects = %+v", fl.Projects)
	}
	if fl.Sessions == nil || fl.Sessions.Every == nil || fl.Sessions.Every.State == nil || *fl.Sessions.Every.State.Equals != "running" {
		t.Errorf("sessions = %+v, want the state running", fl.Sessions)
	}
	if fl.Deployments == nil || fl.Deployments.None == nil || fl.Deployments.None.State == nil ||
		len(fl.Deployments.None.State.In) != 2 || fl.Deployments.None.State.In[0] != "ready" {
		t.Errorf("deployments = %+v, want the states ready and pending", fl.Deployments)
	}
}
