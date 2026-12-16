package containerregistryservice

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

const (
	serviceECR       = "ecr"
	serviceECRPublic = "ecr-public"
	// defaultECRRegion is the region of a private registry whose server settings name none.
	defaultECRRegion = "us-east-1"
	// ecrPublicRegion is the only region of the API of the public registry.
	ecrPublicRegion = "us-east-1"
	ecrTargetPrefix = "AmazonEC2ContainerRegistry_V20150921."
	// ecrPublicTargetPrefix is the target prefix of the API of the public registry.
	ecrPublicTargetPrefix = "SpencerFrontendService."
	// ecrPageSize is the number of repositories one request of DescribeRepositories asks for.
	ecrPageSize = 100
)

type describeRepositoriesInput struct {
	MaxResults int    `json:"maxResults"`
	NextToken  string `json:"nextToken,omitempty"`
}

type describeRepositoriesOutput struct {
	Repositories []struct {
		Name string `json:"repositoryName"`
		URI  string `json:"repositoryUri"`
	} `json:"repositories"`
	NextToken string `json:"nextToken"`
}

func ecrRegion(k *call) string {
	if r := settingOf(k.t.ServerSettings, "region"); r != "" {
		return r
	}
	return defaultECRRegion
}

// describe reads one page of the repositories of the registry. prefix is the target prefix of
// the API.
func (k *call) describe(ctx context.Context, api awsAPI, prefix, token string) (describeRepositoriesOutput, error) {
	return awsCall[describeRepositoriesInput, describeRepositoriesOutput](ctx, k, api.op(prefix+"DescribeRepositories"), describeRepositoriesInput{MaxResults: ecrPageSize, NextToken: token})
}

// loginECR gets an authorization token of the private registry and logs in with it.
func loginECR(ctx context.Context, k *call, scope string) (http.Header, error) {
	type answer struct {
		Data []struct {
			Token string `json:"authorizationToken"`
		} `json:"authorizationData"`
	}
	out, err := awsCall[struct{}, answer](ctx, k, awsAPI{service: serviceECR, region: ecrRegion(k)}.op(ecrTargetPrefix+"GetAuthorizationToken"), struct{}{})
	if err != nil {
		return nil, err
	}
	if len(out.Data) == 0 || out.Data[0].Token == "" {
		return nil, errors.New("the registry answered no authorization token")
	}
	if _, err := base64.StdEncoding.DecodeString(out.Data[0].Token); err != nil {
		return nil, fmt.Errorf("the authorization token is not base64: %w", err)
	}
	h := http.Header{}
	h.Set("Authorization", "Basic "+out.Data[0].Token)
	return k.login(ctx, h, scope)
}

func listECR(ctx context.Context, k *call, cursor string) (repoPage, error) {
	api := awsAPI{service: serviceECR, region: ecrRegion(k)}
	token := cursor
	var repos []string
	for range maxListPages {
		out, err := k.describe(ctx, api, ecrTargetPrefix, token)
		if err != nil {
			return repoPage{}, err
		}
		for _, r := range out.Repositories {
			if sub, ok := below(k.t.Namespace, r.Name); ok {
				repos = append(repos, sub)
			}
		}
		token = out.NextToken
		if token == "" || len(repos) > 0 {
			return repoPage{names: repos, next: token}, nil
		}
	}
	return repoPage{names: repos, next: token}, nil
}

func reachECR(ctx context.Context, k *call) ([]string, error) {
	api := awsAPI{service: serviceECR, region: ecrRegion(k)}
	var names []string
	token := ""
	for range maxListPages {
		out, err := k.describe(ctx, api, ecrTargetPrefix, token)
		if err != nil {
			return nil, err
		}
		for _, r := range out.Repositories {
			first, _, _ := strings.Cut(r.Name, "/")
			names = append(names, first)
		}
		token = out.NextToken
		if token == "" {
			return names, nil
		}
	}
	return nil, reachTooLarge("the repositories")
}

// aliasOf returns the registry alias of a repository URI of the public registry,
// `public.ecr.aws/<alias>/<name>`.
func aliasOf(uri string) string {
	parts := strings.Split(uri, "/")
	if len(parts) < 2 {
		return ""
	}
	return parts[1]
}

func listECRPublic(ctx context.Context, k *call, cursor string) (repoPage, error) {
	api := awsAPI{service: serviceECRPublic, region: ecrPublicRegion}
	token := cursor
	var repos []string
	for range maxListPages {
		out, err := k.describe(ctx, api, ecrPublicTargetPrefix, token)
		if err != nil {
			return repoPage{}, err
		}
		for _, r := range out.Repositories {
			if aliasOf(r.URI) == k.t.Namespace {
				repos = append(repos, r.Name)
			}
		}
		token = out.NextToken
		if token == "" || len(repos) > 0 {
			return repoPage{names: repos, next: token}, nil
		}
	}
	return repoPage{names: repos, next: token}, nil
}

func reachECRPublic(ctx context.Context, k *call) ([]string, error) {
	var names []string
	token := ""
	for range maxListPages {
		out, err := k.describe(ctx, awsAPI{service: serviceECRPublic, region: ecrPublicRegion}, ecrPublicTargetPrefix, token)
		if err != nil {
			return nil, err
		}
		for _, r := range out.Repositories {
			names = append(names, aliasOf(r.URI))
		}
		token = out.NextToken
		if token == "" {
			return names, nil
		}
	}
	return nil, reachTooLarge("the repositories")
}
