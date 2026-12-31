package recipe_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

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
	// A session create takes any number of mounts and slots, and empty resources beside
	// kernelGroups.
	var mounts, slots []string
	for i := range 65 {
		mounts = append(mounts, "{}")
		slots = append(slots, fmt.Sprintf(`{"slotName":"s%d","quantity":"1"}`, i))
	}
	parse(t, recipe.KindSession, `{"mounts":[`+strings.Join(mounts, ",")+`],"resources":[`+strings.Join(slots, ",")+`]}`)
	parse(t, recipe.KindSession, `{"resources":[],"kernelGroups":[{"role":"main"}]}`)
	parse(t, recipe.KindDeployment, `{"strategySettings":{"step_weight":10},"initialRevision":{"environ":{"a-b":""}}}`)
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
		{recipe.KindSession, `{"deviceModelId":"x"}`, "deviceModelId"},
		{recipe.KindSession, `{"kernelGroups":[{"role":"main","deviceModelId":"x"}]}`, "kernelGroups.0.deviceModelId"},
		{recipe.KindSession, `{"kernelGroups":[{"role":"main","mounts":[{"vfolderId":"x"}]}]}`, "kernelGroups.0.mounts.0.vfolderId"},
		{recipe.KindSession, `{"batch":{"startsAt":"2027-01-01T00:00:00Z"}}`, "batch.startsAt"},
		{recipe.KindDeployment, `{"initialRevision":{"callbackUrl":"x"}}`, "initialRevision.callbackUrl"},
		{recipe.KindDeployment, `{"initialRevision":{"deviceModelId":"x"}}`, "initialRevision.deviceModelId"},
		{recipe.KindModelDeployment, `{"initialRevision":{"deviceModelId":"x"}}`, "initialRevision.deviceModelId"},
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
		{recipe.KindDeployment, `{"initialRevision":{"resourceOpts":{"shmem":1024}}}`, "resourceOpts"},
		{recipe.KindDeployment, `{"initialRevision":{"environ":{"A":null}}}`, "environ"},
		{recipe.KindSession, `{"environ":[{"key":"A"}]}`, "no value"},
		{recipe.KindSession, `{"mounts":[{"mountPermission":"NONE"}]}`, "mountPermission"},
		{recipe.KindDeployment, `{"initialRevision":{"mounts":[{"mountPermission":"NONE"}]}}`, "mountPermission"},
		{recipe.KindModelDeployment, `{"initialRevision":{"modelMountConfig":{"permission":"NONE"}}}`, "permission"},
		{recipe.KindModelDeployment, `{"initialRevision":{"modelMountConfig":{"mountDestination":"models"}}}`, "absolute"},
		{recipe.KindDeployment, `{"initialRevision":{"healthCheck":{"interval":0}}}`, "interval"},
		{recipe.KindDeployment, `{"initialRevision":{"healthCheck":{"maxWaitTime":0}}}`, "maxWaitTime"},
		{recipe.KindDeployment, `{"initialRevision":{"healthCheck":{"initialDelay":-1}}}`, "initialDelay"},
		{recipe.KindDeployment, `{"initialRevision":{"healthCheck":{"maxRetries":0}}}`, "maxRetries"},
		{recipe.KindDeployment, `{"initialRevision":{"healthCheck":{"expectedStatusCode":100}}}`, "expectedStatusCode"},
		{recipe.KindDeployment, `{"initialRevision":{"healthCheck":{"path":""}}}`, "path"},
		{recipe.KindDeployment, `{"initialRevision":{"metricsEndpoint":{"path":""}}}`, "path"},
		{recipe.KindDeployment, `{"initialRevision":{"ports":[],"healthCheck":{"port":80}}}`, "not in ports"},
		{recipe.KindSession, `{"preopenPorts":[2000]}`, "reserved"},
		{recipe.KindSession, `{"preopenPorts":[2001]}`, "reserved"},
		{recipe.KindSession, `{"preopenPorts":[2200]}`, "reserved"},
		{recipe.KindSession, `{"preopenPorts":[7681]}`, "reserved"},
		{recipe.KindSession, `{"shmem":{"expr":"1k"},"resources":[{"slotName":"mem","quantity":"1024"}]}`, "shmem"},
		{recipe.KindDeployment, `{"strategy":"other"}`, "strategy"},
		{recipe.KindDeployment, `{"strategy":"canary","strategySettings":{"max_surge":{"count":1}}}`, "strategySettings"},
		{recipe.KindDeployment, `{"strategy":"rolling","strategySettings":{"max_surge":{"count":0}}}`, "strategySettings"},
		{recipe.KindDeployment, `{"strategy":"rolling","strategySettings":{"max_surge":{"percent":2}}}`, "strategySettings"},
		{recipe.KindDeployment, `{"strategy":"blue_green","strategySettings":{"auto_promote":null}}`, "strategySettings"},
		{recipe.KindDeployment, `{"strategySettings":{"step_weight":0}}`, "strategySettings"},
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
			`{"strategy":"canary","strategySettings":{"step_weight":1e1,"step_interval_seconds":2},"initialRevision":{"resourceOpts":{"shmem":"1k"}}}`,
			`{"initialRevision":{"resourceOpts":{"shmem":"1024"}},"strategySettings":{"step_interval_seconds":2,"step_weight":10},"strategy":"canary"}`,
			true,
		},
		{
			recipe.KindSession,
			`{"resources":[{"slotName":"mem","quantity":"1"},{"slotName":"cpu","quantity":"1"}],"environ":[{"key":"B","value":""},{"key":"A","value":"a"}]}`,
			`{"environ":[{"key":"A","value":"a"},{"key":"B","value":""}],"resources":[{"slotName":"cpu","quantity":"1"},{"slotName":"mem","quantity":"1"}]}`,
			true,
		},
		{recipe.KindSession, `{"preopenPorts":[1,2]}`, `{"preopenPorts":[2,1]}`, false},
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

