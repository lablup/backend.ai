package rules

// standardExceptions lists the methods of the entity stores that have the name of a standard
// operation and call no function of internal/store/api/standard. StandardOperation reports an
// entry that is no longer needed.
func standardExceptions() []standardException {
	out := fieldStandardExceptions()
	out = append(out, searchStandardExceptions()...)
	out = append(out, updateStandardExceptions()...)
	out = append(out, lifetimeStandardExceptions()...)
	return append(out, relationStandardExceptions()...)
}

// fieldStandardExceptions lists the rows gated by their owner: standard gates a row by its own id.
func fieldStandardExceptions() []standardException {
	return []standardException{
		{pkg: "artifactrevision", typ: "Store", methods: []string{"Get", "BulkGet"},
			reason: "a revision is read under the READ of its artifact"},
		{pkg: "bootstrapscript", typ: "Store", methods: []string{"Get", "BulkGet", "Purge"},
			reason: "a script is gated by the UPDATE of its owner user"},
		{pkg: "containerregistrynamespacescan", typ: "Store", methods: []string{"Get"},
			reason: "a scan is gated by the READ of its namespace"},
		{pkg: "entitylabel", typ: "Store", methods: []string{"Get", "BulkGet", "Purge", "PartialBulkPurge"},
			reason: "a label is gated by the READ or the UPDATE of its owner entity"},
		{pkg: "errorlog", typ: "Store", methods: []string{"Get", "BulkGet", "Update", "PartialBulkUpdate"},
			reason: "a log is gated by the READ or the UPDATE of its owner user"},
		{pkg: "metricchart", typ: "Store", methods: []string{"Get", "BulkGet", "Update", "Purge", "PartialBulkPurge"},
			reason: "a chart is gated by the READ or the UPDATE of its user"},
		{pkg: "sshkey", typ: "Store", methods: []string{"Get", "BulkGet", "Purge", "PartialBulkPurge"},
			reason: "a key is gated by the READ or the UPDATE of its user"},
		{pkg: "usagebucket", typ: "Store", methods: []string{"BulkGet"},
			reason: "a bucket is read under the READ of its resource group or the global READ"},
	}
}

// searchStandardExceptions lists the reads the store implements itself.
func searchStandardExceptions() []standardException {
	return []standardException{
		{pkg: "artifactrevision", typ: "Store", methods: []string{"GlobalSearch"},
			reason: "gated by the global search operation like standard.GlobalSearch, but implemented directly"},
		{pkg: "auditlog", typ: "Store", methods: []string{"GlobalSearch", "GlobalExport"},
			reason: "the gate and the condition come from the target of the search, and the addresses are masked"},
		{pkg: "entityshare", typ: "Store", methods: []string{"Get"},
			reason: "gated by the id of the row like standard.Get, but implemented directly: it reads from the standby"},
		{pkg: "fairshare", typ: "ops", methods: []string{"GlobalSearch", "BulkGet"},
			reason: "the three fair share stores read by target key, not by a row id, under the resource group"},
		{pkg: "history", typ: "Store", methods: []string{"GlobalSearch"},
			reason: "the gate comes from the targets of the search, and the page is that of the history rows"},
		{pkg: "loginhistory", typ: "Store", methods: []string{"GlobalSearch"},
			reason: "one read serves the scoped search too, and it masks the addresses of the rows"},
		{pkg: "loginsession", typ: "Store", methods: []string{"GlobalSearch"},
			reason: "a request that acts as another user is refused before the read"},
		{pkg: "permission", typ: "Store", methods: []string{"GlobalSearch"},
			reason: "one read serves the scoped search too, and it attaches the fields of the permissions"},
		{pkg: "usagebucket", typ: "Store", methods: []string{"GlobalSearch"},
			reason: "one read serves the scoped search too, with a default order, and it attaches the slots"},
		{pkg: "usertoken", typ: "Store", methods: []string{"GlobalSearch"},
			reason: "a request that acts as another user is refused before the read"},
	}
}

