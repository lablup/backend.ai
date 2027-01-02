package datasource_test

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entityext"
)

func TestAConnectionIsWrittenWithoutItsSecretAndConfig(t *testing.T) {
	config, err := entityext.NewSettings([]byte(`{"url":"http://c0nfigvalue:9090"}`))
	if err != nil {
		t.Fatal(err)
	}
	conn := datasource.Connection{Name: "default", Kind: "prometheus", Config: config, Secret: json.RawMessage(`{"password":"pa55word"}`)}
	source := datasource.Source{Connection: conn}
	decided := datasource.Decided[int]{Source: source}
	write := datasource.RemoteWrite{URL: "http://c0nfigvalue", Username: "c0nfigvalue", Password: "pa55word"}
	file := datasource.CollectorFile{Content: []byte("pa55word")}
	values := map[string]any{
		"remote write": write, "remote write pointer": &write,
		"collector file": file, "collector file pointer": &file,
		"connection": conn, "connection pointer": &conn,
		"source": source, "source pointer": &source,
		"decided": decided, "decided pointer": &decided,
	}
	// A byte slice prints as numbers under %v: 112 97 is "pa".
	leaks := []string{"pa55word", "cGE1NXdvcmQ", "c0nfigvalue", "112 97", "0x70, 0x61"}
	for name, value := range values {
		written := map[string]string{}
		for _, verb := range []string{"%v", "%+v", "%#v", "%s"} {
			written[verb] = fmt.Sprintf(verb, value)
		}
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		written["json"] = string(encoded)
		var text, lines strings.Builder
		slog.New(slog.NewTextHandler(&text, nil)).Info("m", "v", value)
		slog.New(slog.NewJSONHandler(&lines, nil)).Info("m", "v", value)
		written["slog text"], written["slog json"] = text.String(), lines.String()
		for way, got := range written {
			for _, leak := range leaks {
				if strings.Contains(got, leak) {
					t.Errorf("%s as %s: %s", name, way, got)
				}
			}
		}
	}
}
