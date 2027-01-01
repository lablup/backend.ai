// Package sessionpage lists the sessions of a user, a project or a domain that lived in a time,
// page by page from the newest. The stores of the session metric and session log queries decide
// the sessions it lists one by one (pipeline.Candidates). It runs in the transaction of the
// caller and decides no permission.
//
// A session lived between Scope.Since and Scope.Until when it was created until Until and has
// not ended or ended from Since. A nil bound is open.
package sessionpage
