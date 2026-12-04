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
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/oam-dev/cluster-gateway/credential-providers/sdk"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("SchemaJSON", func() {
	It("is valid JSON that requires exactly the four keys", func() {
		var schema struct {
			Required []string `json:"required"`
		}
		Expect(json.Unmarshal([]byte(SchemaJSON), &schema)).To(Succeed())
		Expect(schema.Required).To(ConsistOf("clusterName", "region", "roleArn", "externalId"))
	})
})

var _ = Describe("decodeConfig", func() {
	It("fills every field", func() {
		cfg, err := decodeConfig([]byte(`{"clusterName":"c","region":"us-west-2","roleArn":"arn:aws:iam::222222222222:role/vela-c","externalId":"x","identity":"irsa"}`))
		Expect(err).NotTo(HaveOccurred())
		Expect(cfg).To(Equal(Config{
			ClusterName: "c",
			Region:      "us-west-2",
			RoleArn:     "arn:aws:iam::222222222222:role/vela-c",
			ExternalID:  "x",
			Identity:    IdentityIRSA,
		}))
	})

	It("marks garbage as invalid config", func() {
		_, err := decodeConfig([]byte("not json"))
		Expect(err).To(HaveOccurred())
		Expect(sdk.IsInvalidConfig(err)).To(BeTrue())
	})
})

var _ = Describe("LoadSettings", func() {
	write := func(content string) string {
		path := filepath.Join(GinkgoT().TempDir(), "settings.yaml")
		Expect(os.WriteFile(path, []byte(content), 0o600)).To(Succeed())
		return path
	}

	It("returns the allowed roles and defaults the identity to podIdentity", func() {
		s, err := LoadSettings(write("allowedRoles:\n- arn:aws:iam::222222222222:role/vela-{cluster}\n- arn:aws:iam::111111111111:role/other\n"))
		Expect(err).NotTo(HaveOccurred())
		Expect(s.AllowedRoles).To(Equal([]string{"arn:aws:iam::222222222222:role/vela-{cluster}", "arn:aws:iam::111111111111:role/other"}))
		Expect(s.DefaultIdentity).To(Equal(IdentityPodIdentity))
	})

	It("keeps defaultIdentity irsa", func() {
		s, err := LoadSettings(write("allowedRoles: [\"arn:aws:iam::222222222222:role/a\"]\ndefaultIdentity: irsa\n"))
		Expect(err).NotTo(HaveOccurred())
		Expect(s.DefaultIdentity).To(Equal(IdentityIRSA))
	})

	It("fails on a missing file", func() {
		_, err := LoadSettings(filepath.Join(GinkgoT().TempDir(), "absent.yaml"))
		Expect(err).To(MatchError(ContainSubstring("absent.yaml")))
	})

	DescribeTable("rejects bad settings",
		func(content, want string) {
			_, err := LoadSettings(write(content))
			Expect(err).To(MatchError(ContainSubstring(want)))
		},
		Entry("empty file", "", "is empty"),
		Entry("allowedRoles missing", "defaultIdentity: irsa\n", "allowedRoles must not be empty"),
		Entry("allowedRoles empty", "allowedRoles: []\n", "allowedRoles must not be empty"),
		Entry("an empty entry", "allowedRoles: [\"arn:aws:iam::222222222222:role/a\", \"\"]\n", "allowedRoles[1] is empty"),
		Entry("unknown defaultIdentity", "allowedRoles: [\"arn:aws:iam::222222222222:role/a\"]\ndefaultIdentity: other\n", `defaultIdentity "other"`),
		Entry("unknown key", "allowedRole: [a]\n", `unknown field "allowedRole"`),
		Entry("an entry without the ARN prefix", "allowedRoles: [\"role/vela-*\"]\n", `allowedRoles[0] "role/vela-*" is not a role ARN`),
		Entry("a whitespace entry", "allowedRoles: [\"arn:aws:iam::222222222222:role/a\", \" \"]\n", `allowedRoles[1] " " has leading or trailing whitespace`),
		Entry("an entry with leading whitespace", "allowedRoles: [\" arn:aws:iam::222222222222:role/a\"]\n", `allowedRoles[0] " arn:aws:iam::222222222222:role/a" has leading or trailing whitespace`),
		Entry("an entry with trailing whitespace", "allowedRoles: [\"arn:aws:iam::222222222222:role/a \"]\n", `allowedRoles[0] "arn:aws:iam::222222222222:role/a " has leading or trailing whitespace`),
		Entry("a short account ID", "allowedRoles: [\"arn:aws:iam::123:role/x\"]\n", `allowedRoles[0] "arn:aws:iam::123:role/x" is not a role ARN`),
		Entry("the placeholder alone", "allowedRoles: [\"{cluster}\"]\n", `allowedRoles[0] "{cluster}" is not a role ARN`),
	)

	DescribeTable("accepts role ARN entries",
		func(entry string) {
			s, err := LoadSettings(write("allowedRoles: [\"" + entry + "\"]\n"))
			Expect(err).NotTo(HaveOccurred())
			Expect(s.AllowedRoles).To(Equal([]string{entry}))
		},
		Entry("with the placeholder", "arn:aws:iam::222222222222:role/vela-{cluster}"),
		Entry("in another partition, with a path", "arn:aws-cn:iam::222222222222:role/path/vela"),
	)
})
