package main

import (
	"fmt"
	"strings"
	"time"
)

// The artifact storages, registries, artifacts and revisions of v1. The values and their ranges are
// from 26.10.3: src/ai/backend/manager/data/artifact/types.py (ArtifactType, ArtifactStatus,
// ArtifactRemoteStatus, ArtifactAvailability), common/data/artifact/types.py (ArtifactRegistryType),
// models/{artifact,artifact_revision,artifact_registries,huggingface_registry,reservoir_registry,
// object_storage,vfs_storage,storage_namespace,association_artifacts_storages}/row.py and the create
// requests of common/dto/manager/v2/{object_storage,huggingface_registry,reservoir_registry}.
// The graph node of a registry is keyed by the id of its row of its kind
// (models/virtual_entity/fixture.py), and every node owns and governs itself (alembic
// dafe06a6c763). 0025 to 0027 and 0031 convert them. The keys are made-up.
func artifactArea() area {
	rows := []row{
		artifactObjectStorage{1, "s3-main", "AKIAEXAMPLEOBJ", "test-object-secret", "ap-northeast-2"}.row(),
		// The same pair of keys as s3-main.
		artifactObjectStorage{2, "s3-copy", "AKIAEXAMPLEOBJ", "test-object-secret", ""}.row(),
		artifactObjectStorage{3, "s3-anonymous", "", "", ""}.row(),
		{
			name: "vfs storage", table: "vfs_storages",
			values: values{"id": artifactStorageID(4), "name": "vfs-local", "host": "proxy1", "base_path": "/mnt/artifacts"},
			want: []want{{table: "artifact_storages", key: values{"id": artifactStorageID(4)}, values: values{
				"name": "vfs-local", "type": "vfs_storage", "settings": values{"base_path": "/mnt/artifacts"},
				"storage_proxy_name": "proxy1", "credential_id": nil,
			}}},
		},
		artifactNamespaceRow(1, artifactStorageID(1), "models"),
		artifactNamespaceRow(2, artifactStorageID(4), "packages/python"),
	}
	// 0025 makes a node of the new type.
	for n, before := range []string{"object_storage", "object_storage", "object_storage", "vfs_storage"} {
		id := artifactStorageID(n + 1)
		after := values{"entity_type": "artifact_storage", "entity_id": id}
		rows = append(rows, artifactMovedRows(fmt.Sprintf("storage %d", n+1), before, id, after)...)
	}
	for n := 1; n <= 2; n++ {
		rows = append(rows, entityRows(fmt.Sprintf("namespace %d", n), "storage_namespace", artifactNamespaceID(n))...)
	}
	rows = append(rows, artifactRegistries()...)

	artifacts := []artifact{
		// Every type, with no revision, one and several.
		{n: 1, registry: 1, kind: "MODEL", name: "example-org/model"},
		{n: 2, registry: 2, kind: "PACKAGE", name: "package", deleted: true},
		{n: 3, registry: 3, kind: "IMAGE", name: "image"},
		{n: 4, registry: 4, kind: "MODEL", name: "no-revision"},
	}
	for _, a := range artifacts {
		rows = append(rows, a.row())
		rows = append(rows, entityRows("artifact "+a.name, "artifact", artifactID(a.n))...)
	}
	// Every status, and every remote status of a Reservoir revision.
	revisions := []artifactRevision{
		{n: 1, artifact: 1, status: "SCANNED", state: "scanned"},
		{n: 2, artifact: 1, status: "PULLING", state: "failed"},
		{n: 3, artifact: 1, status: "PULLED", state: "failed"},
		{n: 4, artifact: 1, status: "VERIFYING", state: "failed"},
		{n: 5, artifact: 1, status: "NEEDS_APPROVAL", state: "needs_approval", namespace: 1},
		{n: 6, artifact: 1, status: "AVAILABLE", state: "available", namespace: 1},
		{n: 7, artifact: 1, status: "FAILED", state: "failed"},
		{n: 8, artifact: 1, status: "REJECTED", state: "rejected"},
		{n: 9, artifact: 3, status: "AVAILABLE", state: "available", remote: "AVAILABLE", namespace: 2},
		{n: 10, artifact: 3, status: "SCANNED", state: "scanned", remote: "SCANNED"},
		{n: 11, artifact: 3, status: "FAILED", state: "failed", remote: "FAILED"},
		{n: 12, artifact: 2, status: "SCANNED", state: "scanned"},
	}
	for _, r := range revisions {
		rows = append(rows, r.rows(artifacts)...)
	}
	return area{name: "artifacts", rows: rows}
}

func artifactStorageID(n int) string      { return registryFixedID(8, n) }
func artifactNamespaceID(n int) string    { return registryFixedID(9, n) }
func artifactKindRegistryID(n int) string { return registryFixedID(10, n) }
func artifactRegistryID(n int) string     { return registryFixedID(11, n) }
func artifactID(n int) string             { return registryFixedID(12, n) }
func artifactRevisionID(n int) string     { return registryFixedID(13, n) }

