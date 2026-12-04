package provider

import (
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/eks/types"
	"github.com/oam-dev/cluster-gateway/credential-providers/conformance"
	"k8s.io/utils/clock"
)

var _ = conformance.Describe(func(clk clock.Clock) conformance.Harness {
	const spokeRole = "arn:aws:iam::222222222222:role/vela-spoke-a"
	cloud := &conformanceCloud{fake: &fakeAWS{Cluster: eksCluster(types.ClusterStatusActive)}, roleArn: spokeRole}
	settings := Settings{
		AllowedRoles:    []string{"arn:aws:iam::222222222222:role/vela-{cluster}"},
		DefaultIdentity: IdentityPodIdentity,
	}
	ids := map[string]aws.CredentialsProvider{IdentityPodIdentity: staticCreds("AKIDHUB", "hub-fake-secret", "hub-fake-session-token")}
	return conformance.Harness{
		Provider:      New(settings, ids, cloud.fake, clk),
		Cloud:         cloud,
		ValidConfig:   []byte(`{"clusterName":"eks-spoke-a","region":"us-west-2","roleArn":"` + spokeRole + `","externalId":"ext"}`),
		InvalidConfig: []byte(`{"clusterName":"eks-spoke-a","region":"us-west-2","roleArn":"not-an-arn","externalId":"ext"}`),
		Cluster:       "spoke-a",
		Endpoint:      "https://eks-spoke-a.example.invalid",
	}
})
