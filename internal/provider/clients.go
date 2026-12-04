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
	"context"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/aws/aws-sdk-go-v2/service/eks"
	"github.com/aws/aws-sdk-go-v2/service/sts"
)

type stsAPI interface {
	AssumeRole(ctx context.Context, in *sts.AssumeRoleInput, optFns ...func(*sts.Options)) (*sts.AssumeRoleOutput, error)
}

type presignAPI interface {
	PresignGetCallerIdentity(ctx context.Context, in *sts.GetCallerIdentityInput, optFns ...func(*sts.PresignOptions)) (*v4.PresignedHTTPRequest, error)
}

type eksAPI interface {
	DescribeCluster(ctx context.Context, in *eks.DescribeClusterInput, optFns ...func(*eks.Options)) (*eks.DescribeClusterOutput, error)
}

// Clients builds AWS clients for a region and a credential source.
type Clients interface {
	STS(region string, creds aws.CredentialsProvider) stsAPI
	Presigner(region string, creds aws.CredentialsProvider) presignAPI
	EKS(region string, creds aws.CredentialsProvider) eksAPI
}

type awsClients struct{}

// NewClients returns the real AWS clients.
func NewClients() Clients { return awsClients{} }

func (awsClients) STS(region string, creds aws.CredentialsProvider) stsAPI {
	return sts.NewFromConfig(aws.Config{Region: region, Credentials: creds})
}

func (awsClients) Presigner(region string, creds aws.CredentialsProvider) presignAPI {
	return sts.NewPresignClient(sts.NewFromConfig(aws.Config{Region: region, Credentials: creds}))
}

func (awsClients) EKS(region string, creds aws.CredentialsProvider) eksAPI {
	return eks.NewFromConfig(aws.Config{Region: region, Credentials: creds})
}
