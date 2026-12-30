// Package servicedef reads the service definitions of an image and builds the command and the
// environment variables of an app by the rules of the kernel runner of main
// (src/ai/backend/kernel/service.py, and the Jupyter cookie arguments of kernel/base.py).
//
// It starts no process and runs no prepare action: the caller runs each action through Runner.
// Image service definitions are written in the legacy syntax, ${{ var }} and {var}; the custom
// delimiters of a model service are not read. An error carries names, never a value: a value may
// hold a token. Unlike main, the arguments and the environment variables of a request are not
// templates: they go in as given.
package servicedef
