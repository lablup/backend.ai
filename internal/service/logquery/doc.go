// Package logqueryservice runs the queries of session logs (Sessions) (BEP-1103). It checks the
// input and the cursor, asks the Authorizer for the decision of the scope and the log data
// sources, and answers that there is no log store: it does not query one yet. It imports
// internal/domain, and reaches the database only through the Authorizer it defines.
//
// The answers of an error come in this order: the input and the cursor (400), the refusal of the
// scope, then the log store.
//
// Deny is the Authorizer that refuses every query.
package logqueryservice
