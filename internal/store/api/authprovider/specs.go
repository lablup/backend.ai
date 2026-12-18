package authproviderstore

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/authprovider"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/authprovider/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// createSpec is the row.EntityCreator of an instance: the row, its group projects, the node and
// the global scope that owns and governs it. The settings are the validated ones, secret is the
// stored form of the secret and plain the secret JSON.
type createSpec struct {
	s        *Store
	in       authprovider.CreateInput
	settings entityext.Settings
	secret   pgtype.Text
	plain    json.RawMessage
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (authprovider.Instance, error) {
	in := c.in
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	created, err := c.s.q.CreateAuthProvider(ctx, tx, sqlgen.CreateAuthProviderParams{
		Slug:                   in.Slug,
		Kind:                   in.Kind,
		Name:                   in.Name,
		Rank:                   in.Rank,
		Enabled:                enabled,
		Provisioning:           in.Provisioning,
		RequireApproval:        in.RequireApproval,
		RoleCap:                in.RoleCap,
		RequireSecondFactor:    in.RequireSecondFactor,
		AllowedAcrs:            nonNil(in.AllowedACRs),
		TrustEmail:             in.TrustEmail,
		EmailDomains:           nonNil(in.EmailDomains),
		CreateDomainID:         in.CreateDomainID,
		CreateRole:             text(in.CreateRole),
		CreateResourcePolicyID: in.CreateResourcePolicyID,
		GroupClaim:             text(in.GroupClaim),
		Settings:               c.settings.JSON(),
		Secret:                 c.secret,
	})
	if err != nil {
		return authprovider.Instance{}, translate(err, errcode.Create)
	}
	if err := c.s.writeGroupProjects(ctx, tx, groupProjectSet{id: created.ID, list: in.GroupProjects}, errcode.Create); err != nil {
		return authprovider.Instance{}, err
	}
	v := toInstance(created)
	v.GroupProjects = nonNilProjects(in.GroupProjects)
	if v.SecretFields, err = authprovider.SecretFields(c.plain); err != nil {
		return authprovider.Instance{}, err
	}
	v.Addresses = c.s.addresser.Addresses(v.Kind, v.Slug, v.Settings, c.plain)
	return v, nil
}

func (createSpec) Target(v authprovider.Instance) entity.RuntimeID { return v.ID.Runtime() }

func (c createSpec) CreatedIn(authprovider.Instance) []entity.RuntimeID {
	return []entity.RuntimeID{c.s.global}
}

func (createSpec) Preconditions() []row.Precondition { return nil }

// groupProjectSet is the group projects of one instance.
type groupProjectSet struct {
	id   entity.AuthProviderID
	list []authprovider.GroupProject
}

// writeGroupProjects replaces the group projects of an instance with the set.
func (s *Store) writeGroupProjects(ctx context.Context, tx pgx.Tx, set groupProjectSet, op errcode.Operation) error {
	id, list := set.id, set.list
	if op != errcode.Create {
		if err := s.q.DeleteAuthProviderGroupProjects(ctx, tx, id); err != nil {
			return translate(err, op)
		}
	}
	if len(list) == 0 {
		return nil
	}
	groups := make([]string, len(list))
	projects := make([]uuid.UUID, len(list))
	for i, p := range list {
		groups[i] = p.Group
		projects[i] = p.ProjectID.UUID()
	}
	err := s.q.InsertAuthProviderGroupProjects(ctx, tx, sqlgen.InsertAuthProviderGroupProjectsParams{
		AuthProviderID: id.UUID(), GroupValues: groups, ProjectIds: projects,
	})
	return translate(err, op)
}

func nonNil(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

func nonNilProjects(v []authprovider.GroupProject) []authprovider.GroupProject {
	if v == nil {
		return []authprovider.GroupProject{}
	}
	return v
}

// updateSpec is the row.Updater of the fields a user edits. The row lock serializes the
// updates of one instance, so the kind the settings and the secret are checked against is the
// kind the statement writes.
type updateSpec struct {
	s  *Store
	id entity.AuthProviderID
	in authprovider.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[authprovider.Instance], error) {
	s, in := u.s, u.in
	var none row.Updated[authprovider.Instance]
	cur, found, err := db.Optional(s.q.LockAuthProvider(ctx, tx, u.id))
	if err != nil {
		return none, translate(err, errcode.Update)
	}
	if !found {
		return none, nil
	}
	if err := authprovider.CheckBuiltinUpdate(cur.Slug, in); err != nil {
		return none, err
	}
	if err := checkMergedTemplate(cur, in); err != nil {
		return none, err
	}
	p := sqlgen.UpdateAuthProviderParams{
		ID:                  u.id,
		Name:                textOf(in.Name),
		Rank:                int4Of(in.Rank),
		Enabled:             boolOf(in.Enabled),
		Provisioning:        textOf(in.Provisioning),
		RequireApproval:     boolOf(in.RequireApproval),
		RoleCap:             textOf(in.RoleCap),
		RequireSecondFactor: boolOf(in.RequireSecondFactor),
		TrustEmail:          boolOf(in.TrustEmail),
	}
	if in.AllowedACRs != nil {
		p.AllowedAcrs = nonNil(*in.AllowedACRs)
	}
	if in.EmailDomains != nil {
		domains, err := authprovider.NormalizeEmailDomains(errcode.Update, *in.EmailDomains)
		if err != nil {
			return none, err
		}
		p.EmailDomains = nonNil(domains)
	}
	if !in.CreateDomainID.IsOmitted() {
		p.SetCreateDomainID = true
		if v, ok := in.CreateDomainID.Get(); ok {
			p.CreateDomainID = &v
		}
	}
	if !in.CreateRole.IsOmitted() {
		p.SetCreateRole = true
		if v, ok := in.CreateRole.Get(); ok {
			p.CreateRole = pgtype.Text{String: v, Valid: true}
		}
	}
	if !in.CreateResourcePolicyID.IsOmitted() {
		p.SetCreateResourcePolicyID = true
		if v, ok := in.CreateResourcePolicyID.Get(); ok {
			p.CreateResourcePolicyID = &v
		}
	}
	if !in.GroupClaim.IsOmitted() {
		p.SetGroupClaim = true
		if v, ok := in.GroupClaim.Get(); ok {
			p.GroupClaim = pgtype.Text{String: v, Valid: true}
		}
	}
	secretJSON, err := s.decryptSecret(ctx, cur.Secret)
	if err != nil {
		return none, err
	}
	if in.Secret != nil {
		if secretJSON, err = authprovider.MergeSecret(errcode.Update, secretJSON, in.Secret); err != nil {
			return none, err
		}
		if p.Secret, err = s.encryptSecret(ctx, secretJSON); err != nil {
			return none, err
		}
		p.SetSecret = true
	}
	if in.Settings != nil || in.Secret != nil {
		settingsJSON := json.RawMessage(cur.Settings.JSON())
		if in.Settings != nil {
			settingsJSON = in.Settings
		}
		settings, err := s.kinds.Validate(errcode.Update, entityext.Name(cur.Kind), settingsJSON, secretJSON)
		if err != nil {
			return none, err
		}
		if in.Settings != nil {
			p.Settings = settings.JSON()
		}
	}
	r, err := s.q.UpdateAuthProvider(ctx, tx, p)
	if err != nil {
		return none, translate(err, errcode.Update)
	}
	v := toInstance(r)
	if in.GroupProjects != nil {
		if err := s.writeGroupProjects(ctx, tx, groupProjectSet{id: u.id, list: *in.GroupProjects}, errcode.Update); err != nil {
			return none, err
		}
		v.GroupProjects = nonNilProjects(*in.GroupProjects)
	} else {
		pairs, err := s.q.ListAuthProviderGroupProjects(ctx, tx, []uuid.UUID{u.id.UUID()})
		if err != nil {
			return none, translate(err, errcode.Update)
		}
		for _, pr := range pairs {
			v.GroupProjects = append(v.GroupProjects, authprovider.GroupProject{Group: pr.GroupValue, ProjectID: pr.ProjectID})
		}
	}
	if v.SecretFields, err = authprovider.SecretFields(secretJSON); err != nil {
		return none, err
	}
	v.Addresses = s.addresser.Addresses(v.Kind, v.Slug, v.Settings, secretJSON)
	return row.Updated[authprovider.Instance]{Value: v, Change: row.Changed}, nil
}

func (updateSpec) Guards() []row.Guard { return nil }

// checkMergedTemplate checks the creation template and the role cap as the row holds them
// after the input, when the input sets one of them.
func checkMergedTemplate(cur sqlgen.AuthProvider, in authprovider.UpdateInput) error {
	if !in.ChangesTemplate() {
		return nil
	}
	provisioning, roleCap := cur.Provisioning, cur.RoleCap
	if in.Provisioning != nil {
		provisioning = *in.Provisioning
	}
	if in.RoleCap != nil {
		roleCap = *in.RoleCap
	}
	role := ""
	if cur.CreateRole.Valid {
		role = cur.CreateRole.String
	}
	if !in.CreateRole.IsOmitted() {
		role, _ = in.CreateRole.Get()
	}
	hasDomain, hasPolicy := cur.CreateDomainID != nil, cur.CreateResourcePolicyID != nil
	if !in.CreateDomainID.IsOmitted() {
		hasDomain = in.CreateDomainID.IsSet()
	}
	if !in.CreateResourcePolicyID.IsOmitted() {
		hasPolicy = in.CreateResourcePolicyID.IsSet()
	}
	return authprovider.CheckTemplateIDs(errcode.Update, authprovider.Template{
		Provisioning: provisioning, CreateRole: role, RoleCap: roleCap, HasDomain: hasDomain, HasPolicy: hasPolicy,
	})
}

func textOf(p *string) pgtype.Text { return text(p) }

func int4Of(p *int32) pgtype.Int4 {
	if p == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: *p, Valid: true}
}

func boolOf(p *bool) pgtype.Bool {
	if p == nil {
		return pgtype.Bool{}
	}
	return pgtype.Bool{Bool: *p, Valid: true}
}

// purgeSpec is the row.Purger of an instance. The built-in password instance and an instance
// that external accounts are linked to are a conflict; the foreign key of the identities stays
// as the guard of an account that is linked after the check.
type purgeSpec struct {
	q  *sqlgen.Queries
	id entity.AuthProviderID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.PurgeAuthProvider(ctx, tx, p.id)
	if err != nil {
		return false, translate(err, errcode.Purge)
	}
	return n > 0, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

func (p purgeSpec) Conflicts() []row.Conflict {
	return []row.Conflict{isBuiltin(p), hasIdentities(p)}
}

// isBuiltin holds for the built-in password instance.
type isBuiltin struct {
	q  *sqlgen.Queries
	id entity.AuthProviderID
}

func (c isBuiltin) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	has, err := c.q.AuthProviderHasSlug(ctx, tx, sqlgen.AuthProviderHasSlugParams{ID: c.id, Slug: authprovider.BuiltinPasswordSlug})
	if err != nil {
		return false, translate(err, errcode.Purge)
	}
	return has, nil
}

func (isBuiltin) Err() error { return authprovider.CheckPurge(authprovider.BuiltinPasswordSlug) }

// hasIdentities holds while an external account is linked to the instance.
type hasIdentities struct {
	q  *sqlgen.Queries
	id entity.AuthProviderID
}

func (c hasIdentities) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	has, err := c.q.AuthProviderHasIdentities(ctx, tx, c.id)
	if err != nil {
		return false, translate(err, errcode.Purge)
	}
	return has, nil
}

func (hasIdentities) Err() error { return authprovider.HasIdentities() }

// translate is db.TranslateError that says which id a foreign key violation of a write names:
// the constraint of the id.
func translate(err error, op errcode.Operation) error {
	return db.TranslateErrorMsg(err, authprovider.Type(), op, map[string]string{
		"fk_auth_providers_create_domain_id_domains":                    "create_domain_id names a domain that does not exist",
		"fk_auth_providers_create_resource_policy_id_resource_policies": "create_resource_policy_id names a resource policy that does not exist",
		"fk_auth_provider_project_relations_project_id_projects":        "group_projects names a project that does not exist",
	})
}
