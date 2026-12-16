package containerregistryservice

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/lablup/backend.ai/internal/domain/registryclient"
)

const (
	awsAlgorithm   = "AWS4-HMAC-SHA256"
	awsContentType = "application/x-amz-json-1.1"
	awsDateFormat  = "20060102T150405Z"
	awsScopeSuffix = "aws4_request"
)

// isAWSRefusal tells an error type of the AWS JSON APIs that means the keys are not accepted.
func isAWSRefusal(kind string) bool {
	switch kind {
	case "UnrecognizedClientException", "InvalidSignatureException", "AccessDeniedException",
		"ExpiredTokenException", "InvalidClientTokenId", "SignatureDoesNotMatch", "IncompleteSignature",
		"MissingAuthenticationToken", "UnauthorizedException":
		return true
	}
	return false
}

// awsAPI is an AWS service in a region.
type awsAPI struct {
	service string
	region  string
}

// awsOp is an operation of an AWS JSON API.
type awsOp struct {
	awsAPI
	target string
}

func (a awsAPI) op(target string) awsOp { return awsOp{awsAPI: a, target: target} }

// signer holds what the signature of the version 4 depends on besides the request.
type signer struct {
	awsAPI
	cred registryclient.Credential
	now  time.Time
}

func hmacSHA256(key []byte, data string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(data))
	return m.Sum(nil)
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// signAWS adds the signature of the version 4 to the POST of a JSON API with the headers
// Content-Type, Host (the URL) and X-Amz-Target set.
func (s signer) signAWS(req *http.Request, body []byte) {
	signed := []string{"content-type", "host", "x-amz-date", "x-amz-target"}
	if s.cred.SessionToken != "" {
		signed = append(signed, "x-amz-security-token")
	}
	s.signHeaders(req, body, signed)
}

// signHeaders signs the headers named in signed, lower case.
func (s signer) signHeaders(req *http.Request, body []byte, signed []string) {
	c, region, service := s.cred, s.region, s.service
	stamp := s.now.UTC().Format(awsDateFormat)
	date := stamp[:8]
	req.Header.Set("X-Amz-Date", stamp)
	if c.SessionToken != "" {
		req.Header.Set("X-Amz-Security-Token", c.SessionToken)
	}
	sort.Strings(signed)
	var canonical strings.Builder
	for _, h := range signed {
		value := req.Header.Get(h)
		if h == "host" {
			value = req.URL.Host
		}
		canonical.WriteString(h + ":" + strings.TrimSpace(value) + "\n")
	}
	signedList := strings.Join(signed, ";")
	path := req.URL.EscapedPath()
	if path == "" {
		path = "/"
	}
	creq := strings.Join([]string{req.Method, path, req.URL.RawQuery, canonical.String(), signedList, sha256Hex(body)}, "\n")
	scope := strings.Join([]string{date, region, service, awsScopeSuffix}, "/")
	toSign := strings.Join([]string{awsAlgorithm, stamp, scope, sha256Hex([]byte(creq))}, "\n")
	key := hmacSHA256([]byte("AWS4"+c.SecretAccessKey), date)
	key = hmacSHA256(key, region)
	key = hmacSHA256(key, service)
	key = hmacSHA256(key, awsScopeSuffix)
	signature := hex.EncodeToString(hmacSHA256(key, toSign))
	req.Header.Set("Authorization", fmt.Sprintf("%s Credential=%s/%s, SignedHeaders=%s, Signature=%s", awsAlgorithm, c.AccessKeyID, scope, signedList, signature))
}

// awsCall calls an operation of an AWS JSON API with the aws_key credential of the target and
// reads the answer. A refusal of the keys is ErrRefused.
func awsCall[In, Out any](ctx context.Context, k *call, op awsOp, in In) (Out, error) {
	var out Out
	if !validRegion(op.region) {
		return out, invalidSettings(fmt.Sprintf("the region %q of the server settings is not a region name", op.region))
	}
	c := k.t.Credential
	if c.Kind != registryclient.KindAWSKey || c.AccessKeyID == "" || c.SecretAccessKey == "" {
		return out, refused("the registry needs an aws_key credential")
	}
	body, err := json.Marshal(in)
	if err != nil {
		return out, err
	}
	endpoint := fmt.Sprintf("https://api.%s.%s.amazonaws.com/", op.service, op.region)
	if k.c.o.AWSEndpoint != nil {
		endpoint = k.c.o.AWSEndpoint(op.service, op.region)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return out, err
	}
	req.Header.Set("Content-Type", awsContentType)
	req.Header.Set("X-Amz-Target", op.target)
	signer{awsAPI: op.awsAPI, cred: c, now: k.c.o.Now()}.signAWS(req, body)
	resp, err := k.hc.Do(req)
	if err != nil {
		return out, fmt.Errorf("POST %s: %w", redactURL(req.URL), err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return out, err
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if err := json.Unmarshal(raw, &out); err != nil {
			return out, fmt.Errorf("read the answer of %s: %w", op.target, err)
		}
		return out, nil
	}
	type failure struct {
		Type    string `json:"__type"`
		Message string `json:"message"`
	}
	var e failure
	_ = json.Unmarshal(raw, &e)
	kind := e.Type
	if i := strings.LastIndex(kind, "#"); i >= 0 {
		kind = kind[i+1:]
	}
	if isAWSRefusal(kind) {
		return out, refused(fmt.Sprintf("%s: %s", op.target, kind))
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return out, refused(fmt.Sprintf("%s: status %d", op.target, resp.StatusCode))
	}
	return out, &StatusError{Method: http.MethodPost, URL: redactURL(req.URL), Status: resp.StatusCode, Body: truncate(e.Type + ": " + e.Message)}
}

func truncate(s string) string {
	if len(s) > maxErrorBodyBytes {
		return s[:maxErrorBodyBytes]
	}
	return s
}

// validRegion reports whether the region is lower case letters, digits and hyphens, as the
// host name of the endpoint takes it.
func validRegion(region string) bool {
	if region == "" {
		return false
	}
	for _, r := range region {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
			return false
		}
	}
	return true
}
