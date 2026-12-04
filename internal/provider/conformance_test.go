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
