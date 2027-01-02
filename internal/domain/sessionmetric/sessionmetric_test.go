package sessionmetric_test

import (
	"reflect"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/metric"
	"github.com/lablup/backend.ai/internal/domain/sessionmetric"
)

func TestConditionsLimitToTheReadableSessionsAndDeployments(t *testing.T) {
	scope := sessionmetric.Scope{Kind: sessionmetric.ScopeProject, ID: uuid.Must(uuid.NewV7())}
	session := entity.NewID[entity.SessionKind](uuid.Must(uuid.NewV7()))
	deployment := entity.NewID[entity.DeploymentKind](uuid.Must(uuid.NewV7()))
	s, d := session.String(), deployment.String()
	of := func(label string, op metric.Operator, value string) metric.Condition {
		return metric.Condition{Label: label, Operator: op, Value: value}
	}
	project := of(metric.LabelProject, metric.Equal, scope.ID.String())
	sessions, deployments := []entity.SessionID{session}, []entity.DeploymentID{deployment}
	for name, tc := range map[string]struct {
		grant sessionmetric.Grant
		want  []metric.Condition
	}{
		"every session, every deployment": {sessionmetric.Grant{}, nil},
		"every session, some deployments": {
			sessionmetric.Grant{PartialDeployments: true, Deployments: deployments},
			[]metric.Condition{of(metric.LabelSessionlessDeployment, metric.Regexp, d+"|")},
		},
		"every session, no deployment": {
			sessionmetric.Grant{PartialDeployments: true},
			[]metric.Condition{of(metric.LabelSession, metric.NotEqual, "")},
		},
		"some sessions, every deployment": {
			sessionmetric.Grant{Partial: true, Sessions: sessions},
			[]metric.Condition{of(metric.LabelSession, metric.Regexp, s+"|")},
		},
		"some sessions, some deployments": {
			sessionmetric.Grant{Partial: true, Sessions: sessions, PartialDeployments: true, Deployments: deployments},
			[]metric.Condition{
				of(metric.LabelSession, metric.Regexp, s+"|"),
				of(metric.LabelSessionlessDeployment, metric.Regexp, d+"|"),
			},
		},
		"some sessions, no deployment": {
			sessionmetric.Grant{Partial: true, Sessions: sessions, PartialDeployments: true},
			[]metric.Condition{of(metric.LabelSession, metric.Regexp, s)},
		},
		"no session, every deployment": {
			sessionmetric.Grant{Partial: true},
			[]metric.Condition{
				of(metric.LabelSession, metric.Equal, ""),
				of(metric.LabelSessionlessDeployment, metric.NotEqual, ""),
			},
		},
		"no session, some deployments": {
			sessionmetric.Grant{Partial: true, PartialDeployments: true, Deployments: deployments},
			[]metric.Condition{of(metric.LabelSessionlessDeployment, metric.Regexp, d)},
		},
		"nothing": {
			sessionmetric.Grant{Partial: true, PartialDeployments: true},
			[]metric.Condition{of(metric.LabelSession, metric.Regexp, uuid.Nil.String())},
		},
	} {
		want := append([]metric.Condition{project}, tc.want...)
		if got := sessionmetric.Conditions(scope, tc.grant); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %+v, want %+v", name, got, want)
		}
	}
}