type artifactObjectStorage struct {
	n                            int
	name, access, secret, region string
}

func (o artifactObjectStorage) row() row {
	n, name, access, secret, region := o.n, o.name, o.access, o.secret, o.region
	settings := values{"endpoint": "https://s3.example.com"}
	var v1Region any
	if region != "" {
		settings["region"], v1Region = region, region
	}
	after := values{"name": name, "type": "object_storage", "settings": settings, "storage_proxy_name": "proxy1", "credential_id": nil}
	wants := []want{{table: "artifact_storages", key: values{"id": artifactStorageID(n)}, values: after}}
	if access != "" {
		// s3-main is the first of the storages of the pair, so it names the credential.
		cred := values{"name": "s3-main / " + access}
		after["credential_id"] = ref{table: "credentials", column: "id", key: cred}
		wants = append(wants, want{table: "credentials", key: cred, values: values{
			"type": "aws_key", "settings": values{"access_key_id": access}, "secret": `{"secret_access_key": "` + secret + `"}`,
		}})
	}
	return row{
		name: name, table: "object_storages", secrets: []string{"secret"},
		values: values{
			"id": artifactStorageID(n), "name": name, "host": "proxy1", "access_key": access, "secret_key": secret,
			"endpoint": "https://s3.example.com", "region": v1Region,
		},
		want: wants,
	}
}

func artifactNamespaceRow(n int, storage, namespace string) row {
	return row{
		name: "namespace " + namespace, table: "storage_namespace",
		values: values{"id": artifactNamespaceID(n), "storage_id": storage, "namespace": namespace},
		want: []want{{table: "storage_namespaces", key: values{"id": artifactNamespaceID(n)}, values: values{
			"artifact_storage_id": storage, "namespace": namespace,
		}}},
	}
}

type artifactRegistry struct {
	n          int
	name, kind string
	token      string
	access     string
	secret     string
	// login is the credential it becomes, none when nil.
	login values
}

// artifactRegistries is a registry of each type with its keys and without.
func artifactRegistries() []row {
	registries := []artifactRegistry{
		{n: 1, name: "hf-token", kind: "huggingface", token: "test-hf-token", login: values{
			"type": "token", "settings": values{}, "secret": `{"token": "test-hf-token"}`,
		}},
		{n: 2, name: "hf-anonymous", kind: "huggingface"},
		{n: 3, name: "reservoir-keys", kind: "reservoir", access: "AKIAEXAMPLERSV", secret: "test-reservoir-secret", login: values{
			"type": "keypair", "settings": values{"access_key": "AKIAEXAMPLERSV"}, "secret": `{"secret_key": "test-reservoir-secret"}`,
		}},
		// Only one of the two keys makes no credential.
		{n: 4, name: "reservoir-one-key", kind: "reservoir", access: "AKIAEXAMPLEONE"},
	}
	var rows []row
	for _, r := range registries {
		rows = append(rows, r.rows()...)
	}
	return rows
}

func (r artifactRegistry) rows() []row {
	url := "https://" + r.name + ".example.com"
	settings := values{}
	kindRow := row{name: r.name + " " + r.kind, table: r.kind + "_registries"}
	if r.kind == "huggingface" {
		var token any
		if r.token != "" {
			token = r.token
		}
		kindRow.values = values{"id": artifactKindRegistryID(r.n), "url": url, "token": token}
	} else {
		settings["api_version"] = "v1"
		kindRow.values = values{"id": artifactKindRegistryID(r.n), "endpoint": url, "access_key": r.access, "secret_key": r.secret, "api_version": "v1"}
	}
	id := artifactRegistryID(r.n)
	after := values{"name": r.name, "type": r.kind, "url": url, "settings": settings, "credential_id": nil}
	wants := []want{{table: "artifact_registries", key: values{"id": id}, values: after}}
	if r.login != nil {
		cred := values{"name": r.name}
		after["credential_id"] = ref{table: "credentials", column: "id", key: cred}
		wants = append(wants, want{table: "credentials", key: cred, values: r.login})
	}
	kindRow.want = wants
	kindRow.secrets = []string{"secret"}
	rows := []row{
		kindRow,
		{
			name: r.name, table: "artifact_registries",
			values: values{"id": id, "name": r.name, "registry_id": artifactKindRegistryID(r.n), "type": r.kind},
			want:   []want{{table: "artifact_registries", key: values{"name": r.name}, values: values{"id": id}}},
		},
	}
	// 0027 keys the node by the id of the artifact registry.
	after = values{"entity_type": "artifact_registry", "entity_id": id}
	return append(rows, artifactMovedRows(r.name, "artifact_registry", artifactKindRegistryID(r.n), after)...)
}

