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
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Settings.allows", func() {
	const (
		templated = "arn:aws:iam::222222222222:role/vela-{cluster}"
		fixed     = "arn:aws:iam::222222222222:role/fixed"
	)

	DescribeTable("matches a role ARN against the allowlist for a cluster",
		func(entry, roleArn, cluster string, want bool) {
			s := Settings{AllowedRoles: []string{entry}}
			Expect(s.allows(roleArn, cluster)).To(Equal(want))
		},
		Entry("placeholder filled with the cluster", templated, "arn:aws:iam::222222222222:role/vela-spoke-b", "spoke-b", true),
		Entry("another cluster's role", templated, "arn:aws:iam::222222222222:role/vela-spoke-c", "spoke-b", false),
		Entry("a longer role name", templated, "arn:aws:iam::222222222222:role/vela-spoke-b-admin", "spoke-b", false),
		Entry("the bare prefix", templated, "arn:aws:iam::222222222222:role/vela-", "spoke-b", false),
		Entry("the literal placeholder", templated, templated, "spoke-b", false),
		Entry("identical ARN without a placeholder", fixed, fixed, "spoke-b", true),
		Entry("identical ARN without a placeholder, other cluster", fixed, fixed, "spoke-z", true),
		Entry("different ARN without a placeholder", fixed, "arn:aws:iam::222222222222:role/fixed2", "spoke-b", false),
		Entry("cluster with a dot is literal", templated, "arn:aws:iam::222222222222:role/vela-axb", "a.b", false),
		Entry("cluster with a dot matches itself", templated, "arn:aws:iam::222222222222:role/vela-a.b", "a.b", true),
		Entry("cluster with a star is refused", templated, "arn:aws:iam::222222222222:role/vela-a*", "a*", false),
		Entry("bare placeholder entry with a full ARN as cluster", "{cluster}", "arn:aws:iam::999999999999:role/evil", "arn:aws:iam::999999999999:role/evil", false),
		Entry("cluster with a slash", templated, "arn:aws:iam::222222222222:role/vela-x/admin", "x/admin", false),
		Entry("cluster that is the placeholder", templated, templated, "{cluster}", false),
		Entry("cluster with a space", templated, "arn:aws:iam::222222222222:role/vela-a b", "a b", false),
		Entry("cluster with a colon", templated, "arn:aws:iam::222222222222:role/vela-a:b", "a:b", false),
		Entry("cluster with underscore, dot and dash", templated, "arn:aws:iam::222222222222:role/vela-spoke_1.eu-west", "spoke_1.eu-west", true),
		Entry("empty role ARN", templated, "", "spoke-b", false),
		Entry("empty role ARN against a fixed entry", fixed, "", "spoke-b", false),
		Entry("placeholder entry with an empty cluster", templated, "arn:aws:iam::222222222222:role/vela-", "", false),
		Entry("fixed entry with an empty cluster", fixed, fixed, "", true),
	)

	It("refuses everything when AllowedRoles is nil", func() {
		Expect(Settings{}.allows("arn:aws:iam::222222222222:role/vela-spoke-b", "spoke-b")).To(BeFalse())
	})

	It("allows a role matching any entry in the list", func() {
		s := Settings{AllowedRoles: []string{fixed, templated}}
		Expect(s.allows("arn:aws:iam::222222222222:role/vela-spoke-b", "spoke-b")).To(BeTrue())
	})
})

var _ = Describe("sessionName", func() {
	DescribeTable("builds the STS role session name",
		func(cluster, want string) {
			Expect(sessionName(cluster)).To(Equal(want))
		},
		Entry("plain cluster name", "spoke-b", "vela-spoke-b"),
		Entry("disallowed characters become dashes", "team a/spoke#1", "vela-team-a-spoke-1"),
		Entry("allowed characters and digits are kept", "a+b=c,d.e@f-0123456789", "vela-a+b=c,d.e@f-0123456789"),
	)

	It("caps a long cluster name at 64 characters", func() {
		name := sessionName(strings.Repeat("x", 100))
		Expect(name).To(HaveLen(64))
		Expect(name).To(HavePrefix("vela-"))
	})
})
