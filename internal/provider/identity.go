/*
Copyright 2026 The KubeVela Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package provider

import (
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/credentials/endpointcreds"
	"github.com/aws/aws-sdk-go-v2/credentials/stscreds"
	"github.com/aws/aws-sdk-go-v2/service/sts"
)

// hubTimeout bounds each hub credential request; a variable so specs can shorten it.
var hubTimeout = 10 * time.Second

// Identities builds one cached credential source per identity present in the environment,
// keyed by IdentityPodIdentity and IdentityIRSA. getenv is os.Getenv in production.
// The SDK's default chain is not used because it always prefers IRSA when both are present.
func Identities(getenv func(string) string) (map[string]aws.CredentialsProvider, error) {
	m := map[string]aws.CredentialsProvider{}
	httpClient := awshttp.NewBuildableClient().WithTimeout(hubTimeout)
	// Refresh hub credentials a minute before they expire.
	cache := func(p aws.CredentialsProvider) aws.CredentialsProvider {
		return aws.NewCredentialsCache(p, func(o *aws.CredentialsCacheOptions) { o.ExpiryWindow = time.Minute })
	}

	if uri := getenv("AWS_CONTAINER_CREDENTIALS_FULL_URI"); uri != "" {
		tokenFile := getenv("AWS_CONTAINER_AUTHORIZATION_TOKEN_FILE")
		m[IdentityPodIdentity] = cache(endpointcreds.New(uri, func(o *endpointcreds.Options) {
			o.HTTPClient = httpClient
			if tokenFile == "" {
				return
			}
			o.AuthorizationTokenProvider = endpointcreds.TokenProviderFunc(func() (string, error) {
				data, err := os.ReadFile(tokenFile)
				if err != nil {
					return "", fmt.Errorf("read AWS_CONTAINER_AUTHORIZATION_TOKEN_FILE: %w", err)
				}
				if len(data) == 0 {
					return "", fmt.Errorf("AWS_CONTAINER_AUTHORIZATION_TOKEN_FILE %s is empty", tokenFile)
				}
				return string(data), nil
			})
		}))
	}

	tokenFile, roleARN := getenv("AWS_WEB_IDENTITY_TOKEN_FILE"), getenv("AWS_ROLE_ARN")
	if tokenFile != "" && roleARN != "" {
		region := getenv("AWS_REGION")
		if region == "" {
			return nil, errors.New("AWS_WEB_IDENTITY_TOKEN_FILE and AWS_ROLE_ARN are set but AWS_REGION is not")
		}
		client := sts.New(sts.Options{Region: region, Credentials: aws.AnonymousCredentials{}, HTTPClient: httpClient})
		m[IdentityIRSA] = cache(stscreds.NewWebIdentityRoleProvider(client, roleARN, stscreds.IdentityTokenFile(tokenFile)))
	}

	if len(m) == 0 {
		return nil, errors.New("no AWS identity: set AWS_CONTAINER_CREDENTIALS_FULL_URI and AWS_CONTAINER_AUTHORIZATION_TOKEN_FILE (EKS Pod Identity) or AWS_WEB_IDENTITY_TOKEN_FILE and AWS_ROLE_ARN (IRSA)")
	}
	return m, nil
}

// IdentityNames lists the keys of m in the order podIdentity, irsa.
func IdentityNames(m map[string]aws.CredentialsProvider) []string {
	var names []string
	for _, n := range []string{IdentityPodIdentity, IdentityIRSA} {
		if _, ok := m[n]; ok {
			names = append(names, n)
		}
	}
	return names
}
