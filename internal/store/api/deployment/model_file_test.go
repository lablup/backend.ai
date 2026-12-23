package deploymentstore_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

func (e *env) readsFiles(t *testing.T, reads bool) {
	t.Helper()
	e.exec(t, `UPDATE runtime_variants SET reads_vfolder_config_files = $2 WHERE id = $1`, e.variant, reads)
}

func TestCreateModelTakesTheFileUnderTheRequest(t *testing.T) {
	e := newEnv(t)
	in := e.modelInput(t)
	e.readsFiles(t, true)
	in.Revision.ModelDefinition = []byte(`{"models":[{"service":{"start_command":"from-request"}}]}`)
	file := deployment.ModelFile{Asked: true, Definition: json.RawMessage(`{"models":[{"service":{"port":8123,"start_command":"from-file",
		"health_check":{"enable":true,"path":"/from-file"}}}]}`)}
	got, err := e.store.CreateModel(e.admin, in, file)
	if err != nil {
		t.Fatal(err)
	}
	d, err := e.store.Get(e.admin, entity.NewID[entity.DeploymentKind](got.ID.UUID()))
	if err != nil {
		t.Fatal(err)
	}
	rev, err := e.store.GetRevision(e.admin, entity.NewFieldID[deployment.RevisionKind](*d.TargetRevisionID))
	if err != nil {
		t.Fatal(err)
	}
	ports := []deployment.Port{{Port: 8123, Protocol: deployment.PortPreopen}, {Port: 9100, Protocol: deployment.PortPreopen}}
	if !slices.Equal(rev.Ports, ports) || rev.HealthCheck == nil || rev.HealthCheck.Path != "/from-file" ||
		rev.StartupCommand == nil || !strings.Contains(*rev.StartupCommand, "from-request") {
		t.Fatalf("revision = %v %+v %v", rev.Ports, rev.HealthCheck, rev.StartupCommand)
	}
	page, err := e.store.SearchModelRevisions(e.admin, got.ID, query.Page{}, query.Skip{})
	if err != nil || len(page.Items) != 1 || strings.Contains(string(page.Items[0].ModelDefinitionOverride), "from-file") {
		t.Fatalf("the model revision keeps no file: %+v, %v", page, err)
	}
}

func TestCreateModelAnswersTheFileOfTheVariantThatReadsIt(t *testing.T) {
	e := newEnv(t)
	in := e.modelInput(t)
	e.readsFiles(t, true)
	refused := errcode.NewEntity(deployment.Type(), errcode.Create, errcode.Unavailable)
	for name, c := range map[string]struct {
		file deployment.ModelFile
		kind errcode.Kind
	}{
		"a file that was not read": {deployment.ModelFile{}, errcode.Conflict},
		"a file that cannot be":    {deployment.ModelFile{Asked: true, Err: refused}, errcode.Unavailable},
	} {
		_, err := e.store.CreateModel(e.admin, in, c.file)
		wantKind(t, err, c.kind)
		for _, table := range []string{"deployments", "model_deployments", "model_revisions", "deployment_revisions"} {
			if n := e.count(t, `SELECT count(*) FROM `+table); n != 0 {
				t.Errorf("%s: %s has %d rows", name, table, n)
			}
		}
	}
	// A variant that does not read the file takes none.
	e.readsFiles(t, false)
	if _, err := e.store.CreateModel(e.admin, in, deployment.ModelFile{Err: refused}); err != nil {
		t.Fatal(err)
	}
}

func TestModelFileRequestNeedsThePermissionOfTheCreate(t *testing.T) {
	e := newEnv(t)
	in := e.modelInput(t)
	e.readsFiles(t, true)
	path := "conf/m.yaml"
	in.Revision.ModelMount.DefinitionPath = &path

	got, err := e.store.ModelFileRequest(e.admin, in)
	if err != nil || !got.Needed || got.Folder.VFolderID != in.Revision.ModelMount.VFolderID || got.Folder.DefinitionPath != path || got.Folder.VolumeName != "" {
		t.Fatalf("an unmanaged folder is on no volume: %+v, %v", got, err)
	}
	group := e.scan(t, `INSERT INTO storage_groups (name) VALUES ('g-'||$1::text) RETURNING id`, suffix())
	volume := e.scan(t, `INSERT INTO storage_volumes (name, storage_group_id) VALUES ('vol-'||$1::text, $2) RETURNING id`, suffix(), group)
	e.exec(t, `UPDATE vfolders SET unmanaged_path = NULL, storage_volume_id = $2, relative_path = 'a/b' WHERE id = $1`, in.Revision.ModelMount.VFolderID, volume)
	got, err = e.store.ModelFileRequest(e.admin, in)
	if err != nil || got.Folder.VolumeName == "" || got.Folder.QuotaScopeID != "user:x" || got.Folder.RelativePath != "a/b" {
		t.Fatalf("request = %+v, %v", got, err)
	}
	e.provisionIn(t, in.Revision.ImageID.Runtime(), in.ProjectID.Runtime())
	e.provisionIn(t, in.Revision.ModelMount.VFolderID.Runtime(), in.ProjectID.Runtime())
	for _, grants := range []map[entity.Type]rbac.Permission{
		{modeldeployment.Kind{}.Type(): rbac.PermissionCreate, entity.ImageKind{}.Type(): rbac.PermissionRead},
		{modeldeployment.Kind{}.Type(): rbac.PermissionRead, entity.ImageKind{}.Type(): rbac.PermissionRead, entity.VFolderKind{}.Type(): rbac.PermissionRead},
	} {
		_, err := e.store.ModelFileRequest(e.grantedUser(t, grants), in)
		wantKind(t, err, errcode.Forbidden)
	}
	e.readsFiles(t, false)
	if got, err := e.store.ModelFileRequest(e.admin, in); err != nil || got.Needed {
		t.Fatalf("request = %+v, %v", got, err)
	}
}
