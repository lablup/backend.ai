package entity

// AppConfigDefinitionKind is the entity kind of an app config definition.
type AppConfigDefinitionKind struct{}

// Type returns "app_config_definition".
func (AppConfigDefinitionKind) Type() Type { return "app_config_definition" }

// AppConfigDefinitionID identifies an app config definition.
type AppConfigDefinitionID = ID[AppConfigDefinitionKind]
