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
	"github.com/aws/aws-sdk-go-v2/service/sts/types"
	"github.com/aws/smithy-go"
	"github.com/oam-dev/cluster-gateway/credential-providers/sdk"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("spokeSession", func() {
	const (
		cluster    = "spoke-a"
		roleArn    = "arn:aws:iam::111122223333:role/vela-spoke-a"
		accountArn = "arn:aws:iam::111122223333:role/vela-account"
		externalID = "ext-123"
	)
	var (
		fake *fakeAWS
		hub  aws.CredentialsProvider
		cfg  Config
		ctx  context.Context
	)

	BeforeEach(func() {
		ctx = context.Background()
		fake = &fakeAWS{}
		hub = staticCreds("AKIAHUBFAKE", "hub-fake-secret", "")
		cfg = Config{ClusterName: "eks-spoke-a", Region: "us-west-2", RoleArn: roleArn, ExternalID: externalID}
	})

	tag := []types.Tag{{Key: aws.String("vela-cluster"), Value: aws.String(cluster)}}

	It("assumes the spoke role directly with the hub credentials", func() {
		_, err := spokeSession(ctx, fake, hub, cfg, cluster)
		Expect(err).NotTo(HaveOccurred())

		calls := fake.Calls()
		Expect(calls).To(HaveLen(1))
		Expect(calls[0].CallerKey).To(Equal("AKIAHUBFAKE"))
		in := calls[0].In
		Expect(aws.ToString(in.RoleArn)).To(Equal(roleArn))
		Expect(aws.ToString(in.ExternalId)).To(Equal(externalID))
		Expect(aws.ToInt32(in.DurationSeconds)).To(Equal(int32(900)))
		Expect(aws.ToString(in.RoleSessionName)).To(Equal(sessionName(cluster)))
		Expect(in.Tags).To(Equal(tag))
	})

	It("assumes the account role first and then the spoke role with its credentials", func() {
		cfg.AccountRoleArn = accountArn
		_, err := spokeSession(ctx, fake, hub, cfg, cluster)
		Expect(err).NotTo(HaveOccurred())

		calls := fake.Calls()
		Expect(calls).To(HaveLen(2))

		first := calls[0]
		Expect(first.CallerKey).To(Equal("AKIAHUBFAKE"))
		Expect(aws.ToString(first.In.RoleArn)).To(Equal(accountArn))
		Expect(aws.ToString(first.In.ExternalId)).To(Equal(externalID))
		Expect(aws.ToInt32(first.In.DurationSeconds)).To(Equal(int32(900)))
		Expect(first.In.Tags).To(BeEmpty())

		second := calls[1]
		Expect(second.CallerKey).To(Equal("ASIA1"))
		Expect(aws.ToString(second.In.RoleArn)).To(Equal(roleArn))
		Expect(aws.ToString(second.In.ExternalId)).To(Equal(externalID))
		Expect(second.In.Tags).To(Equal(tag))
	})

	DescribeTable("returns the credentials of the last AssumeRole call",
		func(accountRole, wantKey string) {
			cfg.AccountRoleArn = accountRole
			src, err := spokeSession(ctx, fake, hub, cfg, cluster)
			Expect(err).NotTo(HaveOccurred())
			c, err := src.Retrieve(ctx)
			Expect(err).NotTo(HaveOccurred())
			Expect(c.AccessKeyID).To(Equal(wantKey))
			Expect(c.SessionToken).NotTo(BeEmpty())
			Expect(c.CanExpire).To(BeTrue())
		},
		Entry("one hop", "", "ASIA1"),
		Entry("two hops", accountArn, "ASIA2"),
	)

	DescribeTable("maps AccessDenied to a permission error and stops the chain",
		func(accountRole string) {
			cfg.AccountRoleArn = accountRole
			fake.AssumeErr = &smithy.GenericAPIError{Code: "AccessDenied", Message: "not authorized"}
			_, err := spokeSession(ctx, fake, hub, cfg, cluster)
			Expect(sdk.IsPermissionDenied(err)).To(BeTrue())
			Expect(err.Error()).To(HavePrefix("sts:AssumeRole for cluster " + cluster + ": "))
			Expect(fake.Calls()).To(HaveLen(1))
		},
		Entry("one hop", ""),
		Entry("two hops, first hop fails", accountArn),
	)

	It("returns Unavailable when AWS answers without credentials", func() {
		fake.NoCredentials = true
		_, err := spokeSession(ctx, fake, hub, cfg, cluster)
		Expect(sdk.IsUnavailable(err)).To(BeTrue())
		Expect(err).To(MatchError("sts:AssumeRole for cluster spoke-a: no credentials returned for " + roleArn))
	})

	DescribeTable("returns Unavailable naming the role when AWS answers with a missing key field",
		func(edit func(*types.Credentials)) {
			fake.EditCreds = edit
			_, err := spokeSession(ctx, fake, hub, cfg, cluster)
			Expect(sdk.IsUnavailable(err)).To(BeTrue())
			Expect(err.Error()).To(ContainSubstring(roleArn))
		},
		Entry("AccessKeyId", func(c *types.Credentials) { c.AccessKeyId = nil }),
		Entry("SecretAccessKey", func(c *types.Credentials) { c.SecretAccessKey = nil }),
		Entry("SessionToken", func(c *types.Credentials) { c.SessionToken = nil }),
	)
})
