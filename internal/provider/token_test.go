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
	"encoding/base64"
	"net/url"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("eksToken", func() {
	const secret = "fake-secret-access-key-do-not-leak"
	var ctx context.Context

	BeforeEach(func() { ctx = context.Background() })

	presigner := func(sessionToken string) presignAPI {
		return NewClients().Presigner("us-west-2", staticCreds("ASIAFAKEKEY", secret, sessionToken))
	}

	decode := func(token string) *url.URL {
		Expect(token).To(HavePrefix("k8s-aws-v1."))
		payload := strings.TrimPrefix(token, "k8s-aws-v1.")
		Expect(payload).NotTo(ContainSubstring("="))
		raw, err := base64.RawURLEncoding.DecodeString(payload)
		Expect(err).NotTo(HaveOccurred())
		u, err := url.Parse(string(raw))
		Expect(err).NotTo(HaveOccurred())
		return u
	}

	It("presigns a GetCallerIdentity URL bound to the cluster", func() {
		token, err := eksToken(ctx, presigner(""), "eks-spoke-a")
		Expect(err).NotTo(HaveOccurred())

		u := decode(token)
		Expect(u.Scheme).To(Equal("https"))
		Expect(u.Host).To(Equal("sts.us-west-2.amazonaws.com"))
		Expect(u.Path).To(Equal("/"))
		q := u.Query()
		Expect(q.Get("Action")).To(Equal("GetCallerIdentity"))
		Expect(q.Get("Version")).To(Equal("2011-06-15"))
		Expect(q.Get("X-Amz-Expires")).To(Equal("900"))
		Expect(q.Get("X-Amz-Signature")).NotTo(BeEmpty())
		Expect(strings.Split(q.Get("X-Amz-SignedHeaders"), ";")).To(ContainElement("x-k8s-aws-id"))
		Expect(q.Has("X-Amz-Security-Token")).To(BeFalse())
	})

	It("puts the session token of session credentials in the URL", func() {
		token, err := eksToken(ctx, presigner("fake-session-token"), "eks-spoke-a")
		Expect(err).NotTo(HaveOccurred())
		Expect(decode(token).Query().Get("X-Amz-Security-Token")).To(Equal("fake-session-token"))
	})

	It("rejects an empty cluster name", func() {
		_, err := eksToken(ctx, presigner(""), "")
		Expect(err).To(HaveOccurred())
	})

	It("signs different cluster names differently", func() {
		a, err := eksToken(ctx, presigner(""), "eks-spoke-a")
		Expect(err).NotTo(HaveOccurred())
		b, err := eksToken(ctx, presigner(""), "eks-spoke-b")
		Expect(err).NotTo(HaveOccurred())
		Expect(decode(a).Query().Get("X-Amz-Signature")).NotTo(Equal(decode(b).Query().Get("X-Amz-Signature")))
	})

	It("never puts the secret access key in the token", func() {
		token, err := eksToken(ctx, presigner("fake-session-token"), "eks-spoke-a")
		Expect(err).NotTo(HaveOccurred())
		Expect(token).NotTo(ContainSubstring(secret))
		Expect(decode(token).String()).NotTo(ContainSubstring(secret))
	})
})
