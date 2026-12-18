package kubernetes

// environName is the name of the environ Secret of a kernel.
func environName(kernel string) string { return "env-" + kernel }

// claimName is the name of the ResourceClaim of a kernel.
func claimName(kernel string) string { return "claim-" + kernel }

// pullName is the name of the pull Secret of a registry.
func pullName(registry string) string { return "pull-" + registry }

// policyName is the name of the NetworkPolicy that lets the members of a network connect.
func policyName(network string) string { return "np-" + network }

// sessionPolicyName is the name of the NetworkPolicy that lets the kernels of a session connect.
func sessionPolicyName(session string) string { return "ss-" + session }

// serviceName is the name of the headless Service of a network. It starts with a letter, which
// a Service name needs and an id may not.
func serviceName(network string) string { return "n-" + network }
