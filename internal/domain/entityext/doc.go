// Package entityext is the entity-agnostic part of BEP-1096: the entity extension an entity
// row selects by name (a container registry `type` of `docker` or `harbor`, a notification
// channel of `email` or `webhook`).
//
//   - Registry[S] holds the entity extensions of one entity kind (Kind). The code registers
//     them (Register); the database keeps only the enabled state an operator set
//     (`entity_extensions`, State), which Apply and Set put in memory. S is the spec type of
//     the kind: data the entity package reads, not methods.
//   - Extension is one entity extension: its Name, the Shape of its `settings` and of its
//     optional `secret`, its QueryKeys, its Spec and whether an operator may disable it.
//   - NewShape builds a Shape from a Go struct: the JSON Schema (type, required, `description`,
//     `default`, `enum`) and the validation of a value, which names the field path of each
//     error and rejects an unknown field.
//   - Settings is the typed jsonb of `settings`: an object of at most MaxSettingsSize bytes
//     that an entity extension decodes into its struct (DecodeSettings).
//   - QueryKey declares a `settings` key that accepts an equality condition (string, integer
//     or boolean, at most MaxQueryKeys). Registry.CheckQuery accepts a condition on declared
//     keys only.
//   - The operations of the enabled state (EnableOperation, DisableOperation,
//     ListAllOperation) are decided on the entity type EntityType: the enable and the disable
//     are superadmin operations and the list is a global operation.
//
// A disabled entity extension is left out of Registry.List(false), a write with one is invalid
// input (Registry.CheckChange), and an entity extension that cannot be disabled
// (CannotDisable) rejects a disable (Registry.CheckSwitch).
//
// A secret is not part of `settings`: an entity extension that takes secrets has a Shape for
// it, and the store encrypts the whole value through internal/domain/secret.
package entityext
