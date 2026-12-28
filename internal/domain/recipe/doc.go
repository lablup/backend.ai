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
//   - DeploymentSlotRefusal is why a deployment or a model deployment takes neither cuda.shares
//     nor cuda.device: its revision stores the slots as written. Check, Merge and the suggestions
//     ask it. UnmarshalStored does not, so a revision saved with one stays readable.
//   - SplitInputs and JoinInputs do for the inputs what Split and Join do for settings. The
//     device models of a configuration are not written in JSON.
//   - EqualInputs and DeviceCondition.Equal compare without regard to order. The settings of a
//     configuration are compared with Equal: its name, order and device condition are not part.
//   - Suggest orders the combinations of resource group, device and run configuration from facts
//     already read, and keeps those that cannot start with every reason (BEP-1106). A shortage of
//     free resources or of a remaining limit is a wait, and an input still to choose is listed:
//     neither excludes.
//   - Merge makes the settings of one create from the recipe, the inputs and the request.
//   - DeviceMismatch is why the GPU kernels of a configuration do not fit its device
//     condition. A resource group does not take such a configuration.
//   - Settle takes the first suggestion that has what the request names and merges its
//     configuration. The GPU kernels get its device model. It never takes another combination for a named one.
//   - StartInput.Device is the one device model a request names; two are refused.
//
// Merge takes the first value in the order request, user input, run configuration, input
// default, common settings. Environment variables merge per name and mounts per mount
// destination; any other list is replaced as a whole. The value of an input replaces only its
// own item of presetValues. A number is written in its shortest decimal form and a boolean as
// true or false.
//
//   - Kernel groups replace clusterSize, imageId and resources of a lower layer. Over kernel
//     groups, a layer that writes one of the three without kernelGroups is rejected. The other
//     top level values go to every group.
//   - deviceModelId is written by the request only. Over kernel groups it goes to those that
//     request a GPU.
//   - A strategy that differs from one below drops the strategySettings there, and a session type other than
//     BATCH drops the batch setting below it, unless the same layer writes them.
//   - A vfolder input whose destination is that of the model mount of the recipe sets the model
//     folder. A mount that ends with no folder is left out.
//   - A deleted reference left in the result is rejected.
package recipe
