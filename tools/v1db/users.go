package main

import "strings"

// The users of v1. The values and their ranges are from 26.10.3:
// src/ai/backend/manager/models/user/row.py (username and email up to 64 characters, full_name up
// to 64, description up to 500, totp_key up to 32), data/user/types.py (UserRole, UserStatus) and
// models/hasher/ (the stored forms of a password). 0034 gives a user a resource policy, 0042 turns
// status into state, is_active and email_verified, 0079 turns the role admin into user,
// and 0147 takes every user as the owner of its email.

const (
	defaultDomainID   = "0192a1b2-0000-7000-8001-000000000001"
	otherDomainID     = "0192a1b2-0000-7000-8001-000000000002"
	templatedDomainID = "0192a1b2-0000-7000-8001-000000000003"
)

// testPassword is the made-up password the hashes below are of.
const testPassword = "v1-test-password"

// Made-up hashes of the password of the login test, one for each algorithm of v1, with the salt
// bytes 0..31.
const (
	testSalt     = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"
	bcryptHash   = "$2b$04$hH6Y3uQr2urildK7smLcN.5IP0ZuCXHzTOwN5W7OuUTClN0lk1k3a"
	sha256Hash   = "sha256$1000$" + testSalt + "$77c12b19ae142a622b35568adbc84380175a22ae943b1cf227190b1d13b7cfb3"
	sha3Hash     = "sha3_256$1000$" + testSalt + "$d780d339b82cf0ea87d01adec43ae0c3138582ed4675b86d1842e843312efbd6"
	pbkdf2Hash   = "pbkdf2_sha256$1000$" + testSalt + "$df3ae769ebe4bd7de8d4e7cad11fd2f884e32b2d8bc3d0f06bfa7132137c71bb"
	pbkdf2S3Hash = "pbkdf2_sha3_256$1000$" + testSalt + "$47fd1c29083adc8ea8971f6f1fa2da509833743b11c66a13591578a27bbca771"
)

// testUser is one user of the data. An empty field takes an active user of the default domain with
// no password.
type testUser struct {
	n              int
	name, email    string
	role, status   string
	policy, domain string
	set            values
}

func (u testUser) id() string { return testID(userKind, u.n) }

func testUsers() []testUser {
	users := []testUser{
		{n: 1, name: "superadmin", role: "superadmin"},
		{n: 2, name: "monitor", role: "monitor"},
		{n: 3, name: "plain"},
		{n: 4, name: "domain-admin", role: "admin"},
		{n: 5, name: "other-admin", role: "admin", domain: otherDomainID},
		{n: 6, name: "inactive-admin", role: "admin", status: "inactive"},
		{n: 7, name: "deleted-admin", role: "admin", status: "deleted"},
		{n: 8, name: "bcrypt", set: values{"password": bcryptHash}},
		{n: 9, name: "sha256", set: values{"password": sha256Hash}},
		{n: 10, name: "sha3", set: values{"password": sha3Hash}},
		{n: 11, name: "pbkdf2", set: values{"password": pbkdf2Hash}},
		{n: 12, name: "pbkdf2-sha3", set: values{"password": pbkdf2S3Hash}},
		{n: 13, name: "inactive", status: "inactive", set: values{"password": pbkdf2Hash}},
		{n: 14, name: "deleted", status: "deleted", set: values{"password": pbkdf2Hash, "status_info": "admin-requested"}},
		{n: 15, name: "before-verification", status: "before-verification", set: values{"password": pbkdf2Hash}},
		{n: 16, name: "purging", status: "purging", set: values{"password": pbkdf2Hash}},
		{n: 17, name: "purge-error", status: "purge-error"},
		{n: 18, name: "totp", set: values{"password": pbkdf2Hash, "totp_key": "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP", "totp_activated": true}},
		{n: 19, name: "no-name", set: values{"full_name": nil, "description": nil}},
		{n: 20, name: "empty-name", set: values{"full_name": "", "description": ""}},
		{n: 21, name: strings.Repeat("u", 64), email: strings.Repeat("e", 52) + "@example.com", set: values{
			"full_name": strings.Repeat("이", 64), "description": strings.Repeat("설", 500),
		}},
		// Unique as is in v1, so two that differ in case only are two users.
		{n: 22, name: "Plain", email: "Plain@example.com"},
		{n: 23, name: "multi-keypair", policy: "negative"},
		{n: 24, name: "zero-limits", policy: "zero"},
		{n: 25, name: "templated-admin", role: "admin", domain: templatedDomainID},
	}
	for i := range users {
		u := &users[i]
		if u.email == "" {
			u.email = u.name + "@example.com"
		}
		if u.role == "" {
			u.role = "user"
		}
		if u.status == "" {
			u.status = "active"
		}
		if u.policy == "" {
			u.policy = "default"
		}
		if u.domain == "" {
			u.domain = defaultDomainID
		}
	}
	return users
}

// userLifecycle is what 0042 makes of a status of v1: a user that waits for its email verification is
// not verified, an inactive one is not active, and a purge that was asked for or failed goes on.
func userLifecycle(status string) values {
	v := values{"state": "ready", "desired_state": nil, "is_active": true, "email_verified": true, "email_ownership_verified": true}
	switch status {
	case "inactive":
		v["is_active"] = false
	case "before-verification":
		v["email_verified"] = false
	case "deleted":
		v["state"] = "deleted"
	case "purging", "purge-error":
		v["state"], v["desired_state"] = "purging", "purged"
	}
	return v
}

func userArea() area {
	domains := map[string]string{defaultDomainID: "default", otherDomainID: "other-domain", templatedDomainID: "templated"}
	rows := []row{}
	for _, u := range testUsers() {
		v := values{
			"uuid": u.id(), "username": u.name, "email": u.email, "role": u.role, "status": u.status,
			"domain_id": u.domain, "domain_name": domains[u.domain], "resource_policy": u.policy,
			"sudo_session_enabled": false,
		}
		for k, x := range u.set {
			v[k] = x
		}
		after := userLifecycle(u.status)
		after["username"], after["email"], after["domain_id"] = u.name, u.email, u.domain
		after["role"] = u.role
		if u.role == "admin" {
			after["role"] = "user"
		}
		// The keypair policy and the user policy of a user of the data have one name, which the
		// resource policy takes. A user with no keypair takes the default ones.
		after["resource_policy_id"] = ref{table: "resource_policies", column: "id", key: values{"name": u.policy}}
		for _, k := range []string{"password", "full_name", "description", "totp_key", "totp_activated"} {
			if x, ok := u.set[k]; ok {
				after[k] = x
			}
		}
		rows = append(rows, row{
			name: u.name, table: "users", values: v, secrets: []string{"password", "totp_key"},
			want: []want{{table: "users", key: values{"id": u.id()}, values: after}},
		})
		// The node of the user, which its domain and the global node own and govern.
		rows = append(rows, entityRows(u.name, "user", u.id(), u.domain, globalID)...)
	}
	// 0041 lends a user the READ of its resource policy.
	policy := ref{table: "resource_policies", column: "id", key: values{"name": "default"}}
	rows[0].want = append(rows[0].want, readEdge(nodeID(testID(userKind, 1)), "resource_policy", policy))
	return area{name: "users", rows: rows}
}
