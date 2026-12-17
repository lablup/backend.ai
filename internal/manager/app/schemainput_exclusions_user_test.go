package app

// userExclusions lists the fields of the User filter and order inputs that the API rejects today.
// Why the API rejects them:
//
//	the filters on domain, projects, roles, labels, the container account, the TOTP state and needPasswordChange are not supported
func userExclusions() []string {
	return []string{
		"gql AdminUserFilter.containerMainGid",
		"gql AdminUserFilter.containerUid",
		"gql AdminUserFilter.domain",
		"gql AdminUserFilter.labels",
		"gql AdminUserFilter.needPasswordChange",
		"gql AdminUserFilter.projects",
		"gql AdminUserFilter.roles",
		"gql AdminUserFilter.totpActivated",
		"gql AdminUserFilter.totpActivatedAt",
		"gql ScopedUserFilter.containerMainGid",
		"gql ScopedUserFilter.containerUid",
		"gql ScopedUserFilter.domain",
		"gql ScopedUserFilter.labels",
		"gql ScopedUserFilter.needPasswordChange",
		"gql ScopedUserFilter.projects",
		"gql ScopedUserFilter.roles",
		"gql ScopedUserFilter.totpActivated",
		"gql ScopedUserFilter.totpActivatedAt",
		"rest AdminUserFilter.container_main_gid",
		"rest AdminUserFilter.container_uid",
		"rest AdminUserFilter.domain",
		"rest AdminUserFilter.labels",
		"rest AdminUserFilter.need_password_change",
		"rest AdminUserFilter.projects",
		"rest AdminUserFilter.roles",
		"rest AdminUserFilter.totp_activated",
		"rest AdminUserFilter.totp_activated_at",
		"rest ScopedUserFilter.container_main_gid",
		"rest ScopedUserFilter.container_uid",
		"rest ScopedUserFilter.domain",
		"rest ScopedUserFilter.labels",
		"rest ScopedUserFilter.need_password_change",
		"rest ScopedUserFilter.projects",
		"rest ScopedUserFilter.roles",
		"rest ScopedUserFilter.totp_activated",
		"rest ScopedUserFilter.totp_activated_at",
	}
}