// updateStandardExceptions lists the updates standard.Update cannot declare.
func updateStandardExceptions() []standardException {
	return []standardException{
		{pkg: "artifactregistry", typ: "Store", methods: []string{"Update"},
			reason: "a new credential is a reference that needs its READ"},
		{pkg: "artifactstorage", typ: "Store", methods: []string{"Update"},
			reason: "is_default is a reference that needs the global create"},
		{pkg: "artifactstorage", typ: "Store", methods: []string{"PartialBulkUpdate"},
			reason: "an item with is_default runs as Update, the others as the bulk write of the store"},
		{pkg: "executionenvironment", typ: "Store", methods: []string{"Update"},
			reason: "a credential is a reference that needs its READ"},
		{pkg: "executionenvironment", typ: "Store", methods: []string{"PartialBulkUpdate"},
			reason: "every item runs as Update, because a bulk write has no references"},
		{pkg: "modelcard", typ: "Store", methods: []string{"Update"},
			reason: "a new virtual folder is a reference that needs its READ"},
		{pkg: "resourcegroup", typ: "Store", methods: []string{"Update"},
			reason: "the profile fields need the superadmin"},
		{pkg: "resourcepolicy", typ: "Store", methods: []string{"Update"},
			reason: "the default marks need the superadmin and move from the former holder"},
		{pkg: "sessiontemplate", typ: "Store", methods: []string{"Update"},
			reason: "the resource group, agents, images and virtual folders named are references that need their READ"},
		{pkg: "sshkey", typ: "Store", methods: []string{"Update"},
			reason: "takes no input: it makes the key the default of its user, gated by the user"},
		{pkg: "storagepolicy", typ: "Store", methods: []string{"Update"},
			reason: "the default marks need the superadmin and move from the former holder"},
		{pkg: "storagevolume", typ: "Store", methods: []string{"Update"},
			reason: "the storage group needs the superadmin"},
	}
}

// lifetimeStandardExceptions lists the lifetime requests with rules of the entity.
func lifetimeStandardExceptions() []standardException {
	return []standardException{
		{pkg: "vfolder", typ: "Store",
			methods: []string{"SoftDelete", "Restore", "Purge", "PartialBulkSoftDelete", "PartialBulkRestore", "PartialBulkPurge"},
			reason:  "locks the row to refuse mounts and clones, restores the earlier state and takes purge options"},
		{pkg: "vfolderautomount", typ: "Store",
			methods: []string{"SoftDelete", "Restore", "Purge", "PartialBulkSoftDelete", "PartialBulkRestore", "PartialBulkPurge"},
			reason:  "locks the row, refuses a blocked restore and deletes the row at once on a purge of a deleted one"},
	}
}

// relationStandardExceptions lists the methods of relation stores, which share only the name.
func relationStandardExceptions() []standardException {
	return []standardException{
		{pkg: "containerregistrynamespace", typ: "ProjectStore", methods: []string{"BulkGet"},
			reason: "reads relations by pair and asks both ends"},
		{pkg: "domain", typ: "RegistryStore", methods: []string{"BulkGet"},
			reason: "reads relations by pair and asks both ends"},
		{pkg: "resourcegroup", typ: "RelationStore", methods: []string{"BulkGet"},
			reason: "reads relations by pair and asks both ends"},
		{pkg: "resourcegroup", typ: "StorageVolumeStore", methods: []string{"BulkGet"},
			reason: "reads relations by pair and asks both ends"},
		{pkg: "resourcegroup", typ: "StorageVolumeStore", methods: []string{"Update"},
			reason: "changes the default mark of a relation, gated by both ends"},
		{pkg: "role", typ: "UserStore", methods: []string{"BulkGet"},
			reason: "reads relations by pair and asks both ends"},
	}
}
