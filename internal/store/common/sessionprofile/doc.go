// Package sessionprofile reads the session profiles that apply to a session, in the transaction
// of the caller, and lists them in the order their values are taken in: the project, the personal
// values of the user, the user, the domain, then the resource group. A target whose resource group
// assignment links a profile gives that one instead of its own. The order is defined here only;
// session.CreateInput.Resolve takes the values.
//
// It also returns the resource policies of the same assignment rows. It decides no permission, does
// not check the state of the targets and translates no database error: the caller does.
package sessionprofile
