package executionenvironment

import (
	"fmt"
	"math"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// MaxNameLength is the length limit of a name and of a namespace, the size of a DNS label.
const MaxNameLength = 63

// MaxBulkItems is the number of items a bulk operation takes at most.
const MaxBulkItems = 100

// MaxAddressLength is the length limit of the kube API address.
const MaxAddressLength = 2048

// MaxCABundleLength is the length limit of the CA bundle, in bytes.
const MaxCABundleLength = 65536

// MaxNodeLabelKeyLength is the length limit of the node label key: a prefix of 253 characters,
// a slash and a name of 63.
const MaxNodeLabelKeyLength = 317

// Kind is the kind of an execution environment: which runtime runs its kernels.
type Kind string

// The kinds. Fake is for tests and local runs.
const (
	KindKubernetes Kind = "kubernetes"
	KindFake       Kind = "fake"
)

// Kinds returns every kind.
func Kinds() []Kind { return []Kind{KindKubernetes, KindFake} }

// Valid reports whether k is a kind.
func (k Kind) Valid() bool { return k == KindKubernetes || k == KindFake }

// ExecutionEnvironment is an execution environment as the layers exchange it. CredentialID
// names the credential that holds the token; the token is never part of it.
type ExecutionEnvironment struct {
	ID           entity.ExecutionEnvironmentID
	Name         string
	Kind         Kind
	APIAddress   *string
	CABundle     *string
	CredentialID *entity.CredentialID
	Namespace    *string
	DataGID      *int32
	// NodeLabelKey is the key of the node labels whose values the resource groups select. nil for
	// a kind without node labels.
	NodeLabelKey *string
	Settings
	CreatedAt time.Time
	UpdatedAt time.Time
}

// CredentialKindToken is the kind of the credential that holds the token of a cluster. The
// credential domain declares it; this package does not import that one.
const CredentialKindToken = "token"

// Type is the entity type of an execution environment.
func Type() entity.Type { return entity.ExecutionEnvironmentKind{}.Type() }

// LeaseName is the name of the lease of an environment in the `leases` table: the worker that
// holds it runs the watch and the node report of the environment.
func LeaseName(id entity.ExecutionEnvironmentID) string { return LeasePrefix + id.String() }

// LeasePrefix starts the lease name of every environment.
const LeasePrefix = "execution_environment:"

// ParseLeaseName returns the environment a lease name of LeaseName names.
func ParseLeaseName(name string) (entity.ExecutionEnvironmentID, error) {
	text, ok := strings.CutPrefix(name, LeasePrefix)
	if !ok {
		return entity.ExecutionEnvironmentID{}, fmt.Errorf("%q is not the lease of an execution environment", name)
	}
	id, err := uuid.Parse(text)
	if err != nil {
		return entity.ExecutionEnvironmentID{}, fmt.Errorf("the lease %q does not name an execution environment: %w", name, err)
	}
	return entity.NewID[entity.ExecutionEnvironmentKind](id), nil
}

// ClusterAgentName is the name of the agent that stands for the node of a cluster: the name of
// the environment and the name of the node.
func ClusterAgentName(environment, node string) string { return environment + "_" + node }

// CreateInput is the input of a create.
type CreateInput struct {
	Name         string
	Kind         Kind
	APIAddress   *string
	CABundle     *string
	CredentialID *entity.CredentialID
	Namespace    *string
	DataGID      *int32
	// NodeLabelKey is the node label key. nil is DefaultNodeLabelKey; a kind without node
	// labels ignores it.
	NodeLabelKey *string
	Settings
}

// Validate checks the input. A Kubernetes environment needs the kube API address, the
// credential and the namespace.
func (in CreateInput) Validate() error {
	if err := checkLabel(errcode.Create, "name", in.Name); err != nil {
		return err
	}
	if !in.Kind.Valid() {
		return invalid(errcode.Create, fmt.Sprintf("kind %q is not one of kubernetes, fake", in.Kind))
	}
	if in.Kind == KindKubernetes {
		switch {
		case in.APIAddress == nil:
			return invalid(errcode.Create, "a kubernetes environment needs the kube API address")
		case in.CredentialID == nil:
			return invalid(errcode.Create, "a kubernetes environment needs a credential")
		case in.Namespace == nil:
			return invalid(errcode.Create, "a kubernetes environment needs a namespace")
		}
	}
	if err := (fields{in.APIAddress, in.CABundle, in.Namespace, in.DataGID, in.NodeLabelKey}).check(errcode.Create); err != nil {
		return err
	}
	return in.check(errcode.Create)
}

// UpdateInput is the input of an update. A field left out stays. The CA bundle and the data gid
// are cleared by null, and so is each field of the settings; a null node label key is the default
// key; the other fields are not cleared. The name and the kind do not change: the name is part of the agent
// names of the nodes.
type UpdateInput struct {
	APIAddress   *string
	CABundle     patch.Value[string]
	CredentialID *entity.CredentialID
	Namespace    *string
	DataGID      patch.Value[int32]
	NodeLabelKey patch.Value[string]
	SettingsUpdate
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool {
	return in.APIAddress == nil && in.CABundle.IsOmitted() && in.CredentialID == nil &&
		in.Namespace == nil && in.DataGID.IsOmitted() && in.NodeLabelKey.IsOmitted() &&
		in.SettingsUpdate.IsEmpty()
}

// Validate checks the input.
func (in UpdateInput) Validate() error {
	ca, _ := in.CABundle.Get()
	key, _ := in.NodeLabelKey.Get()
	gid, gidSet := in.DataGID.Get()
	var gidPtr *int32
	if gidSet {
		gidPtr = &gid
	}
	f := fields{in.APIAddress, optional(ca, in.CABundle.IsSet()), in.Namespace, gidPtr, optional(key, in.NodeLabelKey.IsSet())}
	if err := f.check(errcode.Update); err != nil {
		return err
	}
	return in.check(errcode.Update)
}

// UpdateItem is one environment of an update.
type UpdateItem struct {
	ID    entity.ExecutionEnvironmentID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() entity.ExecutionEnvironmentID { return it.ID }

// ItemInput returns Input.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

func optional(v string, set bool) *string {
	if !set {
		return nil
	}
	return &v
}

// MaxDataGID is the largest group id of the files of the vfolders.
const MaxDataGID = math.MaxInt32

// DataGID converts the data gid of a request, an int, to the stored int32. A value out of 0 to
// MaxDataGID is an invalid input; the conversion is checked before it can wrap.
func DataGID(op errcode.Operation, v int) (int32, error) {
	if v < 0 || v > MaxDataGID {
		return 0, invalid(op, fmt.Sprintf("data_gid is 0 to %d", MaxDataGID))
	}
	return int32(v), nil
}

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// checkLabel checks a DNS label: 1 to 63 lower case letters, digits and hyphens, starting and
// ending with a letter or a digit.
func checkLabel(op errcode.Operation, field, v string) error {
	if n := len(v); n < 1 || n > MaxNameLength {
		return invalid(op, fmt.Sprintf("%s has %d characters, not 1 to %d", field, n, MaxNameLength))
	}
	for i := 0; i < len(v); i++ {
		c := v[i]
		edge := i == 0 || i == len(v)-1
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
		case c == '-' && !edge:
		default:
			return invalid(op, fmt.Sprintf("%s must be a DNS label: lower case letters, digits and hyphens, starting and ending with a letter or a digit", field))
		}
	}
	return nil
}

// fields are the optional values of an input; a nil one is not checked.
type fields struct {
	address, ca, namespace *string
	gid                    *int32
	labelKey               *string
}

func (f fields) check(op errcode.Operation) error {
	address, ca, namespace, gid, key := f.address, f.ca, f.namespace, f.gid, f.labelKey
	if address != nil {
		u, err := url.Parse(*address)
		if len(*address) > MaxAddressLength || err != nil || u.Scheme != "https" || u.Host == "" {
			return invalid(op, "api_address must be an https URL of at most 2048 characters")
		}
	}
	if ca != nil && (len(*ca) > MaxCABundleLength || !strings.Contains(*ca, "BEGIN CERTIFICATE")) {
		return invalid(op, "ca_bundle must be PEM certificates of at most 65536 bytes")
	}
	if namespace != nil {
		if err := checkLabel(op, "namespace", *namespace); err != nil {
			return err
		}
	}
	if gid != nil && *gid < 0 {
		return invalid(op, "data_gid must not be negative")
	}
	if key != nil && !IsNodeLabelKey(*key) {
		return invalid(op, "node_label_key is not a Kubernetes label key: a name of at most 63 characters, with an optional DNS subdomain prefix and a slash")
	}
	return nil
}

// Filter is the filter of the search. The conditions that are set apply together, and And,
// Or and Not nest filters.
type Filter struct {
	EntityID  *query.UUIDFilter
	Name      *query.StringFilter
	Kind      *query.StringFilter
	Namespace *query.StringFilter
	CreatedAt *query.TimeFilter
	UpdatedAt *query.TimeFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// OrderField is a field the search sorts by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
	OrderUpdatedAt
	OrderName
)

// SearchInput is the input of the global search.
type SearchInput struct {
	Filter Filter
	// Order is the list of order keys, the first key first. Nil is the default order,
	// created_at descending.
	Order []query.Order[OrderField]
	Page  query.Page
	// Skip leaves out the parts of the answer the caller does not read. The zero value reads all.
	Skip query.Skip
}

// OffsetPage returns Page.
func (in SearchInput) OffsetPage() query.Page { return in.Page }
