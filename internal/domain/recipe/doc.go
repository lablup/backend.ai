// Package recipe holds the form and the checks of the settings a recipe keeps: a part of the
// create input of the kind, used both for the common settings and for the overrides of a run
// configuration. The field names and the value shapes are those of the GraphQL create input.
// A field left out stays apart from an empty value, and only the values given are checked.
//
//   - Parse reads the JSON of a kind strictly, checks it and writes each value in one form.
//   - Marshal and Equal write and compare settings.
//   - Split takes the references out of settings and Join puts them back, so that the store
//     keeps them as foreign keys: no entity id stays in the stored JSON. A reference is named
//     by its path, which names a kernel group by its role and any other list item by its index.
package recipe
