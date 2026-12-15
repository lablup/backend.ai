package entity

// AppConfigAllowListItemKind is the entity kind of an app config allow list item.
type AppConfigAllowListItemKind struct{}

// Type returns "app_config_allow_list".
func (AppConfigAllowListItemKind) Type() Type { return "app_config_allow_list" }

// AppConfigAllowListItemID identifies an app config allow list item.
type AppConfigAllowListItemID = ID[AppConfigAllowListItemKind]
