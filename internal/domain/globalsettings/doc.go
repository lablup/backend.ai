// Package globalsettings holds the global values (BEP-1108): the values of the whole
// installation that the servers read from the database. They are no entity and no field, and
// have no permission type: every signed-in user reads them and a superadmin updates them. It does not open a transaction or
// run SQL.
package globalsettings
