package kubernetes

import (
	"encoding/base64"
	"encoding/json"
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/containerregistry"
)

// dockerHubKey is the key the kubelet matches for an image of `docker.io`; the hosts that name
// Docker Hub map to it.
const dockerHubKey = "https://index.docker.io/v1/"

type dockerLogin struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Auth     string `json:"auth"`
}

type dockerConfig struct {
	Auths map[string]dockerLogin `json:"auths"`
}

// dockerConfigJSON returns the `.dockerconfigjson` of the login: one entry keyed by the host of
// the registry, or by `https://index.docker.io/v1/` for Docker Hub (`registry-1.docker.io`,
// `index.docker.io`, `docker.io`).
func dockerConfigJSON(l containerregistry.Login) ([]byte, error) {
	key := l.Host
	switch l.Host {
	case "registry-1.docker.io", "index.docker.io", "docker.io":
		key = dockerHubKey
	}
	entry := dockerLogin{
		Username: l.Username,
		Password: l.Password,
		Auth:     base64.StdEncoding.EncodeToString([]byte(l.Username + ":" + l.Password)),
	}
	out, err := json.Marshal(dockerConfig{Auths: map[string]dockerLogin{key: entry}})
	if err != nil {
		return nil, fmt.Errorf("encode the login: %w", err)
	}
	return out, nil
}
