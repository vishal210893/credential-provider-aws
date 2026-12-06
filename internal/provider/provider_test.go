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
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/eks"
	"github.com/aws/aws-sdk-go-v2/service/eks/types"
	"github.com/aws/smithy-go"
	"github.com/oam-dev/cluster-gateway/credential-providers/sdk"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	clocktesting "k8s.io/utils/clock/testing"
)

var (
	_ sdk.Provider      = (*Provider)(nil)
	_ sdk.Describer     = (*Provider)(nil)
	_ sdk.Authorizer    = (*Provider)(nil)
	_ sdk.HealthChecker = (*Provider)(nil)
)

var _ = Describe("Provider", func() {
	const (
		cluster      = "spoke-a"
		roleArn      = "arn:aws:iam::222222222222:role/vela-spoke-a"
		otherRoleArn = "arn:aws:iam::222222222222:role/vela-spoke-b"
		accountArn   = "arn:aws:iam::333333333333:role/vela-account"
		otherAccount = "arn:aws:iam::333333333333:role/vela-other"
	)
	var (
		ctx        context.Context
		fake       *fakeAWS
		clk        *clocktesting.FakeClock
		settings   Settings
		identities map[string]aws.CredentialsProvider
		cfg        Config
	)

	podCreds := staticCreds("AKIAPODFAKE", "pod-fake-secret", "pod-fake-session-token")
	irsaCreds := staticCreds("ASIAIRSAFAKE", "irsa-fake-secret", "irsa-fake-session-token")

	BeforeEach(func() {
		ctx = context.Background()
		fake = &fakeAWS{}
		clk = clocktesting.NewFakeClock(time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC))
		settings = Settings{
			AllowedRoles:    []string{"arn:aws:iam::222222222222:role/vela-{cluster}", accountArn},
			DefaultIdentity: IdentityPodIdentity,
		}
		identities = map[string]aws.CredentialsProvider{IdentityPodIdentity: podCreds, IdentityIRSA: irsaCreds}
		cfg = Config{ClusterName: "eks-spoke-a", Region: "us-west-2", RoleArn: roleArn, ExternalID: "ext-123"}
	})

	provider := func() *Provider { return New(settings, identities, fake, clk) }

	configJSON := func() []byte {
		b, err := json.Marshal(cfg)
		Expect(err).NotTo(HaveOccurred())
		return b
	}

	authorize := func() error {
		return provider().Authorize(ctx, sdk.AuthorizeRequest{Method: sdk.MethodGetCredential, Cluster: cluster, ConfigJSON: configJSON()})
	}

	getCredential := func() (sdk.Credential, error) {
		return provider().GetCredential(ctx, sdk.CredentialRequest{Cluster: cluster, ConfigJSON: configJSON()})
	}

	It("publishes SchemaJSON", func() {
		Expect(provider().Schema()).To(Equal([]byte(SchemaJSON)))
	})

	Describe("Authorize", func() {
		It("allows an allowed roleArn", func() {
			Expect(authorize()).To(Succeed())
		})

		It("allows an allowed roleArn with an allowed accountRoleArn", func() {
			cfg.AccountRoleArn = accountArn
			Expect(authorize()).To(Succeed())
		})

		DescribeTable("refuses a role chain outside the allowlist without calling AWS",
			func(role, account, refused string) {
				cfg.RoleArn, cfg.AccountRoleArn = role, account
				err := authorize()
				Expect(err).To(HaveOccurred())
				Expect(sdk.IsInvalidConfig(err)).To(BeFalse())
				Expect(sdk.IsUnavailable(err)).To(BeFalse())
				Expect(err.Error()).To(ContainSubstring(refused))
				Expect(fake.Calls()).To(BeEmpty())
				Expect(fake.Presigns()).To(BeEmpty())
				Expect(fake.Describes()).To(BeEmpty())
			},
			Entry("a roleArn for another cluster", otherRoleArn, "", otherRoleArn),
			Entry("an allowed roleArn with a disallowed accountRoleArn", roleArn, otherAccount, otherAccount),
			Entry("a disallowed roleArn with an allowed accountRoleArn", otherRoleArn, accountArn, otherRoleArn),
		)

		It("refuses an identity the pod does not have as invalid config", func() {
			delete(identities, IdentityIRSA)
			cfg.Identity = IdentityIRSA
			err := authorize()
			Expect(sdk.IsInvalidConfig(err)).To(BeTrue())
			Expect(err.Error()).To(ContainSubstring("irsa"))
		})

		It("refuses a default identity the pod does not have as invalid config", func() {
			delete(identities, IdentityIRSA)
			settings.DefaultIdentity = IdentityIRSA
			err := authorize()
			Expect(sdk.IsInvalidConfig(err)).To(BeTrue())
			Expect(err.Error()).To(ContainSubstring("irsa"))
		})
	})

	Describe("GetCredential", func() {
		It("returns an EKS token signed by the spoke session that lives 14 minutes", func() {
			cred, err := getCredential()
			Expect(err).NotTo(HaveOccurred())
			Expect(cred.Token).To(HavePrefix("k8s-aws-v1."))
			Expect(cred.Expiration).To(Equal(clk.Now().Add(14 * time.Minute)))

			calls := fake.Calls()
			Expect(calls).To(HaveLen(1))
			Expect(calls[0].CallerKey).To(Equal("AKIAPODFAKE"))
			Expect(aws.ToString(calls[0].In.RoleArn)).To(Equal(roleArn))
			Expect(fake.Presigns()).To(Equal([]presignCall{{CallerKey: "ASIA1", ClusterName: "eks-spoke-a"}}))
		})

		It("uses the IRSA source when the config asks for irsa", func() {
			cfg.Identity = IdentityIRSA
			_, err := getCredential()
			Expect(err).NotTo(HaveOccurred())
			Expect(fake.Calls()[0].CallerKey).To(Equal("ASIAIRSAFAKE"))
		})

		It("uses the default identity when the config names none", func() {
			settings.DefaultIdentity = IdentityIRSA
			_, err := getCredential()
			Expect(err).NotTo(HaveOccurred())
			Expect(fake.Calls()[0].CallerKey).To(Equal("ASIAIRSAFAKE"))
		})

		It("assumes the account role and then the spoke role", func() {
			cfg.AccountRoleArn = accountArn
			_, err := getCredential()
			Expect(err).NotTo(HaveOccurred())

			calls := fake.Calls()
			Expect(calls).To(HaveLen(2))
			Expect(aws.ToString(calls[0].In.RoleArn)).To(Equal(accountArn))
			Expect(calls[0].CallerKey).To(Equal("AKIAPODFAKE"))
			Expect(aws.ToString(calls[1].In.RoleArn)).To(Equal(roleArn))
			Expect(calls[1].CallerKey).To(Equal("ASIA1"))
			Expect(fake.Presigns()).To(Equal([]presignCall{{CallerKey: "ASIA2", ClusterName: "eks-spoke-a"}}))
		})

		DescribeTable("maps a presign failure and returns no token",
			func(presignErr error, kind []bool) {
				fake.PresignErr = presignErr
				cred, err := getCredential()
				Expect(err).To(HaveOccurred())
				Expect(cred).To(BeZero())
				Expect(err.Error()).To(HavePrefix("sts:PresignGetCallerIdentity for EKS cluster eks-spoke-a: "))
				Expect([]bool{sdk.IsPermissionDenied(err), sdk.IsInvalidConfig(err), sdk.IsUnavailable(err)}).To(Equal(kind))
				for _, s := range []string{"AKIAPODFAKE", "pod-fake-secret", "pod-fake-session-token", "ASIA1", "fake-secret-1", "fake-session-token-1", "ext-123"} {
					Expect(err.Error()).NotTo(ContainSubstring(s))
				}
			},
			Entry("AccessDenied", &smithy.GenericAPIError{Code: "AccessDenied", Message: "not authorized"}, []bool{true, false, false}),
			Entry("a plain error", errors.New("sign request: boom"), []bool{false, false, true}),
		)

		It("returns PermissionDenied when AssumeRole is refused", func() {
			fake.AssumeErr = &smithy.GenericAPIError{Code: "AccessDenied", Message: "not authorized"}
			_, err := getCredential()
			Expect(sdk.IsPermissionDenied(err)).To(BeTrue())
			Expect(err).To(MatchError("sts:AssumeRole for cluster spoke-a: AccessDenied: not authorized"))
			for _, s := range []string{"AKIAPODFAKE", "pod-fake-secret", "pod-fake-session-token", "ext-123"} {
				Expect(err.Error()).NotTo(ContainSubstring(s))
			}
		})
	})

	Describe("DescribeCluster", func() {
		describeCluster := func() (sdk.ClusterDescription, error) {
			return provider().DescribeCluster(ctx, sdk.DescribeRequest{Cluster: cluster, ConfigJSON: configJSON()})
		}

		It("describes the cluster with the spoke session", func() {
			fake.Cluster = eksCluster(types.ClusterStatusActive)
			d, err := describeCluster()
			Expect(err).NotTo(HaveOccurred())

			Expect(fake.Calls()).To(HaveLen(1))
			describes := fake.Describes()
			Expect(describes).To(HaveLen(1))
			Expect(aws.ToString(describes[0].In.Name)).To(Equal("eks-spoke-a"))
			Expect(describes[0].CallerKey).To(Equal("ASIA1"))

			want, err := describe(cluster, eksCluster(types.ClusterStatusActive))
			Expect(err).NotTo(HaveOccurred())
			Expect(d).To(Equal(want))
		})

		It("names the cluster when EKS answers without one", func() {
			fake.Cluster = &eks.DescribeClusterOutput{}
			_, err := describeCluster()
			Expect(sdk.IsUnavailable(err)).To(BeTrue())
			Expect(err).To(MatchError("eks:DescribeCluster for cluster spoke-a: no cluster in the answer"))
		})

		It("returns InvalidConfig when EKS does not know the cluster", func() {
			fake.DescribeErr = &smithy.GenericAPIError{Code: "ResourceNotFoundException", Message: "No cluster found for name: eks-spoke-a."}
			_, err := describeCluster()
			Expect(sdk.IsInvalidConfig(err)).To(BeTrue())
			Expect(err).To(MatchError("eks:DescribeCluster for cluster spoke-a: ResourceNotFoundException: No cluster found for name: eks-spoke-a."))
			for _, s := range []string{"ASIA1", "fake-secret-1", "fake-session-token-1", "ext-123"} {
				Expect(err.Error()).NotTo(ContainSubstring(s))
			}
		})
	})

	Describe("without Authorize", func() {
		describeCluster := func() error {
			_, err := provider().DescribeCluster(ctx, sdk.DescribeRequest{Cluster: cluster, ConfigJSON: configJSON()})
			return err
		}
		getCred := func() error {
			_, err := getCredential()
			return err
		}

		DescribeTable("refuses a role chain outside the allowlist as PermissionDenied without calling AWS",
			func(call func() error, role, account string) {
				fake.Cluster = eksCluster(types.ClusterStatusActive)
				cfg.RoleArn, cfg.AccountRoleArn = role, account
				err := call()
				Expect(sdk.IsPermissionDenied(err)).To(BeTrue())
				Expect(fake.Calls()).To(BeEmpty())
				Expect(fake.Presigns()).To(BeEmpty())
				Expect(fake.Describes()).To(BeEmpty())
			},
			Entry("GetCredential, disallowed roleArn", getCred, otherRoleArn, ""),
			Entry("GetCredential, disallowed accountRoleArn", getCred, roleArn, otherAccount),
			Entry("DescribeCluster, disallowed roleArn", describeCluster, otherRoleArn, ""),
			Entry("DescribeCluster, disallowed accountRoleArn", describeCluster, roleArn, otherAccount),
		)

		It("refuses an identity the pod does not have in GetCredential as invalid config without calling AWS", func() {
			delete(identities, IdentityIRSA)
			cfg.Identity = IdentityIRSA
			err := getCred()
			Expect(sdk.IsInvalidConfig(err)).To(BeTrue())
			Expect(fake.Calls()).To(BeEmpty())
			Expect(fake.Presigns()).To(BeEmpty())
		})
	})

	Describe("regions", func() {
		// No default region in these specs is eu-central-1.
		BeforeEach(func() {
			cfg.Region = "eu-central-1"
			cfg.AccountRoleArn = accountArn
			fake.Cluster = eksCluster(types.ClusterStatusActive)
		})

		It("builds every client of GetCredential for the config's region", func() {
			_, err := getCredential()
			Expect(err).NotTo(HaveOccurred())
			Expect(fake.Regions()).To(Equal([]clientRegion{{"sts", "eu-central-1"}, {"sts", "eu-central-1"}, {"presigner", "eu-central-1"}}))
		})

		It("builds every client of DescribeCluster for the config's region", func() {
			_, err := provider().DescribeCluster(ctx, sdk.DescribeRequest{Cluster: cluster, ConfigJSON: configJSON()})
			Expect(err).NotTo(HaveOccurred())
			Expect(fake.Regions()).To(Equal([]clientRegion{{"sts", "eu-central-1"}, {"sts", "eu-central-1"}, {"eks", "eu-central-1"}}))
		})
	})

	Describe("request checks before the allowlist", func() {
		type call func(cluster string) error
		authorizeFor := func(c string) error {
			return provider().Authorize(ctx, sdk.AuthorizeRequest{Method: sdk.MethodGetCredential, Cluster: c, ConfigJSON: configJSON()})
		}
		getCredFor := func(c string) error {
			_, err := provider().GetCredential(ctx, sdk.CredentialRequest{Cluster: c, ConfigJSON: configJSON()})
			return err
		}
		describeFor := func(c string) error {
			_, err := provider().DescribeCluster(ctx, sdk.DescribeRequest{Cluster: c, ConfigJSON: configJSON()})
			return err
		}
		expectNoAWS := func() {
			Expect(fake.Calls()).To(BeEmpty())
			Expect(fake.Presigns()).To(BeEmpty())
			Expect(fake.Describes()).To(BeEmpty())
		}

		DescribeTable("refuse a region of the wrong format as invalid config",
			func(c call, region string) {
				fake.Cluster = eksCluster(types.ClusterStatusActive)
				cfg.Region = region
				err := c(cluster)
				Expect(sdk.IsInvalidConfig(err)).To(BeTrue())
				Expect(err.Error()).To(ContainSubstring(region))
				expectNoAWS()
			},
			Entry("Authorize, upper case", call(authorizeFor), "US-WEST-2"),
			Entry("Authorize, a space", call(authorizeFor), "us west 2"),
			Entry("GetCredential, upper case", call(getCredFor), "US-WEST-2"),
			Entry("GetCredential, a slash", call(getCredFor), "us-west-2/x"),
			Entry("DescribeCluster, upper case", call(describeFor), "US-WEST-2"),
			Entry("DescribeCluster, a dot", call(describeFor), "us-west-2.example"),
		)

		DescribeTable("refuse an empty request cluster name as invalid config, even for a fixed entry",
			func(c call) {
				fake.Cluster = eksCluster(types.ClusterStatusActive)
				cfg.RoleArn = accountArn
				err := c("")
				Expect(sdk.IsInvalidConfig(err)).To(BeTrue())
				Expect(err.Error()).To(ContainSubstring("cluster name"))
				expectNoAWS()
			},
			Entry("Authorize", call(authorizeFor)),
			Entry("GetCredential", call(getCredFor)),
			Entry("DescribeCluster", call(describeFor)),
		)
	})

	Describe("a hub identity that fails to retrieve", func() {
		describeCluster := func() error {
			_, err := provider().DescribeCluster(ctx, sdk.DescribeRequest{Cluster: cluster, ConfigJSON: configJSON()})
			return err
		}
		getCred := func() error {
			_, err := getCredential()
			return err
		}

		DescribeTable("is Unavailable, names the identity and calls no AssumeRole",
			func(call func() error, hubErr error) {
				fake.Cluster = eksCluster(types.ClusterStatusActive)
				identities[IdentityPodIdentity] = aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
					return aws.Credentials{}, hubErr
				})
				err := call()
				Expect(sdk.IsUnavailable(err)).To(BeTrue())
				Expect(sdk.IsPermissionDenied(err)).To(BeFalse())
				Expect(err.Error()).To(HavePrefix("hub identity podIdentity: "))
				Expect(fake.Calls()).To(BeEmpty())
				Expect(fake.Presigns()).To(BeEmpty())
				Expect(fake.Describes()).To(BeEmpty())
			},
			Entry("GetCredential, AccessDenied API error", getCred, &smithy.GenericAPIError{Code: "AccessDenied", Message: "Not authorized to perform sts:AssumeRoleWithWebIdentity"}),
			Entry("GetCredential, plain error", getCred, errors.New("dial tcp: connection refused")),
			Entry("DescribeCluster, AccessDenied API error", describeCluster, &smithy.GenericAPIError{Code: "AccessDenied", Message: "Not authorized to perform sts:AssumeRoleWithWebIdentity"}),
			Entry("DescribeCluster, plain error", describeCluster, errors.New("dial tcp: connection refused")),
		)
	})

	Describe("Check", func() {
		It("passes when every identity source retrieves", func() {
			Expect(provider().Check(ctx)).To(Succeed())
		})

		It("fails naming the identity whose source fails", func() {
			identities[IdentityIRSA] = aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
				return aws.Credentials{}, errors.New("token file missing")
			})
			err := provider().Check(ctx)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("irsa"))
		})

		It("returns the context's error promptly when the context is cancelled", func() {
			identities[IdentityPodIdentity] = aws.CredentialsProviderFunc(func(c context.Context) (aws.Credentials, error) {
				<-c.Done()
				return aws.Credentials{}, c.Err()
			})
			cancelled, cancel := context.WithCancel(ctx)
			cancel()
			done := make(chan error, 1)
			go func() { done <- provider().Check(cancelled) }()
			var err error
			Eventually(done).WithTimeout(time.Second).Should(Receive(&err))
			Expect(errors.Is(err, context.Canceled)).To(BeTrue())
		})
	})

	It("logs no token or secret", func() {
		var buf bytes.Buffer
		previous := slog.Default()
		slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
		DeferCleanup(func() { slog.SetDefault(previous) })

		cred, err := getCredential()
		Expect(err).NotTo(HaveOccurred())
		fake.AssumeErr = &smithy.GenericAPIError{Code: "AccessDenied", Message: "not authorized"}
		_, err = getCredential()
		Expect(err).To(HaveOccurred())

		log := buf.String()
		Expect(log).NotTo(ContainSubstring(cred.Token))
		for _, s := range []string{
			"AKIAPODFAKE", "pod-fake-secret", "pod-fake-session-token",
			"ASIAIRSAFAKE", "irsa-fake-secret", "irsa-fake-session-token",
			"ASIA1", "fake-secret-1", "fake-session-token-1",
		} {
			Expect(log).NotTo(ContainSubstring(s))
		}
	})
})
