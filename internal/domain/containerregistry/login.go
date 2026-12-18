package containerregistry

// Login is the access values of a container registry: the host of its URL (the whole URL when
// it has no host), the user name and the password or token. A runtime builds the format it
// pulls an image with from it.
type Login struct {
	Host     string
	Username string
	Password string
}
