package main

import (
	"crypto/sha256"
	"fmt"
)

// The container registries of v1 and their project and domain links. The values and their ranges
// are from 26.10.3: src/ai/backend/common/container_registry.py (ContainerRegistryType, the create
// request), src/ai/backend/manager/models/container_registry/row.py (columns, lengths),
// src/ai/backend/manager/container_registry/*.py (the extra keys each type reads). The graph rows
// are the ones of graph.go and of the alembic revisions dafe06a6c763 and a4160b12bb53 (a project
// and a domain govern a linked registry under READ). Left out are the edges from the global and the
// public scope to the registries, images, artifacts, artifact storages and namespaces.
// 0029 splits the registries, 0106 links the global ones to public.
// The logins are made-up values.
func registryArea() area {
	rows := []row{
		domainRow("registry-domain", values{"id": registryDomainID}, values{"state": "ready"}),
		registryProjectRow("registry-linked", registryLinkedProjectID, values{"registry": registryHarborHost, "project": "library"}),
		registryProjectRow("registry-other", registryOtherProjectID, nil),
		{
			name: "registry reader", table: "users",
			values: values{
				"uuid": registryReaderID, "username": "registry-reader", "email": "registry-reader@example.com",
				"status": "active", "domain_name": "registry-domain", "domain_id": registryDomainID,
				"role": "user", "resource_policy": "default", "sudo_session_enabled": false,
			},
			want: []want{{table: "users", key: values{"id": registryReaderID}, values: values{"state": "ready"}}},
		},
	}
	rows = append(rows, entityRows("registry domain", "domain", registryDomainID, globalID)...)
	rows = append(rows, entityRows("linked project", "project", registryLinkedProjectID, registryDomainID, globalID)...)
	rows = append(rows, entityRows("other project", "project", registryOtherProjectID, registryDomainID, globalID)...)
	rows = append(rows, entityRows("registry reader", "user", registryReaderID, registryDomainID, globalID)...)
	rows = append(rows, entityRows("reader role", "role", registryReaderRoleID, registryOtherProjectID)...)
	for _, r := range containerRegistries() {
		rows = append(rows, r.rows()...)
	}
	rows = append(rows,
		registryProjectLink("linked library", registryLinkedProjectID, 1, true),
		registryProjectLink("linked legacy", registryLinkedProjectID, 3, false),
		registryProjectLink("other team", registryOtherProjectID, 2, false),
		row{
			name: "domain link", table: "domain_container_registry_relations",
			values: values{"domain_id": registryDomainID, "container_registry_id": registryID(1)},
			want: []want{{
				table: "domain_container_registry_relations",
				key:   values{"domain_id": registryDomainID, "namespace_id": registryID(1)},
			}},
		},
	)
	rows = append(rows, registryReadEdges("project link 1", 1, registryLinkedProjectID, registryFixedID(3, 1))...)
	rows = append(rows, registryReadEdges("project link 2", 2, registryOtherProjectID, registryFixedID(3, 2))...)
	rows = append(rows, registryReadEdges("project link 3", 3, registryLinkedProjectID, registryFixedID(3, 3))...)
	rows = append(rows, registryReadEdges("domain link", 1, registryDomainID, registryFixedID(3, 20))...)
	return area{name: "registries", rows: append(rows, registryReaderRole()...)}
}

const (
	registryDomainID        = "33490000-0000-4000-8000-000000000001"
	registryLinkedProjectID = "33490000-0000-4000-8000-000000000002"
	registryOtherProjectID  = "33490000-0000-4000-8000-000000000003"
	registryReaderID        = "33490000-0000-4000-8000-000000000004"
	registryReaderRoleID    = "33490000-0000-4000-8000-000000000005"

	registryHarborHost = "harbor.example.com"
)

// registryFixedID is the n-th id of a group of rows of these areas.
func registryFixedID(group, n int) string {
	return fmt.Sprintf("33490000-%04d-4000-8000-%012d", group, n)
}

func registryID(n int) string { return registryFixedID(1, n) }

func registryProjectRow(name, id string, defaultRegistry values) row {
	v := values{
		"id": id, "name": name, "domain_name": "registry-domain", "type": "general", "is_active": true,
		"total_resource_slots": values{}, "allowed_vfolder_hosts": values{}, "dotfiles": []byte{0x90},
		"resource_policy": "default",
	}
	if defaultRegistry != nil {
		v["container_registry"] = defaultRegistry
	}
	return row{
		name: name, table: "groups", values: v,
		want: []want{{table: "projects", key: values{"id": id}, values: values{"state": "ready", "domain_id": registryDomainID}}},
	}
}