// artifactMovedRows is the graph node of an entity, which a migration replaces with the node after
// names, moving its edges.
func artifactMovedRows(label, entityType, entityID string, after values) []row {
	node := ref{table: "virtual_entities", column: "id", key: after}
	rows := entityRows(label, entityType, entityID)
	rows[0].want = []want{
		{table: "virtual_entities", key: values{"id": nodeID(entityID)}, gone: "a migration moves the node and its edges to a new one"},
		{table: "virtual_entities", key: after},
	}
	rows[1].want = []want{{table: "entity_memberships", key: values{"virtual_entity_id": node, "member_entity_id": node}, values: values{"capped": false}}}
	rows[2].want = []want{{table: "scope_bindings", key: values{"virtual_entity_id": node, "scope_entity_id": node}}}
	return rows
}

type artifact struct {
	n, registry int
	kind, name  string
	deleted     bool
}

func (a artifact) reservoir() bool { return a.registry > 2 }

func (a artifact) row() row {
	registryType := "huggingface"
	// The source of a Reservoir artifact is the registry of the remote. A Hugging Face artifact
	// has none after the migrations.
	source, sourceType := artifactKindRegistryID(a.registry), "huggingface"
	var afterSource, afterSourceType any
	if a.reservoir() {
		registryType = "reservoir"
		source = artifactKindRegistryID(1)
		afterSource, afterSourceType = source, sourceType
	}
	availability, state := "ALIVE", "ready"
	if a.deleted {
		availability, state = "DELETED", "deleted"
	}
	description := strings.Repeat("d", 4000)
	id := artifactID(a.n)
	after := values{
		"name": a.name, "type": strings.ToLower(a.kind), "state": state, "registry_id": artifactRegistryID(a.registry),
		"source_registry_id": afterSource, "source_registry_type": afterSourceType, "readonly": true,
		"description": description, "extra": values{"tags": []any{"x"}}, "created_at": ago(72 * time.Hour),
		"scanned_at": ago(72 * time.Hour), "updated_at": ago(24 * time.Hour),
	}
	if !a.deleted {
		after["deleted_at"] = nil
	}
	return row{
		name: "artifact " + a.name, table: "artifacts",
		values: values{
			"id": id, "type": a.kind, "name": a.name, "registry_id": artifactKindRegistryID(a.registry), "registry_type": registryType,
			"source_registry_id": source, "source_registry_type": sourceType, "description": description, "readonly": true,
			"extra": values{"tags": []any{"x"}}, "availability": availability,
			"scanned_at": ago(72 * time.Hour), "updated_at": ago(24 * time.Hour),
		},
		want: []want{{table: "artifacts", key: values{"id": id}, values: after}},
	}
}

type artifactRevision struct {
	n, artifact int
	status      string
	remote      string
	state       string
	// namespace is the storage namespace that holds the revision, or 0.
	namespace int
}

func (r artifactRevision) rows(artifacts []artifact) []row {
	a := artifacts[r.artifact-1]
	id := artifactRevisionID(r.n)
	version := fmt.Sprintf("v%d", r.n)
	var remote, afterRemote, remoteID, namespace any
	if r.remote != "" {
		remote, afterRemote = r.remote, strings.ToLower(r.remote)
	}
	if a.reservoir() {
		remoteID = id
	}
	if r.namespace != 0 {
		namespace = artifactNamespaceID(r.namespace)
	}
	verification := values{"verifiers": values{}}
	rows := []row{{
		name: "revision " + version, table: "artifact_revisions",
		values: values{
			"id": id, "artifact_id": artifactID(r.artifact), "version": version, "readme": "# readme", "size": int64(1 << 40),
			"digest": "sha256:test", "status": r.status, "remote_status": remote, "verification_result": verification,
			"created_at": ago(96 * time.Hour), "updated_at": ago(95 * time.Hour),
		},
		want: []want{{table: "artifact_revisions", key: values{"id": id}, values: values{
			"version": version, "readme": "# readme", "size_bytes": int64(1 << 40), "digest": "sha256:test",
			"state": r.state, "desired_state": nil, "remote_state": afterRemote, "remote_revision_id": remoteID,
			"storage_namespace_id": namespace, "verification_result": verification,
			"source_created_at": ago(96 * time.Hour), "source_updated_at": ago(95 * time.Hour), "created_at": ago(72 * time.Hour),
		}}},
	}}
	if r.namespace == 0 {
		return rows
	}
	storageType := "object_storage"
	if r.namespace == 2 {
		storageType = "vfs_storage"
	}
	return append(rows, row{
		name: "storage of " + version, table: "association_artifacts_storages",
		values: values{"artifact_revision_id": id, "storage_namespace_id": artifactNamespaceID(r.namespace), "storage_type": storageType},
		want:   []want{{table: "artifact_revisions", key: values{"id": id}, values: values{"storage_namespace_id": artifactNamespaceID(r.namespace)}}},
	})
}
