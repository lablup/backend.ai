package app_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	ingressaccesstokenstore "github.com/lablup/backend.ai/internal/store/api/ingressaccesstoken"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
)

// After the fake environment applies the address of a moved frontend, a token made before the
// move opens the new address: the reads of the ext_authz check take it.
func TestAnExistingTokenOpensTheAppliedAddressOfAMovedFrontend(t *testing.T) {
	t.Parallel()
	a := newAddressed(t)
	frontend, _ := a.served("public", "k.example.com")
	next := a.group("authenticated", "l.example.com")
	gateway := a.ingressGateway(next)
	a.extAuthz(gateway, "applied")
	const component = "component-token"
	a.exec(`INSERT INTO ingress_component_tokens (ingress_gateway_id, token_hash) VALUES ($1, $2)`, gateway, []byte(ingressfrontend.HashComponentToken(component)))
	a.exec(`INSERT INTO entity_ingress_gateway_group_relations (ingress_gateway_group_id, entity_type, entity_id)
		SELECT $1::uuid, s.type, s.id FROM deployments d
		CROSS JOIN LATERAL (VALUES ('domain', d.domain_id), ('project', d.project_id)) AS s(type, id) WHERE d.id = $2`, next, a.dep)
	a.exec(`UPDATE ingress_gateway_groups SET https_ports = '{443}' WHERE id = $1`, next)
	secret, err := ingressfrontend.NewTokenSecret()
	if err != nil {
		t.Fatal(err)
	}
	id := entity.NewFieldID[ingressid.AccessTokenKind](uuid.Must(uuid.NewV7()))
	a.exec(`INSERT INTO ingress_access_tokens (id, ingress_id, token_hash, expires_at)
		VALUES ($1, (SELECT ingress_id FROM ingress_frontends WHERE id = $2), $3, now() + interval '1 hour')`, id.UUID(), frontend, []byte(secret.Hash))
	presented, ok := ingressfrontend.ParseAuthorization([]string{"Bearer " + string(ingressfrontend.NewToken(id, secret))})
	if !ok {
		t.Fatal("the token is not parsed")
	}

	writer, err := ingressclaim.New(ingressfrontend.Rules{}, ingressclaim.Options{})
	if err != nil {
		t.Fatal(err)
	}
	err = pgx.BeginFunc(a.ctx, a.pool, func(tx pgx.Tx) error {
		return writer.Regroup(a.ctx, tx, ingressclaim.Regroup{
			Target: entity.RuntimeID{Type: entity.DeploymentKind{}.Type(), UUID: a.dep}, Frontend: frontend,
			Group: entity.RuntimeID{Type: "ingress_gateway_group", UUID: next}, Protocol: ingressclaim.ProtocolHTTP,
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	a.pass()
	a.wantAddress(frontend, "applied", "https://old.l.example.com", "")
	a.wantPrevious(frontend, false)

	singletons, err := rbacstore.LoadSingletons(a.ctx, a.pool)
	if err != nil {
		t.Fatal(err)
	}
	tokens, err := ingressaccesstokenstore.New(ingressaccesstokenstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(a.pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: storeDropAudit{}, Positions: writepos.New()},
	}, ingressaccesstokenstore.Options{})
	if err != nil {
		t.Fatal(err)
	}
	found, ok, err := tokens.LookupAppFrontend(a.ctx, ingressfrontend.HashComponentToken(component),
		ingressfrontend.AppAddress{Subdomain: "old", Domain: "l.example.com", Port: 443})
	if err != nil || !ok || found.ID.UUID() != frontend {
		t.Fatalf("frontend of the new address = %v, %v, %v", found, ok, err)
	}
	credential, ok, err := tokens.LookupAppCredential(a.ctx, found.IngressID, presented)
	if err != nil || !ok || !credential.Allows(found.IngressID, presented, time.Now()) {
		t.Fatalf("the token = %v, %v", ok, err)
	}
}
