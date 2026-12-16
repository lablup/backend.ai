// Package sessiontemplateapi holds what the REST handler and the GraphQL resolvers of the
// session template share: the operations they call (Ops), Apply, which fills a session
// create with the values of a template, and WithTemplates, the session Ops whose create reads
// the template of a request with the READ of the acting user and applies it.
package sessiontemplateapi
