package main

import (
	"crypto/sha256"
	"fmt"
)

// The container registries of v1 and their project and domain links. The values and their ranges
// are from 26.10.3: src/ai/backend/common/container_registry.py (ContainerRegistryType, the create
// request), src/ai/backend/manager/models/container_registry/row.py (columns, lengths),
// src/ai/backend/manager/container_registry/*.py (the extra keys each type reads). The graph rows
// are the ones of src/ai/backend/manager/repositories/ops/v2/graph_write.py and the alembic
// revision 6645c32eb3c9 (a project governs a linked registry under READ). The rows of the global
// scopes are left out. 0029 splits the registries, 0106 links the global ones to public.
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
	rows = append(rows, registryEntityNode{"linked project", "project", "project", registryLinkedProjectID, registryLinkedProjectNode}.rows()...)
	rows = append(rows, registryEntityNode{"other project", "project", "project", registryOtherProjectID, registryOtherProjectNode}.rows()...)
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
	for _, n := range []int{1, 2, 3} {
		rows = append(rows, registryProjectLinkGraph(n)...)
	}
	return area{name: "registries", rows: append(rows, registryReaderRole()...)}
}

const (
	registryDomainID          = "33490000-0000-4000-8000-000000000001"
	registryLinkedProjectID   = "33490000-0000-4000-8000-000000000002"
	registryOtherProjectID    = "33490000-0000-4000-8000-000000000003"
	registryReaderID          = "33490000-0000-4000-8000-000000000004"
	registryReaderRoleID      = "33490000-0000-4000-8000-000000000005"
	registryLinkedProjectNode = "33490000-0000-4000-8000-000000000006"
	registryOtherProjectNode  = "33490000-0000-4000-8000-000000000007"

	registryHarborHost = "harbor.example.com"
)

// registryFixedID is the n-th id of a group of rows of these areas.
func registryFixedID(group, n int) string {
	return fmt.Sprintf("33490000-%04d-4000-8000-%012d", group, n)
}

func registryID(n int) string   { return registryFixedID(1, n) }
func registryNode(n int) string { return registryFixedID(2, n) }

// registryEntityNode is the graph node v1 makes for an entity, which owns and governs itself. after is its
// entity type after the migrations.
type registryEntityNode struct {
	name, before, after, entityID, nodeID string
}

func (n registryEntityNode) rows() []row {
	name, before, after, entityID, nodeID := n.name, n.before, n.after, n.entityID, n.nodeID
	return []row{
		{
			name: name + " node", table: "virtual_entities",
			values: values{"id": nodeID, "entity_type": before, "entity_id": entityID},
			want:   []want{{table: "virtual_entities", key: values{"id": nodeID}, values: values{"entity_type": after, "entity_id": entityID}}},
		},
		registryOwnRow(name+" owns itself", nodeID, nodeID),
		registryGovernRow(name+" governs itself", nodeID, nodeID),
	}
}

func registryOwnRow(name, owner, member string) row {
	key := values{"virtual_entity_id": owner, "member_entity_id": member}
	return row{
		name: name, table: "entity_memberships",
		values: values{"virtual_entity_id": owner, "member_entity_id": member, "capped": false},
		want:   []want{{table: "entity_memberships", key: key, values: values{"capped": false}}},
	}
}

func registryGovernRow(name, node, scope string) row {
	key := values{"virtual_entity_id": node, "scope_entity_id": scope}
	return row{
		name: name, table: "scope_bindings",
		values: key,
		want:   []want{{table: "scope_bindings", key: key, values: values{"permission_cap": nil}}},
	}
}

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
			n: 3, host: "legacy.example.com", kind: "harbor", project: "old", username: "admin", password: "test-legacy-pass", verify: false,
			logins: []registryLogin{{id: "admin", kind: "basic", settings: values{"username": "admin"}, secret: `{"password": "test-legacy-pass"}`}},
		},
		// ssl_verify of NULL and no login.
		{n: 4, host: "index.docker.io", kind: "docker", project: "library", global: true},
		{
			n: 5, host: "ghcr.io", kind: "github", project: "example-org", password: "test-github-token", verify: true,
			extra: values{"entity_type": "org"}, namespace: values{"owner_kind": "org"},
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
	if header, ok := r.extra["webhook_auth_header"].(string); ok {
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
	rows := []row{{name: name, table: "container_registries", values: v, want: wants}}
	return append(rows, registryEntityNode{name, "container_registry", "container_registry_namespace", id, registryNode(r.n)}.rows()...)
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

// registryProjectLinkGraph is the graph rows of the link of the registry n: the project governs the
// registry under READ, and the registry holds READ on the project.
func registryProjectLinkGraph(n int) []row {
	project := registryLinkedProjectNode
	if n == 2 {
		project = registryOtherProjectNode
	}
	node, held := registryNode(n), registryFixedID(3, n)
	govern := values{"virtual_entity_id": node, "scope_entity_id": project}
	return []row{
		{
			name: fmt.Sprintf("project governs registry %d", n), table: "scope_bindings",
			values: values{"virtual_entity_id": node, "scope_entity_id": project, "permission_cap": 1},
			want:   []want{{table: "scope_bindings", key: govern, values: values{"permission_cap": 1}}},
		},
		{
			name: fmt.Sprintf("registry %d holds the project", n), table: "entity_memberships",
			values: values{"id": held, "virtual_entity_id": node, "member_entity_id": project, "capped": true},
			want:   []want{{table: "entity_memberships", key: values{"id": held}, values: values{"capped": true}}},
		},
		{
			name: fmt.Sprintf("registry %d read cap", n), table: "entity_membership_caps",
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
