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

package chart_test

import (
	"os"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

const name = "credential-provider-aws"

var _ = Describe("render", func() {
	It("fails when helm is not on the PATH", func() {
		DeferCleanup(os.Setenv, "PATH", os.Getenv("PATH"))
		Expect(os.Setenv("PATH", "")).To(Succeed())

		_, err := render(name, "vela-system", minimal)
		Expect(err).To(MatchError(ContainSubstring("helm was not found")))
	})
})

var _ = Describe("guards", func() {
	DescribeTable("refuse to render and name the value",
		func(namespace, values, message string) {
			objs, err := render(name, namespace, values)
			Expect(err).To(MatchError(ContainSubstring(message)))
			Expect(objs).To(BeEmpty())
		},
		Entry("release namespace differs from gateway.secretNamespace", "other", "", "gateway.secretNamespace (vela-system) must equal the release namespace (other)"),
		Entry("allowedRoles missing", "vela-system", "", "allowedRoles must be a list"),
		Entry("allowedRoles empty", "vela-system", "allowedRoles: []\n", "allowedRoles must be a list"),
		Entry("allowedRoles a string", "vela-system", "allowedRoles: \"arn:aws:iam::222222222222:role/vela-{cluster}\"\n", "allowedRoles must be a list"),
		Entry("allowedRoles entry not a string", "vela-system", "allowedRoles:\n  - 5\n", "allowedRoles[0] must be a string"),
		Entry("allowedRoles entry empty", "vela-system", "allowedRoles:\n  - \"\"\n", "allowedRoles[0] is empty"),
		Entry("allowedRoles entry with a leading space", "vela-system", minimal+"  - \" arn:aws:iam::222222222222:role/vela\"\n", "allowedRoles[1] has leading or trailing whitespace"),
		Entry("allowedRoles entry with a trailing space", "vela-system", minimal+"  - \"arn:aws:iam::222222222222:role/vela \"\n", "allowedRoles[1] has leading or trailing whitespace"),
		Entry("allowedRoles entry without an ARN prefix", "vela-system", minimal+"  - role/vela-x\n", "allowedRoles[1] is not a role ARN"),
		Entry("allowedRoles entry with a short account ID", "vela-system", minimal+"  - arn:aws:iam::22222222222:role/vela\n", "allowedRoles[1] is not a role ARN"),
		Entry("allowedRoles entry that is only {cluster}", "vela-system", minimal+"  - \"{cluster}\"\n", "allowedRoles[1] is not a role ARN"),
		Entry("defaultIdentity unknown", "vela-system", minimal+"defaultIdentity: IRSA\n", "defaultIdentity (IRSA) must be podIdentity, irsa or empty"),
		Entry("replicas 0", "vela-system", minimal+"replicas: 0\n", "replicas must be at least 1"),
		Entry("replicas not whole", "vela-system", minimal+"replicas: 1.5\n", "replicas must be a whole number"),
		Entry("replicas a string", "vela-system", minimal+"replicas: \"2\"\n", "replicas must be a number"),
		Entry("gateway.serviceAccount empty", "vela-system", minimal+"gateway:\n  serviceAccount: \"\"\n", "gateway.serviceAccount must be set"),
		Entry("gateway.serviceAccount blank", "vela-system", minimal+"gateway:\n  serviceAccount: \"  \"\n", "gateway.serviceAccount (  ) must be a DNS-1123 label"),
		Entry("gateway.serviceAccount a full username", "vela-system", minimal+"gateway:\n  serviceAccount: system:serviceaccount:vela-system:gw\n", "gateway.serviceAccount (system:serviceaccount:vela-system:gw) must be a DNS-1123 label"),
		Entry("gateway.serviceAccount longer than 63", "vela-system", minimal+"gateway:\n  serviceAccount: "+strings.Repeat("a", 64)+"\n", "must be a DNS-1123 label"),
		Entry("gateway.namespace not a label", "vela-system", minimal+"gateway:\n  namespace: GW_NS\n", "gateway.namespace (GW_NS) must be a DNS-1123 label"),
		Entry("gateway.namespace longer than 63", "vela-system", minimal+"gateway:\n  namespace: "+strings.Repeat("a", 64)+"\n", "gateway.namespace ("+strings.Repeat("a", 64)+") must be a DNS-1123 label"),
		Entry("gateway.secretNamespace not a label", "Vela_System", minimal+"gateway:\n  secretNamespace: Vela_System\n", "gateway.secretNamespace (Vela_System) must be a DNS-1123 label"),
		Entry("leaderElection.leaseDuration a number", "vela-system", minimal+"leaderElection:\n  leaseDuration: 15\n", "leaderElection.leaseDuration (15) must be a duration"),
		Entry("leaderElection.renewDeadline without a unit", "vela-system", minimal+"leaderElection:\n  renewDeadline: \"10\"\n", "leaderElection.renewDeadline (10) must be a duration"),
		Entry("leaderElection.retryPeriod with a space", "vela-system", minimal+"leaderElection:\n  retryPeriod: 2 s\n", "leaderElection.retryPeriod (2 s) must be a duration"),
		Entry("healthCheckInterval with a long unit", "vela-system", minimal+"healthCheckInterval: 30sec\n", "healthCheckInterval (30sec) must be a duration"),
	)

	DescribeTable("accept the values the binary accepts",
		func(values string) {
			_, err := render(name, "vela-system", values)
			Expect(err).NotTo(HaveOccurred())
		},
		Entry("an aws-cn role with a path", "allowedRoles:\n  - arn:aws-cn:iam::222222222222:role/path/vela\n"),
		Entry("an aws-us-gov role with {cluster}", "allowedRoles:\n  - arn:aws-us-gov:iam::222222222222:role/vela-{cluster}\n"),
		Entry("{cluster} in the middle of the role name", "allowedRoles:\n  - arn:aws:iam::222222222222:role/vela-{cluster}-provider\n"),
		Entry("replicas 2 from a values file", minimal+"replicas: 2\n"),
		Entry("compound and millisecond durations", minimal+"leaderElection:\n  leaseDuration: 1m30s\n  renewDeadline: 45s\n  retryPeriod: 500ms\nhealthCheckInterval: 1h\n"),
		Entry("a 63-character gateway ServiceAccount", minimal+"gateway:\n  serviceAccount: "+strings.Repeat("a", 63)+"\n"),
	)

	It("accepts replicas from --set, which reach the templates as int64", func() {
		_, err := helmTemplate(name, "vela-system", minimal, "--set", "replicas=2")
		Expect(err).NotTo(HaveOccurred())

		_, err = helmTemplate(name, "vela-system", minimal, "--set", "replicas=0")
		Expect(err).To(MatchError(ContainSubstring("replicas must be at least 1")))
	})

	It("renders minimal in vela-system", func() {
		objs, err := render(name, "vela-system", minimal)
		Expect(err).NotTo(HaveOccurred())
		Expect(objs.kinds()).To(ContainElements("ServiceAccount/"+name, "ConfigMap/"+name))
	})

	It("keeps the fixed names for another release in another namespace", func() {
		objs, err := render("my-release", "hub-system", minimal+"gateway:\n  secretNamespace: hub-system\n")
		Expect(err).NotTo(HaveOccurred())
		Expect(objs.kinds()).To(ContainElements("ServiceAccount/"+name, "ConfigMap/"+name))
		for _, kind := range []string{"ServiceAccount", "ConfigMap"} {
			obj := objs.one(kind, name)
			Expect(obj.GetNamespace()).To(Equal("hub-system"), kind)
		}
	})
})
