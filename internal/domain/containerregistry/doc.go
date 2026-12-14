// Package containerregistry holds the pure rules of the container registry (BEP-1096): the
// entity extensions a registry row selects by name in `type`, the shape of their `settings`,
// the rules of the `namespace` and the credential per entity extension, the credential of a
// registry, and the hash of the webhook secret.
//
//   - Kind is the entity kind of the entity extension registry. Spec is the spec type of the
//     kind: the credential type an entity extension takes, the rule of the namespace and
//     whether it receives webhooks. The built-in entity extensions are the constructors of
//     this package (Docker, Harbor, Harbor2, GitHub, GitLab, ECR, ECRPublic, Local, OCP), and
//     Register declares them on an entityext.Registry with their shapes and query keys
//     (extensions.go).
//   - The settings structs (GitHubSettings, GitLabSettings, ECRSettings, NoSettings) are
//     what an entity extension reads from `settings`; their Rules are the value rules the
//     shape applies.
//   - Validate checks a write of a registry: the settings through the registry of entity
//     extensions, the URL, the namespace, the credential type and the webhook secret.
//   - Credential is the login a registry uses (`credential_id`, none is anonymous access).
//     Its secret is stored through internal/store/common/secretcol.
//   - WebhookSecret is the value a webhook sender sends. Only its SHA-256 hash is stored
//     (`webhook_secret_hash`) and VerifyWebhook compares in constant time.
//
// The background and the table per entity extension are in KNOWLEDGE.md.
package containerregistry
