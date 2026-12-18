// Package usertoken holds the tokens a server issues to a user (BEP-1093): the token format and its
// checks as pure functions, the token as the layers exchange it, the search input and the operations
// the gate decides. A token is a field of its user. The plain token and its hash are never part of
// the token the layers exchange.
package usertoken
