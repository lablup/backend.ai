package containerregistrynamespacesrest

import (
	"context"
	"errors"
	"testing"

	"github.com/lablup/backend.ai/internal/api/registryapi"
	"github.com/lablup/backend.ai/internal/api/rest/containerregistrynamespaces/gen"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
)

// receiveOps records the webhook the handler passes on.
type receiveOps struct {
	registryapi.ScanOps
	got registrynamespace.WebhookInput
	err error
}

func (r *receiveOps) Receive(_ context.Context, in registrynamespace.WebhookInput) error {
	r.got = in
	return r.err
}

func ptr[T any](v T) *T { return &v }

func TestWebhookPassesTheSecretAndTheEventOn(t *testing.T) {
	ops := &receiveOps{}
	h := &Handler{scans: ops}
	body := gen.HarborWebhookEvent{
		Type: "PUSH_ARTIFACT",
		EventData: &gen.HarborWebhookEventData{
			Repository: &gen.HarborWebhookRepository{Namespace: ptr("library"), Name: ptr("python")},
			Resources:  &[]gen.HarborWebhookResource{{Tag: ptr("3.12")}, {Tag: ptr("latest")}},
		},
	}
	res, err := h.ReceiveContainerRegistryNamespaceHarborWebhook(t.Context(), gen.ReceiveContainerRegistryNamespaceHarborWebhookRequestObject{
		Params: gen.ReceiveContainerRegistryNamespaceHarborWebhookParams{Authorization: ptr("s3cret")}, Body: &body,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := res.(gen.ReceiveContainerRegistryNamespaceHarborWebhook204Response); !ok {
		t.Fatalf("response = %T", res)
	}
	want := registrynamespace.WebhookEvent{Type: "PUSH_ARTIFACT", Namespace: "library", Repository: "python", Tags: []string{"3.12", "latest"}}
	if ops.got.Secret != "s3cret" || ops.got.Event.Type != want.Type || ops.got.Event.Namespace != want.Namespace ||
		ops.got.Event.Repository != want.Repository || len(ops.got.Event.Tags) != 2 {
		t.Fatalf("input = %+v", ops.got)
	}
}

func TestWebhookWithNoHeaderPassesAnEmptySecretAndTheFailureOn(t *testing.T) {
	want := registrynamespace.WebhookUnauthorized()
	ops := &receiveOps{err: want}
	h := &Handler{scans: ops}
	_, err := h.ReceiveContainerRegistryNamespaceHarborWebhook(t.Context(), gen.ReceiveContainerRegistryNamespaceHarborWebhookRequestObject{Body: &gen.HarborWebhookEvent{Type: "PUSH_ARTIFACT"}})
	if !errors.Is(err, want) || ops.got.Secret != "" {
		t.Fatalf("err = %v, secret = %q", err, ops.got.Secret)
	}
}
