package kubernetesenv_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/worker/environment"
	"github.com/lablup/backend.ai/internal/worker/kubernetesenv"
)

type agents struct{}

func (agents) NodeName(context.Context, entity.ExecutionEnvironmentID, entity.AgentID) (string, bool, error) {
	return "", false, nil
}

func (agents) AgentID(context.Context, entity.ExecutionEnvironmentID, string) (entity.AgentID, bool, error) {
	return entity.AgentID{}, false, nil
}

func registration() executionenvironment.Registration {
	address, namespace, key, ca := "https://kube.example.com", "bai", "pool", ""
	gid := int32(1000)
	return executionenvironment.Registration{
		ExecutionEnvironment: executionenvironment.ExecutionEnvironment{
			ID: entity.NewID[entity.ExecutionEnvironmentKind](uuid.Must(uuid.NewV7())), Name: "cluster-a", Kind: executionenvironment.KindKubernetes,
			APIAddress: &address, Namespace: &namespace, CABundle: &ca, DataGID: &gid,
		},
		NodeLabelKey: &key,
		Credential:   &executionenvironment.CredentialMaterial{Kind: executionenvironment.CredentialKindToken, Secret: []byte(`{"token":"t0ken"}`)},
	}
}

func TestTheFactoryBuildsAnEnvironmentThatWatchesAndMakesNoRequest(t *testing.T) {
	f := kubernetesenv.Factory{Agents: agents{}}
	if f.Kind() != executionenvironment.KindKubernetes {
		t.Fatalf("kind = %s", f.Kind())
	}
	env, err := f.Build(t.Context(), registration())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := env.(environment.Watcher); !ok {
		t.Fatal("the environment is not a Watcher")
	}
	if env.Kernels() == nil || env.Networks() == nil {
		t.Fatal("the environment has no kernel or network runtime")
	}
	defer func() {
		if err := env.Close(); err != nil {
			t.Error(err)
		}
	}()
}

func TestAKubernetesEnvironmentPlacesItsReplicas(t *testing.T) {
	env, err := kubernetesenv.Factory{Agents: agents{}}.Build(t.Context(), registration())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := env.Close(); err != nil {
			t.Error(err)
		}
	}()
	if c := env.Capabilities(); c != (executionenvironment.Capabilities{PlacesReplicas: true}) {
		t.Errorf("capabilities = %+v, want the placement of replicas alone", c)
	}
}

func TestTheFactoryRefusesARegistrationWithoutAUsableToken(t *testing.T) {
	f := kubernetesenv.Factory{Agents: agents{}}
	none := registration()
	none.Credential = nil
	basic := registration()
	basic.Credential = &executionenvironment.CredentialMaterial{Kind: "basic", Secret: []byte(`{"password":"p"}`)}
	empty := registration()
	empty.Credential = &executionenvironment.CredentialMaterial{Kind: executionenvironment.CredentialKindToken, Secret: []byte(`{}`)}
	for name, reg := range map[string]executionenvironment.Registration{"no credential": none, "not a token": basic, "no token": empty} {
		if _, err := f.Build(t.Context(), reg); err == nil {
			t.Errorf("%s: the environment was built", name)
		}
	}
	if _, err := (kubernetesenv.Factory{}).Build(t.Context(), registration()); err == nil {
		t.Error("an environment was built without the agent directory")
	}
}
