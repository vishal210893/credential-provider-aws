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

	mu       sync.Mutex
	calls    []assumeCall
	sessions int
	presigns int
}

func (f *fakeAWS) STS(_ string, creds aws.CredentialsProvider) stsAPI {
	return fakeSTS{f, creds}
}

func (f *fakeAWS) Presigner(_ string, creds aws.CredentialsProvider) presignAPI {
	return fakePresigner{f, creds}
}

func (f *fakeAWS) EKS(string, aws.CredentialsProvider) eksAPI { return fakeEKS{f} }

func (f *fakeAWS) Calls() []assumeCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]assumeCall(nil), f.calls...)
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

func (p fakePresigner) PresignGetCallerIdentity(ctx context.Context, _ *sts.GetCallerIdentityInput, _ ...func(*sts.PresignOptions)) (*v4.PresignedHTTPRequest, error) {
	c, err := p.creds.Retrieve(ctx)
	if err != nil {
		return nil, err
	}
	p.f.mu.Lock()
	defer p.f.mu.Unlock()
	p.f.presigns++
	return &v4.PresignedHTTPRequest{
		URL:    fmt.Sprintf("https://sts.fake.amazonaws.com/?Action=GetCallerIdentity&X-Amz-Credential=%s&n=%d", c.AccessKeyID, p.f.presigns),
		Method: "GET",
	}, nil
}

type fakeEKS struct{ f *fakeAWS }

func (e fakeEKS) DescribeCluster(context.Context, *eks.DescribeClusterInput, ...func(*eks.Options)) (*eks.DescribeClusterOutput, error) {
	e.f.mu.Lock()
	defer e.f.mu.Unlock()
	return e.f.Cluster, nil
}

// staticCreds is a credential source with fixed, obviously fake values.
func staticCreds(accessKey, secret, sessionToken string) aws.CredentialsProvider {
	return aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
		return aws.Credentials{AccessKeyID: accessKey, SecretAccessKey: secret, SessionToken: sessionToken}, nil
	})
}
