// Package recipe holds the form and the checks of the settings a recipe keeps: a part of the
// create input of the kind, used both for the common settings and for the overrides of a run
// configuration. The field names and the value shapes are those of the GraphQL create input.
// A field left out stays apart from an empty value, and only the values given are checked.
//
//   - Parse reads the JSON of a kind strictly, checks it and writes each value in one form.
//   - Marshal and Equal write and compare settings.
//   - Split takes the references out of settings and Join puts them back, so that the store
//     keeps them as foreign keys: no entity id stays in the stored JSON. A reference is named
//     by its path, which names a kernel group by its role, an input by its name and any other
//     list item by its index.
//   - Revision.Check checks the common settings, the inputs, the run configurations and the
//     unsupported devices together, and writes each value in one form. An error names the item.
//   - SplitInputs and JoinInputs do for the inputs what Split and Join do for settings. The
//     device models of a configuration are not written in JSON.
//   - EqualInputs and DeviceCondition.Equal compare without regard to order. The settings of a
//     configuration are compared with Equal: its name, order and device condition are not part.
//   - Suggest orders the combinations of resource group, device and run configuration from facts
//     already read, and keeps those that cannot start with every reason (BEP-1106). A shortage of
//     free resources or of a remaining limit is a wait, and an input still to choose is listed:
//     neither excludes.
package recipe
