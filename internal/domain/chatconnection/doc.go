// Package chatconnection is the connection of the chat of a user to an OpenAI compatible
// endpoint (BEP-1109): its types, the input rules and the operations. A connection is a field of
// its user and only that user reaches it.
//
// The input rules:
//
//   - name: 1 to 64 characters. It is unique within the user.
//   - base_url: an http or https address with a host, at most 2048 characters. The trailing `/`
//     is removed. A space, user information, a query, a fragment, an empty port and a port
//     outside 1 to 65535 are refused.
//   - api_key: optional, 1 to 8192 bytes. It does not begin with the marker of a stored secret.
//   - model: optional, at most 256 characters. An empty one is no model.
//
// No error message holds the input.
package chatconnection
