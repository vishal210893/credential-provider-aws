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
	"encoding/base64"
	"encoding/json"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/eks"
	"github.com/aws/aws-sdk-go-v2/service/eks/types"
	"github.com/oam-dev/cluster-gateway/credential-providers/sdk"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

const fakeCAPEM = "-----BEGIN CERTIFICATE-----\nZmFrZS1jYQ==\n-----END CERTIFICATE-----\n"

func eksCluster(status types.ClusterStatus) *eks.DescribeClusterOutput {
	return &eks.DescribeClusterOutput{Cluster: &types.Cluster{
		Arn:                  aws.String("arn:aws:eks:us-west-2:222222222222:cluster/eks-spoke-a"),
		Status:               status,
		Endpoint:             aws.String("https://ABCDEF.gr7.us-west-2.eks.amazonaws.com"),
		Version:              aws.String("1.31"),
		PlatformVersion:      aws.String("eks.12"),
		CertificateAuthority: &types.Certificate{Data: aws.String(base64.StdEncoding.EncodeToString([]byte(fakeCAPEM)))},
	}}
}

var _ = Describe("describe", func() {
	DescribeTable("maps the EKS status to a phase",
		func(status types.ClusterStatus, phase sdk.Phase) {
			d, err := describe("spoke-a", eksCluster(status))
			Expect(err).NotTo(HaveOccurred())
			Expect(d.Phase).To(Equal(phase))
		},
		Entry("ACTIVE", types.ClusterStatusActive, sdk.PhaseReady),
		Entry("UPDATING", types.ClusterStatusUpdating, sdk.PhaseUpdating),
		Entry("FAILED", types.ClusterStatusFailed, sdk.PhaseDegraded),
		Entry("CREATING", types.ClusterStatusCreating, sdk.PhaseUnavailable),
		Entry("DELETING", types.ClusterStatusDeleting, sdk.PhaseUnavailable),
		Entry("PENDING", types.ClusterStatusPending, sdk.PhaseUnknown),
	)

	It("reports an ACTIVE cluster with a health issue as degraded", func() {
		out := eksCluster(types.ClusterStatusActive)
		out.Cluster.Health = &types.ClusterHealth{Issues: []types.ClusterIssue{{
			Code:    types.ClusterIssueCodeEc2SubnetNotFound,
			Message: aws.String("subnet-123 was deleted"),
		}}}
		d, err := describe("spoke-a", out)
		Expect(err).NotTo(HaveOccurred())
		Expect(d.Phase).To(Equal(sdk.PhaseDegraded))
		Expect(d.Issues).To(Equal([]sdk.Issue{{Code: string(types.ClusterIssueCodeEc2SubnetNotFound), Message: "subnet-123 was deleted", Severity: "Error"}}))
	})

	It("copies the endpoint, version, decoded CA and details", func() {
		d, err := describe("spoke-a", eksCluster(types.ClusterStatusActive))
		Expect(err).NotTo(HaveOccurred())
		Expect(d.Endpoint).To(Equal("https://ABCDEF.gr7.us-west-2.eks.amazonaws.com"))
		Expect(d.Version).To(Equal("1.31"))
		Expect(string(d.CAPEM)).To(Equal(fakeCAPEM))
		Expect(d.Issues).To(BeEmpty())
		Expect(d.ObservedAt.IsZero()).To(BeTrue())

		var details map[string]any
		Expect(json.Unmarshal(d.DetailsJSON, &details)).To(Succeed())
		Expect(details).To(Equal(map[string]any{
			"arn":             "arn:aws:eks:us-west-2:222222222222:cluster/eks-spoke-a",
			"status":          "ACTIVE",
			"platformVersion": "eks.12",
		}))
	})

	It("describes a cluster that is still being created without an error", func() {
		out := eksCluster(types.ClusterStatusCreating)
		out.Cluster.Endpoint = nil
		out.Cluster.CertificateAuthority = nil
		d, err := describe("spoke-a", out)
		Expect(err).NotTo(HaveOccurred())
		Expect(d.Endpoint).To(BeEmpty())
		Expect(d.CAPEM).To(BeEmpty())
		Expect(d.Phase).To(Equal(sdk.PhaseUnavailable))
	})

	DescribeTable("returns Unavailable for an answer it cannot use",
		func(out *eks.DescribeClusterOutput) {
			_, err := describe("spoke-a", out)
			Expect(err).To(HaveOccurred())
			Expect(sdk.IsUnavailable(err)).To(BeTrue())
		},
		Entry("nil output", nil),
		Entry("nil cluster", &eks.DescribeClusterOutput{}),
		Entry("CA data that is not base64", func() *eks.DescribeClusterOutput {
			out := eksCluster(types.ClusterStatusActive)
			out.Cluster.CertificateAuthority.Data = aws.String("not base64 !!")
			return out
		}()),
	)
})
