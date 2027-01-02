package datasource

import (
	"encoding/json"
	"fmt"
	"log/slog"
)

// RemoteWrite is where a Collector sends the metrics of a data source. Do not log it: it prints,
// encodes and logs as its address is hidden.
type RemoteWrite struct {
	URL      string
	Username string
	Password string
}

// String hides every value.
func (RemoteWrite) String() string { return "remote write(hidden)" }

// GoString is String for %#v.
func (w RemoteWrite) GoString() string { return w.String() }

// Format is String for every verb.
func (w RemoteWrite) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte(w.String())) }

// MarshalJSON encodes String.
func (w RemoteWrite) MarshalJSON() ([]byte, error) { return json.Marshal(w.String()) }

// LogValue is String.
func (w RemoteWrite) LogValue() slog.Value { return slog.StringValue(w.String()) }

// NodeLink is the data source the node of an execution environment sends a signal to.
type NodeLink struct {
	Node   string
	Source Connection
}

// CollectorFile is a config file of the Collector of a cluster: the key of a Secret its
// DaemonSet mounts. Content holds the passwords of the data sources: do not log it.
type CollectorFile struct {
	Namespace string
	DaemonSet string
	Secret    string
	Key       string
	Content   []byte
}

// String is the file without its content.
func (f CollectorFile) String() string {
	return fmt.Sprintf("collector file(%s/%s, %s, hidden)", f.Namespace, f.Secret, f.Key)
}

// GoString is String for %#v.
func (f CollectorFile) GoString() string { return f.String() }

// Format is String for every verb.
func (f CollectorFile) Format(s fmt.State, _ rune) { _, _ = s.Write([]byte(f.String())) }

// MarshalJSON encodes String.
func (f CollectorFile) MarshalJSON() ([]byte, error) { return json.Marshal(f.String()) }

// LogValue is String.
func (f CollectorFile) LogValue() slog.Value { return slog.StringValue(f.String()) }

// CollectorWrite is what a write of a CollectorFile did.
type CollectorWrite struct {
	// Secret and Restart report a write of the Secret and of the annotation of the Pod template.
	Secret  bool
	Restart bool
	// Unavailable is why the cluster takes no such file, empty when it does: it has no such
	// Secret or DaemonSet, or the worker has no permission on them.
	Unavailable string
}
