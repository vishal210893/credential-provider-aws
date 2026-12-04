package provider

import (
	"errors"
	"fmt"
	"os"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials/endpointcreds"
	"github.com/aws/aws-sdk-go-v2/credentials/stscreds"
	"github.com/aws/aws-sdk-go-v2/service/sts"
)

// Identities builds one cached credential source per identity present in the environment,
// keyed by IdentityPodIdentity and IdentityIRSA. getenv is os.Getenv in production.
// The SDK's default chain is not used because it always prefers IRSA when both are present.
func Identities(getenv func(string) string) (map[string]aws.CredentialsProvider, error) {
	m := map[string]aws.CredentialsProvider{}

	if uri := getenv("AWS_CONTAINER_CREDENTIALS_FULL_URI"); uri != "" {
		tokenFile := getenv("AWS_CONTAINER_AUTHORIZATION_TOKEN_FILE")
		m[IdentityPodIdentity] = aws.NewCredentialsCache(endpointcreds.New(uri, func(o *endpointcreds.Options) {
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
		client := sts.New(sts.Options{Region: region, Credentials: aws.AnonymousCredentials{}})
		m[IdentityIRSA] = aws.NewCredentialsCache(stscreds.NewWebIdentityRoleProvider(client, roleARN, stscreds.IdentityTokenFile(tokenFile)))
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
