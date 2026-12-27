package recipe_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

func parse(t *testing.T, kind recipe.Kind, raw string) recipe.Settings {
	t.Helper()
	s, err := recipe.Parse(kind, []byte(raw))
	if err != nil {
		t.Fatalf("Parse(%s): %v", raw, err)
	}
	return s
}

func TestParseAccepts(t *testing.T) {
	for raw, kind := range map[string]recipe.Kind{
		`{}`:                                    recipe.KindModelDeployment,
		`{"initialRevision":{"clusterSize":2}}`: recipe.KindModelDeployment,
		`{"replicaCount":0,"initialRevision":{"ports":[],"imageId":null}}`:          recipe.KindDeployment,
		`{"kernelGroups":[{"role":"main","resources":[]}],"sessionType":"BATCH"}`:   recipe.KindSession,
		`{"initialRevision":{"modelMountConfig":{"mountDestination":"/models"}}}`:   recipe.KindModelDeployment,
		`{"initialRevision":{"resourceOpts":null,"environ":{"A":"1"},"mounts":[]}}`: recipe.KindDeployment,
	} {
		parse(t, kind, raw)
	}
}

func TestParseRejects(t *testing.T) {
	// want is what the message names.
	cases := []struct {
		kind      recipe.Kind
		raw, want string
	}{
		{recipe.KindSession, `{"resourceGroupId":null}`, "resourceGroupId"},
		{recipe.KindDeployment, `{"openToPublic":false}`, "openToPublic"},
		{recipe.KindModelDeployment, `{"resourceGroupId":"x"}`, "resourceGroupId"},
		{recipe.KindSession, `{"userId":"x"}`, "userId"},
		{recipe.KindSession, `{"kernelGroups":[{"role":"main","mounts":[{"vfolderId":"x"}]}]}`, "kernelGroups.0.mounts.0.vfolderId"},
		{recipe.KindSession, `{"batch":{"startsAt":"2027-01-01T00:00:00Z"}}`, "batch.startsAt"},
		{recipe.KindDeployment, `{"initialRevision":{"callbackUrl":"x"}}`, "initialRevision.callbackUrl"},
		{recipe.KindDeployment, `{"initialRevision":{"runtimeVariantId":"x"}}`, "initialRevision.runtimeVariantId"},
		{recipe.KindModelDeployment, `{"initialRevision":{"revisionPresetId":"x"}}`, "revisionPresetId"},
		{recipe.KindSession, `{"nothing":1}`, "nothing"},
		{recipe.KindSession, `{"SessionType":"BATCH"}`, "SessionType"},
		{recipe.KindSession, `{"replicaCount":1}`, "replicaCount"},
		{recipe.KindDeployment, `{"clusterSize":1}`, "clusterSize"},
		{recipe.KindSession, `{"tier":1,"tier":2}`, "tier"},
		{recipe.KindSession, `{"tier":101}`, "tier"},
		{recipe.KindSession, `{"kernelGroups":[{"role":"sub"}]}`, "main"},
		{recipe.KindSession, `{"resources":[{"slotName":"cpu","quantity":"-1"}]}`, "cpu"},
		{recipe.KindSession, `{"imageId":"x"}`, "UUID"},
		{recipe.KindDeployment, `{"initialRevision":{"resourceOpts":{"other":1}}}`, "other"},
		{recipe.KindDeployment, `[]`, "object"},
	}
	for _, tc := range cases {
		_, err := recipe.Parse(tc.kind, []byte(tc.raw))
		if !errors.Is(err, errcode.InvalidInput) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("Parse(%s, %s) = %v, want a bad request naming %q", tc.kind, tc.raw, err, tc.want)
		}
	}
}

func TestEqual(t *testing.T) {
	cases := []struct {
		kind recipe.Kind
		a, b string
		want bool
	}{
		{
			recipe.KindSession,
			`{"tier":1,"shmem":{"expr":"1g"},"resources":[{"slotName":"cpu","quantity":"2"}]}`,
			`{ "resources": [ {"quantity":"02.00","slotName":"cpu"} ], "shmem": {"expr":"1024m"}, "tier": 1 }`,
			true,
		},
		{
			recipe.KindDeployment,
			`{"strategySettings":{"a":1.0,"b":2},"initialRevision":{"resourceOpts":{"shmem":"1k"}}}`,
			`{"initialRevision":{"resourceOpts":{"shmem":1024}},"strategySettings":{"b":2,"a":1}}`,
			true,
		},
		{recipe.KindSession, `{}`, `{"environ":[]}`, false},
		{recipe.KindSession, `{}`, `{"tier":0}`, false},
	}
	for _, tc := range cases {
		got, err := recipe.Equal(parse(t, tc.kind, tc.a), parse(t, tc.kind, tc.b))
		if err != nil || got != tc.want {
			t.Errorf("Equal(%s, %s) = %v, %v, want %v", tc.a, tc.b, got, err, tc.want)
		}
	}
}
