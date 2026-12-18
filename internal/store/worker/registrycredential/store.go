package workerregistrycredential

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/containerregistry"
	"github.com/lablup/backend.ai/internal/domain/credential"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/store/common/schema"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
	"github.com/lablup/backend.ai/internal/store/worker/registrycredential/internal/sqlgen"
)

// tokenUser is the user name of a token credential that has none.
const tokenUser = "token"

// Store reads the logins of the container registries. Build it with New.
type Store struct {
	pool   *pgxpool.Pool
	q      *sqlgen.Queries
	secret *secretcol.Column
}

// New returns a Store on the primary pool. secrets decrypts the secret of the credentials.
func New(pool *pgxpool.Pool, secrets *secret.Pool) (*Store, error) {
	if pool == nil {
		return nil, errors.New("worker registry credential store: pool is required")
	}
	col, err := secretcol.New(secrets, schema.CredentialsSecret)
	if err != nil {
		return nil, fmt.Errorf("worker registry credential store: %w", err)
	}
	return &Store{pool: pool, q: sqlgen.New(), secret: col}, nil
}

type settings struct {
	Username string `json:"username"`
}

type secretBody struct {
	Password string `json:"password"`
	Token    string `json:"token"`
}

// Login returns the access values of the registry, false for a registry that has no login.
func (s *Store) Login(ctx context.Context, id entity.ContainerRegistryID) (containerregistry.Login, bool, error) {
	rows, err := s.q.RegistryLogin(ctx, s.pool, id)
	if err != nil {
		return containerregistry.Login{}, false, fmt.Errorf("read the login of the registry %s: %w", id.UUID(), err)
	}
	if len(rows) == 0 {
		return containerregistry.Login{}, false, nil
	}
	r := rows[0]
	plain, err := s.secret.Decrypt(ctx, r.CredentialSecret)
	if err != nil {
		return containerregistry.Login{}, false, fmt.Errorf("decrypt the login of the registry %s: %w", id.UUID(), err)
	}
	l, err := parse(r.CredentialKind, r.CredentialSettings, []byte(plain))
	if err != nil {
		return containerregistry.Login{}, false, fmt.Errorf("the login of the registry %s: %w", id.UUID(), err)
	}
	host, err := hostOf(r.Url)
	if err != nil {
		return containerregistry.Login{}, false, fmt.Errorf("the registry %s: %w", id.UUID(), err)
	}
	l.Host = host
	return l, true, nil
}

func parse(kind string, rawSettings, rawSecret []byte) (containerregistry.Login, error) {
	var st settings
	var sec secretBody
	if len(rawSettings) > 0 {
		if err := json.Unmarshal(rawSettings, &st); err != nil {
			return containerregistry.Login{}, fmt.Errorf("read the settings: %w", err)
		}
	}
	if err := json.Unmarshal(rawSecret, &sec); err != nil {
		return containerregistry.Login{}, errors.New("read the secret")
	}
	switch kind {
	case credential.KindBasic:
		if sec.Password == "" {
			return containerregistry.Login{}, errors.New("the password of the basic credential is empty")
		}
		return containerregistry.Login{Username: st.Username, Password: sec.Password}, nil
	case credential.KindToken:
		user := st.Username
		if user == "" {
			user = tokenUser
		}
		if sec.Token == "" {
			return containerregistry.Login{}, errors.New("the token of the token credential is empty")
		}
		return containerregistry.Login{Username: user, Password: sec.Token}, nil
	}
	return containerregistry.Login{}, fmt.Errorf("the credential kind %q is not a login", kind)
}

// hostOf returns the host of the URL of a registry, and the whole URL when it has no host.
func hostOf(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("parse the URL: %w", err)
	}
	if u.Host == "" {
		return raw, nil
	}
	return u.Host, nil
}
