package network_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/domain/query"
)

func TestCreateInputChecksTheName(t *testing.T) {
	for name, want := range map[string]bool{"": false, "n": true, strings.Repeat("가", network.MaxNameLength): true, strings.Repeat("가", network.MaxNameLength+1): false} {
		err := network.CreateInput{Name: name}.Validate()
		if (err == nil) != want || (err != nil && !errors.Is(err, errcode.InvalidInput)) {
			t.Errorf("name of %d characters: %v, want ok %v", len([]rune(name)), err, want)
		}
	}
}

func TestUpdateInputNeedsAField(t *testing.T) {
	if err := (network.UpdateInput{}).Validate(); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("empty update: %v, want invalid input", err)
	}
	empty := ""
	if err := (network.UpdateInput{Name: &empty}).Validate(); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("empty name: %v, want invalid input", err)
	}
	name := "n"
	if err := (network.UpdateInput{Name: &name}).Validate(); err != nil {
		t.Errorf("a name: %v", err)
	}
}

func TestCheckUpdatableRefusesARequestedPurge(t *testing.T) {
	if err := network.CheckUpdatable(network.NoRequest); err != nil {
		t.Errorf("no request: %v", err)
	}
	if err := network.CheckUpdatable(network.DesiredPurged); !errors.Is(err, errcode.Conflict) {
		t.Errorf("purge requested: %v, want conflict", err)
	}
}

func TestValidateBulkIDs(t *testing.T) {
	id := entity.NewID[entity.NetworkKind](uuid.Must(uuid.NewV7()))
	if err := network.ValidateBulkIDs(errcode.Purge, nil); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("no id: %v", err)
	}
	if err := network.ValidateBulkIDs(errcode.Purge, []entity.NetworkID{id, id}); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("an id twice: %v", err)
	}
	if err := network.ValidateBulkIDs(errcode.Purge, []entity.NetworkID{id}); err != nil {
		t.Errorf("one id: %v", err)
	}
}

func TestHasStateLooksIntoNestedFilters(t *testing.T) {
	ready := network.StateReady
	named := network.Filter{State: &query.EnumFilter[network.State]{Equals: &ready}}
	nested := network.Filter{Not: []network.Filter{{And: []network.Filter{named}}}}
	if (network.Filter{}).HasState() || !nested.HasState() {
		t.Error("HasState does not follow the nested filters")
	}
}

func TestTheAllowedScopeIsIsolatedOrProject(t *testing.T) {
	if got := (network.CreateInput{Name: "n"}).Scope(); got != network.AllowedIsolated {
		t.Errorf("default scope = %q, want isolated", got)
	}
	for scope, valid := range map[network.AllowedScope]bool{network.AllowedIsolated: true, network.AllowedProject: true, "": false, "domain": false, "PROJECT": false} {
		create := network.CreateInput{Name: "n", AllowedScope: &scope}
		update := network.UpdateInput{AllowedScope: &scope}
		for name, err := range map[string]error{"create": create.Validate(), "update": update.Validate()} {
			if (err == nil) != valid || (err != nil && !errors.Is(err, errcode.InvalidInput)) {
				t.Errorf("%s with the scope %q: %v, want ok %v", name, scope, err, valid)
			}
		}
	}
	scope := network.AllowedProject
	if (network.UpdateInput{AllowedScope: &scope}).IsEmpty() {
		t.Error("an update of the scope only is empty")
	}
}
