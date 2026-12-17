package app

// schemaInputExclusions lists the fields of the filter and order inputs that the API rejects
// today, by entity, one function and file for each entity. A key is "gql" or "rest", the input
// type and the path of a field; a path that stops at an object field lists every field below it.
//
// An entity story takes its lines out of its own file when its API accepts the field.
func schemaInputExclusions() map[string][]string {
	return map[string][]string{
		"Agent":                  agentExclusions(),
		"AgentResource":          agentResourceExclusions(),
		"AppConfigAllowListItem": appConfigAllowListItemExclusions(),
		"AppConfigDefinition":    appConfigDefinitionExclusions(),
		"AppConfigFragment":      appConfigFragmentExclusions(),
		"Artifact":               artifactExclusions(),
		"ArtifactRegistry":       artifactRegistryExclusions(),
		"Image":                  imageExclusions(),
		"MetricPreset":           metricPresetExclusions(),
		"MetricPresetCategory":   metricPresetCategoryExclusions(),
		"NotificationRule":       notificationRuleExclusions(),
		"Project":                projectExclusions(),
		"ResourceGroup":          resourceGroupExclusions(),
		"ResourcePolicy":         resourcePolicyExclusions(),
		"Role":                   roleExclusions(),
		"Session":                sessionExclusions(),
		"SessionGroup":           sessionGroupExclusions(),
		"SessionTemplate":        sessionTemplateExclusions(),
		"User":                   userExclusions(),
	}
}
