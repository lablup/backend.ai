package entity

// AppConfigFragmentKind is the entity kind of an app config fragment.
type AppConfigFragmentKind struct{}

// Type returns "app_config_fragment".
func (AppConfigFragmentKind) Type() Type { return "app_config_fragment" }

// AppConfigFragmentID identifies an app config fragment.
type AppConfigFragmentID = ID[AppConfigFragmentKind]
