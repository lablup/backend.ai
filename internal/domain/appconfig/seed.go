package appconfig

import (
	"fmt"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// DefinitionSeedResult is the answer of a seed of one definition: the definition, and whether
// the seed made it. A definition that exists is not changed.
type DefinitionSeedResult struct {
	Definition Definition
	Created    bool
}

// AllowListItemSeedInput is one allow list item of a seed file: the definition by its name, the
// scope type and the rank.
type AllowListItemSeedInput struct {
	DefinitionName string
	ScopeType      ScopeType
	Rank           int32
}

// Validate checks the input: the definition name has 1 to MaxNameLength characters and the scope
// type is one of the three.
func (in AllowListItemSeedInput) Validate() error {
	if n := utf8.RuneCountInString(in.DefinitionName); n < 1 || n > MaxNameLength {
		return errcode.NewEntity(AllowListItemType(), errcode.Create, errcode.InvalidInput).
			WithMsg(fmt.Sprintf("definition name has %d characters, the allowed range is 1 to %d", n, MaxNameLength))
	}
	return AllowListItemCreateInput{ScopeType: in.ScopeType}.Validate()
}

// AllowListItemSeedResult is the answer of a seed of one item: the item after the seed, and
// whether the seed made it or changed its rank. An item that equals the seed is neither.
type AllowListItemSeedResult struct {
	Item    AllowListItem
	Created bool
	Changed bool
}
