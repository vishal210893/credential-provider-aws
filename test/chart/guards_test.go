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
		func(namespace, values, value string) {
			objs, err := render(name, namespace, values)
			Expect(err).To(MatchError(ContainSubstring(value)))
			Expect(objs).To(BeEmpty())
		},
		Entry("release namespace differs from gateway.secretNamespace", "other", "", "gateway.secretNamespace"),
		Entry("allowedRoles missing", "vela-system", "", "allowedRoles"),
		Entry("allowedRoles empty", "vela-system", "allowedRoles: []\n", "allowedRoles"),
		Entry("allowedRoles a string", "vela-system", "allowedRoles: \"arn:aws:iam::222222222222:role/vela-{cluster}\"\n", "allowedRoles"),
		Entry("defaultIdentity unknown", "vela-system", minimal+"defaultIdentity: IRSA\n", "defaultIdentity"),
		Entry("replicas 0", "vela-system", minimal+"replicas: 0\n", "replicas"),
		Entry("replicas a string", "vela-system", minimal+"replicas: \"2\"\n", "replicas"),
		Entry("gateway.serviceAccount empty", "vela-system", minimal+"gateway:\n  serviceAccount: \"\"\n", "gateway.serviceAccount"),
	)

	It("accepts replicas from --set, which reach the templates as int64", func() {
		_, err := helmTemplate(name, "vela-system", minimal, "--set", "replicas=2")
		Expect(err).NotTo(HaveOccurred())

		_, err = helmTemplate(name, "vela-system", minimal, "--set", "replicas=0")
		Expect(err).To(MatchError(ContainSubstring("replicas")))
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
