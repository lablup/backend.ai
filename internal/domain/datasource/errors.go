package datasource

import "fmt"

// SecretError is a secret of a data source that could not be decrypted: the row was read. Its
// message holds no secret and no key.
type SecretError struct {
	// Name is the name of the data source.
	Name string
	Err  error
}

func (e *SecretError) Error() string {
	return fmt.Sprintf("data source %s: the secret cannot be read: %v", e.Name, e.Err)
}

// Unwrap returns Err.
func (e *SecretError) Unwrap() error { return e.Err }
