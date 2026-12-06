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
	"fmt"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/aws/aws-sdk-go-v2/service/eks"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/aws/aws-sdk-go-v2/service/sts/types"
	"github.com/aws/smithy-go"
)

// assumeCall is one AssumeRole request and the access key of the credentials that made it.
type assumeCall struct {
	In        *sts.AssumeRoleInput
	CallerKey string
}

// fakeAWS is an in-memory Clients. Set its fields before use; read them through its methods.
type fakeAWS struct {
	AssumeErr     error                      // AssumeRole fails with this error when set
	NoCredentials bool                       // AssumeRole returns an output with nil Credentials
	EditCreds     func(*types.Credentials)   // when set, changes the credentials AssumeRole returns
	Cluster       *eks.DescribeClusterOutput // DescribeCluster returns this
	DescribeErr   error                      // DescribeCluster fails with this error when set
	PresignErr    error                      // PresignGetCallerIdentity fails with this error when set

	mu        sync.Mutex
	calls     []assumeCall
	sessions  int
	presigns  []presignCall
	describes []describeCall
	regions   []clientRegion
}

// clientRegion is one client built by fakeAWS: which kind and for which region.
type clientRegion struct {
	Client string // "sts", "presigner" or "eks"
	Region string
}

// presignCall is one presign: the access key that signed it and the signed x-k8s-aws-id header.
type presignCall struct {
	CallerKey   string
	ClusterName string
}

// describeCall is one DescribeCluster request and the access key of the EKS client's credentials.
type describeCall struct {
	In        *eks.DescribeClusterInput
	CallerKey string
}

func (f *fakeAWS) record(client, region string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.regions = append(f.regions, clientRegion{client, region})
}

func (f *fakeAWS) STS(region string, creds aws.CredentialsProvider) stsAPI {
	f.record("sts", region)
	return fakeSTS{f, creds}
}

func (f *fakeAWS) Presigner(region string, creds aws.CredentialsProvider) presignAPI {
	f.record("presigner", region)
	return fakePresigner{f, creds}
}

func (f *fakeAWS) EKS(region string, creds aws.CredentialsProvider) eksAPI {
	f.record("eks", region)
	return fakeEKS{f, creds}
}

func (f *fakeAWS) Regions() []clientRegion {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]clientRegion(nil), f.regions...)
}

func (f *fakeAWS) Calls() []assumeCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]assumeCall(nil), f.calls...)
}

func (f *fakeAWS) Presigns() []presignCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]presignCall(nil), f.presigns...)
}

func (f *fakeAWS) Describes() []describeCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]describeCall(nil), f.describes...)
}

type fakeSTS struct {
	f     *fakeAWS
	creds aws.CredentialsProvider
}

func (s fakeSTS) AssumeRole(ctx context.Context, in *sts.AssumeRoleInput, _ ...func(*sts.Options)) (*sts.AssumeRoleOutput, error) {
	c, err := s.creds.Retrieve(ctx)
	if err != nil {
		return nil, err
	}
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	s.f.calls = append(s.f.calls, assumeCall{In: in, CallerKey: c.AccessKeyID})
	if s.f.AssumeErr != nil {
		return nil, s.f.AssumeErr
	}
	if s.f.NoCredentials {
		return &sts.AssumeRoleOutput{}, nil
	}
	s.f.sessions++
	n := s.f.sessions
	creds := &types.Credentials{
		AccessKeyId:     aws.String(fmt.Sprintf("ASIA%d", n)),
		SecretAccessKey: aws.String(fmt.Sprintf("fake-secret-%d", n)),
		SessionToken:    aws.String(fmt.Sprintf("fake-session-token-%d", n)),
		Expiration:      aws.Time(time.Now().Add(sessionSeconds * time.Second)),
	}
	if s.f.EditCreds != nil {
		s.f.EditCreds(creds)
	}
	return &sts.AssumeRoleOutput{Credentials: creds}, nil
}

type fakePresigner struct {
	f     *fakeAWS
	creds aws.CredentialsProvider
}

// PresignGetCallerIdentity signs locally with the real STS presigner, which needs no network,
// so the options the caller passes (the x-k8s-aws-id header) take effect and can be recorded.
func (p fakePresigner) PresignGetCallerIdentity(ctx context.Context, in *sts.GetCallerIdentityInput, optFns ...func(*sts.PresignOptions)) (*v4.PresignedHTTPRequest, error) {
	c, err := p.creds.Retrieve(ctx)
	if err != nil {
		return nil, err
	}
	if p.f.PresignErr != nil {
		return nil, p.f.PresignErr
	}
	out, err := sts.NewPresignClient(sts.New(sts.Options{Region: "us-west-2", Credentials: p.creds})).PresignGetCallerIdentity(ctx, in, optFns...)
	if err != nil {
		return nil, err
	}
	p.f.mu.Lock()
	defer p.f.mu.Unlock()
	p.f.presigns = append(p.f.presigns, presignCall{CallerKey: c.AccessKeyID, ClusterName: out.SignedHeader.Get("x-k8s-aws-id")})
	return out, nil
}

type fakeEKS struct {
	f     *fakeAWS
	creds aws.CredentialsProvider
}

func (e fakeEKS) DescribeCluster(ctx context.Context, in *eks.DescribeClusterInput, _ ...func(*eks.Options)) (*eks.DescribeClusterOutput, error) {
	c, err := e.creds.Retrieve(ctx)
	if err != nil {
		return nil, err
	}
	e.f.mu.Lock()
	defer e.f.mu.Unlock()
	e.f.describes = append(e.f.describes, describeCall{In: in, CallerKey: c.AccessKeyID})
	if e.f.DescribeErr != nil {
		return nil, e.f.DescribeErr
	}
	return e.f.Cluster, nil
}

// conformanceCloud is a fakeAWS seen as the conformance suite's FakeCloud.
type conformanceCloud struct {
	fake    *fakeAWS
	roleArn string // Calls counts AssumeRole calls for this role
}

func (c *conformanceCloud) setAssumeErr(err error) {
	c.fake.mu.Lock()
	defer c.fake.mu.Unlock()
	c.fake.AssumeErr = err
}

func (c *conformanceCloud) Refuse() {
	c.setAssumeErr(&smithy.GenericAPIError{Code: "AccessDenied", Message: "fake refusal"})
}

// MakeUnavailable fails AssumeRole at once with the error the AWS SDK returns on a timeout.
func (c *conformanceCloud) MakeUnavailable() {
	c.setAssumeErr(&smithy.OperationError{ServiceID: "STS", OperationName: "AssumeRole", Err: context.DeadlineExceeded})
}

func (c *conformanceCloud) Reset() { c.setAssumeErr(nil) }

func (c *conformanceCloud) Calls() int {
	n := 0
	for _, call := range c.fake.Calls() {
		if aws.ToString(call.In.RoleArn) == c.roleArn {
			n++
		}
	}
	return n
}

// staticCreds is a credential source with fixed, obviously fake values.
func staticCreds(accessKey, secret, sessionToken string) aws.CredentialsProvider {
	return aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
		return aws.Credentials{AccessKeyID: accessKey, SecretAccessKey: secret, SessionToken: sessionToken}, nil
	})
}
