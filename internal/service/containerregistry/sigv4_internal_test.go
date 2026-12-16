package containerregistryservice

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/registryclient"
)

// TestSignatureOfTheAWSSigningSuite checks the signature version 4 against the vector
// `post-vanilla` of the AWS signing test suite.
func TestSignatureOfTheAWSSigningSuite(t *testing.T) {
	req, err := http.NewRequest(http.MethodPost, "https://example.amazonaws.com/", nil)
	if err != nil {
		t.Fatal(err)
	}
	c := registryclient.Credential{Kind: registryclient.KindAWSKey, AccessKeyID: "AKIDEXAMPLE", SecretAccessKey: "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY"}
	signer{awsAPI: awsAPI{service: "service", region: "us-east-1"}, cred: c, now: time.Date(2015, 8, 30, 12, 36, 0, 0, time.UTC)}.signHeaders(req, nil, []string{"host", "x-amz-date"})
	got := req.Header.Get("Authorization")
	want := "AWS4-HMAC-SHA256 Credential=AKIDEXAMPLE/20150830/us-east-1/service/aws4_request, SignedHeaders=host;x-amz-date, Signature=5da7c1a2acd57cee7505fc6676e4e544621c30862966e37dddb68e92efbe5d6b"
	if got != want {
		t.Fatalf("Authorization = %s\nwant %s", got, want)
	}
}

func TestSignatureSignsTheSessionToken(t *testing.T) {
	req, _ := http.NewRequest(http.MethodPost, "https://api.ecr.us-east-1.amazonaws.com/", nil)
	req.Header.Set("Content-Type", awsContentType)
	req.Header.Set("X-Amz-Target", "T")
	c := registryclient.Credential{Kind: registryclient.KindAWSKey, AccessKeyID: "AK", SecretAccessKey: "SK", SessionToken: "ST"}
	signer{awsAPI: awsAPI{service: "ecr", region: "us-east-1"}, cred: c, now: time.Now()}.signAWS(req, []byte(`{}`))
	if !strings.Contains(req.Header.Get("Authorization"), "SignedHeaders=content-type;host;x-amz-date;x-amz-security-token;x-amz-target") || req.Header.Get("X-Amz-Security-Token") != "ST" {
		t.Fatalf("headers = %v", req.Header)
	}
}
