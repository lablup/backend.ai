package entity

// BootstrapScriptKind is the field kind of a row of bootstrap_scripts. The owner of a row is
// the user whose script it is.
type BootstrapScriptKind struct{}

// FieldType returns "bootstrap_script".
func (BootstrapScriptKind) FieldType() Type { return "bootstrap_script" }

// BootstrapScriptID identifies a row of bootstrap_scripts.
type BootstrapScriptID = FieldID[BootstrapScriptKind]

// BootstrapScriptRevisionKind is the field kind of a row of bootstrap_script_revisions. The
// owner of a row is the script.
type BootstrapScriptRevisionKind struct{}

// FieldType returns "bootstrap_script_revision".
func (BootstrapScriptRevisionKind) FieldType() Type { return "bootstrap_script_revision" }

// BootstrapScriptRevisionID identifies a row of bootstrap_script_revisions.
type BootstrapScriptRevisionID = FieldID[BootstrapScriptRevisionKind]
