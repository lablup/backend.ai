// Package resourcepresetstore is the store of the resource preset entity that the API server
// uses. A method runs one operation as one transaction through internal/store/api/pipeline:
// the gate decides, the body reads, calls the rule functions of
// internal/domain/resourcepreset and writes, and the audit record of a write commits with it
// (a read has none). There is no service layer.
//
//   - Create makes the row, its slots (`resource_preset_slots`) and its permission graph node.
//     A preset of a resource group is owned by the group and needs the CREATE in the group; a
//     preset of no resource group is owned by the public scope and needs the global CREATE.
//   - Get, BulkGet, Update, PartialBulkUpdate, Purge and PartialBulkPurge are one line each that
//     calls internal/store/api/standard with resourcePresetRows. An update replaces the slots
//     as a whole. A purge deletes the row at once, and its slots go with it.
//   - Move changes the resource group of a preset and transfers its owner scope in the same
//     transaction. It needs the UPDATE of the preset and the CREATE in the new group (the
//     global CREATE for no group). A name the new group has already is a conflict.
//   - GlobalSearch is a standard.GlobalSearch with resourcePresetRows, a standard.Filler that
//     reads the slots of the page. ScopedSearch (resource groups), PublicSearch (the presets of
//     no resource group) and ListUnderGroups (ResourceGroup.resourcePresets) are
//     pipeline.Read and pipeline.ReadScopeEach types.
//   - GlobalAggregate counts the presets in total and by resource group.
//
// It imports internal/domain and internal/store/common and internal/store/api.
package resourcepresetstore
