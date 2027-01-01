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
	read := entity.NewID[entity.DeploymentKind](uuid.Must(uuid.NewV7()))
	hidden := entity.NewID[entity.DeploymentKind](uuid.Must(uuid.NewV7()))
	s, d, h := session.String(), read.String(), hidden.String()
	of := func(label string, op metric.Operator, value string) metric.Condition {
		return metric.Condition{Label: label, Operator: op, Value: value}
	}
	project := of(metric.LabelProject, metric.Equal, scope.ID.String())
	for name, tc := range map[string]struct {
		grant sessionmetric.Grant
		want  []metric.Condition
	}{
		"everything": {sessionmetric.Grant{}, []metric.Condition{project}},
		"nothing": {
			sessionmetric.Grant{Partial: true},
			[]metric.Condition{project, of(metric.LabelSession, metric.Regexp, uuid.Nil.String())},
		},
		"sessions only": {
			sessionmetric.Grant{Partial: true, Sessions: []entity.SessionID{session}, Hidden: []entity.DeploymentID{hidden}},
			[]metric.Condition{project, of(metric.LabelSession, metric.Regexp, s)},
		},
		"deployments only": {
			sessionmetric.Grant{Partial: true, Deployments: []entity.DeploymentID{read}},
			[]metric.Condition{project, of(metric.LabelWorkload, metric.Regexp, d)},
		},
		"some of both": {
			sessionmetric.Grant{Partial: true, Sessions: []entity.SessionID{session}, Deployments: []entity.DeploymentID{read}},
			[]metric.Condition{project, of(metric.LabelSession, metric.Regexp, s+"|"), of(metric.LabelWorkload, metric.Regexp, s+"|"+d+"|")},
		},
		"every session, no deployment": {
			sessionmetric.Grant{Hidden: []entity.DeploymentID{hidden}},
			[]metric.Condition{project, of(metric.LabelSession, metric.NotEqual, "")},
		},
		"every session, some deployments": {
			sessionmetric.Grant{Deployments: []entity.DeploymentID{read}, Hidden: []entity.DeploymentID{hidden}},
			[]metric.Condition{project, of(metric.LabelWorkload, metric.NotRegexp, h)},
		},
	} {
		if got := sessionmetric.Conditions(scope, tc.grant); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %+v, want %+v", name, got, tc.want)
		}
	}
}