// containerRegistry is one row of container_registries of v1 and what it becomes.
type containerRegistry struct {
	n        int
	host     string
	kind     string
	project  any
	username any
	password any
	verify   any
	global   bool
	extra    values
	// server and namespace are the settings of the two rows it becomes.
	server    values
	namespace values
	// logins are the credentials it becomes, none when the login is not used.
	logins []registryLogin
}

type registryLogin struct {
	// id is the username or the access key id the name of the credential ends with.
	id       string
	kind     string
	settings values
	secret   string
}

func containerRegistries() []containerRegistry {
	harbor := []registryLogin{{id: "robot$ci", kind: "basic", settings: values{"username": "robot$ci"}, secret: `{"password": "test-harbor-pass"}`}}
	awsKey := func(id string) registryLogin {
		return registryLogin{id: id, kind: "aws_key", settings: values{"access_key_id": id}, secret: `{"secret_access_key": "test-aws-secret"}`}
	}
	return []containerRegistry{
		{
			n: 1, host: registryHarborHost, kind: "harbor2", project: "library", username: "robot$ci", password: "test-harbor-pass",
			verify: true, extra: values{"webhook_auth_header": "test-webhook-header"}, logins: harbor,
		},
		// The second project of one address, with the same login.
		{n: 2, host: registryHarborHost, kind: "harbor2", project: "team", username: "robot$ci", password: "test-harbor-pass", verify: true, logins: harbor},
		{
			n: 3, host: "legacy.example.com", kind: "harbor", project: "old", username: "admin", password: "test-legacy-pass", verify: false, extra: values{"webhook_auth_header": "test-legacy-webhook"},
			logins: []registryLogin{{id: "admin", kind: "basic", settings: values{"username": "admin"}, secret: `{"password": "test-legacy-pass"}`}},
		},
		// ssl_verify of NULL and no login.
		{n: 4, host: "index.docker.io", kind: "docker", project: "library", global: true},
		{
			n: 5, host: "ghcr.io", kind: "github", project: "example-org", password: "test-github-token", verify: true,
			extra: values{"entity_type": "orgs"}, namespace: values{"owner_kind": "orgs"},
			logins: []registryLogin{{id: "token", kind: "token", settings: values{}, secret: `{"token": "test-github-token"}`}},
		},
		{
			n: 6, host: "registry.gitlab.example.com", kind: "gitlab", project: "group/sub", username: "deploy", password: "test-gitlab-token",
			verify: true, extra: values{"api_endpoint": "https://gitlab.example.com"}, server: values{"api_endpoint": "https://gitlab.example.com"},
			logins: []registryLogin{{id: "deploy", kind: "token", settings: values{"username": "deploy"}, secret: `{"token": "test-gitlab-token"}`}},
		},
		// An ecr row has an AWS key pair and a login.
		{
			n: 7, host: "123456789012.dkr.ecr.ap-northeast-2.amazonaws.com", kind: "ecr", project: "app", username: "AWS", password: "test-ecr-token",
			verify: true, extra: values{"access_key": "AKIAEXAMPLEECR", "secret_access_key": "test-aws-secret", "region": "ap-northeast-2"},
			server: values{"region": "ap-northeast-2"},
			logins: []registryLogin{
				awsKey("AKIAEXAMPLEECR"),
				{id: "AWS", kind: "basic", settings: values{"username": "AWS"}, secret: `{"password": "test-ecr-token"}`},
			},
		},
		// The region of an ecr-public row is not read.
		{
			n: 8, host: "public.ecr.aws", kind: "ecr-public", project: "example", verify: true,
			extra:  values{"access_key": "AKIAEXAMPLEPUB", "secret_access_key": "test-aws-secret", "region": "us-east-1"},
			logins: []registryLogin{awsKey("AKIAEXAMPLEPUB")},
		},
		// A local registry uses no login, and a username without a password is none.
		{n: 9, host: "local", kind: "local", username: "local-user", password: "test-local-pass", verify: true},
		{n: 10, host: "registry.ocp.example.com", kind: "ocp", username: "only-name", verify: true},
	}
}