// The database writes a number its own way and keeps its value.
func TestEqualComparesTheValuesOfNumbers(t *testing.T) {
	definition := func(number string) recipe.Settings {
		return parse(t, recipe.KindModelDeployment, `{"initialRevision":{"modelDefinition":{"n":`+number+`}}}`)
	}
	for _, c := range []struct {
		a, b string
		same bool
	}{
		{"1e21", "1000000000000000000000", true},
		{"-1.5e22", "-15000000000000000000000", true},
		{"-0", "0", true},
		{"1e-7", "0.0000001", true},
		{"12345678901234567890", "12345678901234567891", false},
		{"10", "1", false},
		{"-1", "1", false},
	} {
		same, err := recipe.Equal(definition(c.a), definition(c.b))
		if err != nil || same != c.same {
			t.Errorf("Equal(%s, %s) = %v, %v", c.a, c.b, same, err)
		}
	}
}

// The group of an app of a session is a reference of the recipe.
func TestParseSessionIngressFrontends(t *testing.T) {
	group := "0192a1b2-0000-7000-8000-000000000001"
	settings := parse(t, recipe.KindSession, `{"ingressFrontends":[{"appName":"web","ingressGatewayGroupId":"`+group+`"}]}`)
	stored, refs := recipe.Split(settings)
	require.Len(t, refs, 1)
	require.Equal(t, "ingressFrontends.0.ingressGatewayGroupId", refs[0].Path)
	require.Equal(t, recipe.ReferenceIngressGatewayGroup, refs[0].Kind)
	joined, err := recipe.Join(stored, refs)
	require.NoError(t, err)
	equal, err := recipe.Equal(settings, joined)
	require.NoError(t, err)
	require.True(t, equal)

	item := func(app string) string { return `{"appName":"` + app + `","ingressGatewayGroupId":"` + group + `"}` }
	for name, raw := range map[string]string{
		"no app name":        `{"ingressFrontends":[{"ingressGatewayGroupId":"` + group + `"}]}`,
		"no group":           `{"ingressFrontends":[{"appName":"web"}]}`,
		"a long app name":    `{"ingressFrontends":[` + item(strings.Repeat("a", 257)) + `]}`,
		"an app named twice": `{"ingressFrontends":[` + item("web") + `,` + item("web") + `]}`,
	} {
		_, err := recipe.Parse(recipe.KindSession, []byte(raw))
		require.Error(t, err, name)
	}
}
