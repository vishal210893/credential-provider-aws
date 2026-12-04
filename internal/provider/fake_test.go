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
	Cluster       *eks.DescribeClusterOutput // DescribeCluster returns this
	DescribeErr   error                      // DescribeCluster fails with this error when set

	mu        sync.Mutex
	calls     []assumeCall
	sessions  int
	presigns  []presignCall
	describes []describeCall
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

func (f *fakeAWS) STS(_ string, creds aws.CredentialsProvider) stsAPI {
	return fakeSTS{f, creds}
}

func (f *fakeAWS) Presigner(_ string, creds aws.CredentialsProvider) presignAPI {
	return fakePresigner{f, creds}
}

func (f *fakeAWS) EKS(_ string, creds aws.CredentialsProvider) eksAPI { return fakeEKS{f, creds} }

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
	return &sts.AssumeRoleOutput{Credentials: &types.Credentials{
		AccessKeyId:     aws.String(fmt.Sprintf("ASIA%d", n)),
		SecretAccessKey: aws.String(fmt.Sprintf("fake-secret-%d", n)),
		SessionToken:    aws.String(fmt.Sprintf("fake-session-token-%d", n)),
		Expiration:      aws.Time(time.Now().Add(sessionSeconds * time.Second)),
	}}, nil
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

// staticCreds is a credential source with fixed, obviously fake values.
func staticCreds(accessKey, secret, sessionToken string) aws.CredentialsProvider {
	return aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
		return aws.Credentials{AccessKeyID: accessKey, SecretAccessKey: secret, SessionToken: sessionToken}, nil
	})
}