// rows is the v1 row of r, its graph node and what they become.
func (r containerRegistry) rows() []row {
	id := registryID(r.n)
	namespace, _ := r.project.(string)
	verify := r.verify != false
	url := "https://" + r.host
	var webhook any
	// 0029 drops the secret of another type, whose webhooks v2 does not take.
	if header, ok := r.extra["webhook_auth_header"].(string); ok && r.kind == "harbor2" {
		sum := sha256.Sum256([]byte(header))
		webhook = sum[:]
	}
	name := fmt.Sprintf("registry %d %s", r.n, r.kind)
	v := values{
		"id": id, "url": url, "registry_name": r.host, "type": r.kind, "project": r.project,
		"username": r.username, "password": r.password, "ssl_verify": r.verify, "is_global": r.global,
	}
	if r.extra != nil {
		v["extra"] = r.extra
	}
	server := ref{table: "container_registries", column: "id", key: values{"registry_name": r.host}}
	wants := []want{
		{table: "container_registry_namespaces", key: values{"id": id}, values: values{
			"namespace": namespace, "registry_id": server, "is_global": r.global, "state": "ready",
			"settings": registryOrEmpty(r.namespace), "webhook_secret_hash": webhook,
		}},
		{table: "container_registries", key: values{"registry_name": r.host}, values: values{
			"url": url, "type": r.kind, "ssl_verify": verify, "settings": registryOrEmpty(r.server), "state": "ready",
		}},
	}
	for _, l := range r.logins {
		cred := values{"name": r.host + " / " + l.id}
		credID := ref{table: "credentials", column: "id", key: cred}
		wants = append(wants,
			want{table: "credentials", key: cred, values: values{"type": l.kind, "settings": l.settings, "secret": l.secret}},
			want{table: "container_registry_credential_namespaces", key: values{"credential_id": credID, "namespace_id": id}},
			want{table: "container_registry_credentials", key: values{"credential_id": credID}, values: values{"registry_id": server}},
		)
	}
	if len(r.logins) == 0 {
		wants = append(wants, want{table: "container_registry_credential_namespaces", key: values{"namespace_id": id}, gone: "0029 makes no credential of this login"})
	}
	rows := []row{{name: name, table: "container_registries", values: v, secrets: []string{"secret", "webhook_secret_hash"}, want: wants}}
	graph := entityRows(name, "container_registry", id)
	// 0029 keeps the node, as the node of the namespace.
	graph[0].want = []want{{table: "virtual_entities", key: values{"id": nodeID(id)}, values: values{
		"entity_type": "container_registry_namespace", "entity_id": id,
	}}}
	return append(rows, graph...)
}

func registryOrEmpty(v values) values {
	if v == nil {
		return values{}
	}
	return v
}

// registryProjectLink is a project allowed on the registry n.
func registryProjectLink(name, project string, n int, isDefault bool) row {
	return row{
		name: name, table: "association_container_registries_groups",
		values: values{"registry_id": registryID(n), "project_id": project, "is_default": false},
		want: []want{{
			table: "project_container_registry_relations",
			key:   values{"project_id": project, "namespace_id": registryID(n)},
			// The default registry of the project is the one projects.container_registry names.
			values: values{"is_default": isDefault},
		}},
	}
}

// registryReadEdges is the graph rows of the link of the registry n to a project or a domain: the
// scope governs the registry under READ, and the registry holds READ on the scope. held is the id
// of the membership.
func registryReadEdges(label string, n int, scopeID, held string) []row {
	node, scope := nodeID(registryID(n)), nodeID(scopeID)
	govern := values{"virtual_entity_id": node, "scope_entity_id": scope}
	return []row{
		{
			name: label + " governs", table: "scope_bindings",
			values: values{"virtual_entity_id": node, "scope_entity_id": scope, "permission_cap": 1},
			want:   []want{{table: "scope_bindings", key: govern, values: values{"permission_cap": 1}}},
		},
		{
			name: label + " held", table: "entity_memberships",
			values: values{"id": held, "virtual_entity_id": node, "member_entity_id": scope, "capped": true},
			want:   []want{{table: "entity_memberships", key: values{"id": held}, values: values{"capped": true}}},
		},
		{
			name: label + " read cap", table: "entity_membership_caps",
			values: values{"membership_id": held, "permission": 1, "all_fields": true},
			want:   []want{{table: "entity_membership_caps", key: values{"membership_id": held}, values: values{"permission": 1}}},
		},
	}
}

// registryReaderRole is the role of the reader in the other project, which reads its images and its
// registries. 0029 names the registry permission after the namespace.
func registryReaderRole() []row {
	permission := func(entityType, after string) row {
		return row{
			name: "reader reads " + entityType, table: "permissions",
			values: values{"role_id": registryReaderRoleID, "entity_type": entityType, "permission": 1},
			want:   []want{{table: "permissions", key: values{"role_id": registryReaderRoleID, "entity_type": after}, values: values{"permission": 1}}},
		}
	}
	return []row{
		{
			name: "reader role", table: "roles",
			values: values{"id": registryReaderRoleID, "name": "registry-reader", "source": "custom", "scope_type": "project", "scope_id": registryOtherProjectID},
			want:   []want{{table: "roles", key: values{"id": registryReaderRoleID}, values: values{"state": "ready"}}},
		},
		{
			name: "reader has the role", table: "user_roles",
			values: values{"user_id": registryReaderID, "role_id": registryReaderRoleID},
			want:   []want{{table: "role_user_relations", key: values{"user_id": registryReaderID, "role_id": registryReaderRoleID}}},
		},
		permission("image", "image"),
		permission("container_registry", "container_registry_namespace"),
	}
}
