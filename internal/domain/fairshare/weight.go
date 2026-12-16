package fairshare

import (
	"fmt"
	"math/big"
	"strings"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// MaxBulkItems is the most weights one atomic bulk upsert takes.
const MaxBulkItems = 100

// maxWeightIntegerDigits is the integer digits of the weight column, numeric(10,4).
const maxWeightIntegerDigits = 6

// ValidateWeight checks a weight: a decimal number more than 0 that fits numeric(10,4). The
// calculation divides by it. A nil weight uses the default weight of the scheduling profile.
func ValidateWeight(t entity.Type, w *query.Decimal) error {
	if w == nil {
		return nil
	}
	invalid := func(msg string) error {
		return errcode.NewField(t, "weight", errcode.Update, errcode.InvalidInput).WithMsg(msg)
	}
	r, ok := new(big.Rat).SetString(string(*w))
	switch {
	case !ok || !w.Valid():
		return invalid(fmt.Sprintf("weight %q is not a decimal number", string(*w)))
	case r.Sign() <= 0:
		return invalid("weight must be more than 0")
	}
	integer, _, _ := strings.Cut(strings.TrimPrefix(string(*w), "-"), ".")
	if len(strings.TrimLeft(integer, "0")) > maxWeightIntegerDigits {
		return invalid(fmt.Sprintf("weight has more than %d integer digits", maxWeightIntegerDigits))
	}
	return nil
}

// UpsertDomainWeight is the input of the weight of a domain.
type UpsertDomainWeight struct {
	ResourceGroupID entity.ResourceGroupID
	DomainID        entity.DomainID
	Weight          *query.Decimal
}

// DomainWeightItem is the weight of one domain of a bulk upsert.
type DomainWeightItem struct {
	DomainID entity.DomainID
	Weight   *query.Decimal
}

// BulkUpsertDomainWeights is the input of the weights of several domains of one resource group.
type BulkUpsertDomainWeights struct {
	ResourceGroupID entity.ResourceGroupID
	Items           []DomainWeightItem
}

// UpsertProjectWeight is the input of the weight of a project.
type UpsertProjectWeight struct {
	ResourceGroupID entity.ResourceGroupID
	ProjectID       entity.ProjectID
	Weight          *query.Decimal
}

// ProjectWeightItem is the weight of one project of a bulk upsert.
type ProjectWeightItem struct {
	ProjectID entity.ProjectID
	Weight    *query.Decimal
}

// BulkUpsertProjectWeights is the input of the weights of several projects of one resource group.
type BulkUpsertProjectWeights struct {
	ResourceGroupID entity.ResourceGroupID
	Items           []ProjectWeightItem
}

// UpsertUserWeight is the input of the weight of a user in a project.
type UpsertUserWeight struct {
	ResourceGroupID entity.ResourceGroupID
	UserID          entity.UserID
	ProjectID       entity.ProjectID
	Weight          *query.Decimal
}

// UserWeightItem is the weight of one user of a bulk upsert.
type UserWeightItem struct {
	UserID    entity.UserID
	ProjectID entity.ProjectID
	Weight    *query.Decimal
}

// BulkUpsertUserWeights is the input of the weights of several users of one resource group.
type BulkUpsertUserWeights struct {
	ResourceGroupID entity.ResourceGroupID
	Items           []UserWeightItem
}

func invalidItems(t entity.Type, msg string) error {
	return errcode.NewEntity(t, errcode.Update, errcode.InvalidInput).WithMsg(msg)
}

func checkCount(t entity.Type, n int) error {
	if n == 0 || n > MaxBulkItems {
		return invalidItems(t, fmt.Sprintf("a bulk upsert takes 1 to %d weights", MaxBulkItems))
	}
	return nil
}

func checkResourceGroup(t entity.Type, id entity.ResourceGroupID) error {
	if id.UUID() == uuid.Nil {
		return invalidItems(t, "the resource group is empty")
	}
	return nil
}

// Validate checks the input.
func (in UpsertDomainWeight) Validate() error {
	t := DomainShareType()
	if err := checkResourceGroup(t, in.ResourceGroupID); err != nil {
		return err
	}
	if in.DomainID.UUID() == uuid.Nil {
		return invalidItems(t, "the domain is empty")
	}
	return ValidateWeight(t, in.Weight)
}

// Validate checks the input: one to MaxBulkItems weights, a domain at most once.
func (in BulkUpsertDomainWeights) Validate() error {
	t := DomainShareType()
	if err := checkResourceGroup(t, in.ResourceGroupID); err != nil {
		return err
	}
	if err := checkCount(t, len(in.Items)); err != nil {
		return err
	}
	seen := make(map[entity.DomainID]bool, len(in.Items))
	for _, it := range in.Items {
		switch {
		case it.DomainID.UUID() == uuid.Nil:
			return invalidItems(t, "the domain is empty")
		case seen[it.DomainID]:
			return invalidItems(t, "a domain is named twice")
		}
		seen[it.DomainID] = true
		if err := ValidateWeight(t, it.Weight); err != nil {
			return err
		}
	}
	return nil
}

// Validate checks the input.
func (in UpsertProjectWeight) Validate() error {
	t := ProjectShareType()
	if err := checkResourceGroup(t, in.ResourceGroupID); err != nil {
		return err
	}
	if in.ProjectID.UUID() == uuid.Nil {
		return invalidItems(t, "the project is empty")
	}
	return ValidateWeight(t, in.Weight)
}

// Validate checks the input: one to MaxBulkItems weights, a project at most once.
func (in BulkUpsertProjectWeights) Validate() error {
	t := ProjectShareType()
	if err := checkResourceGroup(t, in.ResourceGroupID); err != nil {
		return err
	}
	if err := checkCount(t, len(in.Items)); err != nil {
		return err
	}
	seen := make(map[entity.ProjectID]bool, len(in.Items))
	for _, it := range in.Items {
		switch {
		case it.ProjectID.UUID() == uuid.Nil:
			return invalidItems(t, "the project is empty")
		case seen[it.ProjectID]:
			return invalidItems(t, "a project is named twice")
		}
		seen[it.ProjectID] = true
		if err := ValidateWeight(t, it.Weight); err != nil {
			return err
		}
	}
	return nil
}

// Validate checks the input.
func (in UpsertUserWeight) Validate() error {
	t := UserShareType()
	if err := checkResourceGroup(t, in.ResourceGroupID); err != nil {
		return err
	}
	if in.UserID.UUID() == uuid.Nil || in.ProjectID.UUID() == uuid.Nil {
		return invalidItems(t, "the user and the project are required")
	}
	return ValidateWeight(t, in.Weight)
}

// Validate checks the input: one to MaxBulkItems weights, a user and project pair at most once.
func (in BulkUpsertUserWeights) Validate() error {
	t := UserShareType()
	if err := checkResourceGroup(t, in.ResourceGroupID); err != nil {
		return err
	}
	if err := checkCount(t, len(in.Items)); err != nil {
		return err
	}
	type pair struct {
		u entity.UserID
		p entity.ProjectID
	}
	seen := make(map[pair]bool, len(in.Items))
	for _, it := range in.Items {
		k := pair{it.UserID, it.ProjectID}
		switch {
		case it.UserID.UUID() == uuid.Nil || it.ProjectID.UUID() == uuid.Nil:
			return invalidItems(t, "the user and the project are required")
		case seen[k]:
			return invalidItems(t, "a user is named twice in a project")
		}
		seen[k] = true
		if err := ValidateWeight(t, it.Weight); err != nil {
			return err
		}
	}
	return nil
}
