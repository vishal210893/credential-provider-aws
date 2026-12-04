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
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Identities", func() {
	var (
		env       map[string]string
		mu        sync.Mutex
		authSeen  []string
		agent     *httptest.Server
		tokenFile string
		expiresIn time.Duration
		hang      bool
		release   chan struct{}
	)

	getenv := func(k string) string { return env[k] }

	lastAuth := func() string {
		mu.Lock()
		defer mu.Unlock()
		Expect(authSeen).NotTo(BeEmpty())
		return authSeen[len(authSeen)-1]
	}

	BeforeEach(func() {
		env = map[string]string{}
		mu.Lock()
		authSeen = nil
		mu.Unlock()
		expiresIn, hang, release = time.Hour, false, make(chan struct{})
		agent = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			authSeen = append(authSeen, r.Header.Get("Authorization"))
			mu.Unlock()
			if hang {
				select {
				case <-r.Context().Done():
				case <-release:
				}
				return
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"AccessKeyId":"AKIDPOD","SecretAccessKey":"s","Token":"t","Expiration":%q}`,
				time.Now().Add(expiresIn).UTC().Format(time.RFC3339))
		}))
		DeferCleanup(agent.Close)
		DeferCleanup(func() { close(release) })
		tokenFile = filepath.Join(GinkgoT().TempDir(), "eks-pod-identity-token")
		Expect(os.WriteFile(tokenFile, []byte("pod-token-one"), 0o600)).To(Succeed())
	})

	setPodIdentity := func() {
		env["AWS_CONTAINER_CREDENTIALS_FULL_URI"] = agent.URL + "/v1/credentials"
		env["AWS_CONTAINER_AUTHORIZATION_TOKEN_FILE"] = tokenFile
	}
	setIRSA := func() {
		env["AWS_WEB_IDENTITY_TOKEN_FILE"] = filepath.Join(GinkgoT().TempDir(), "web-identity-token")
		env["AWS_ROLE_ARN"] = "arn:aws:iam::123456789012:role/provider"
		env["AWS_REGION"] = "us-east-1"
	}

	It("builds only podIdentity from the Pod Identity variables and sends the token file as Authorization", func() {
		setPodIdentity()
		m, err := Identities(getenv)
		Expect(err).NotTo(HaveOccurred())
		Expect(m).To(HaveLen(1))
		Expect(m).To(HaveKey(IdentityPodIdentity))

		creds, err := m[IdentityPodIdentity].Retrieve(context.Background())
		Expect(err).NotTo(HaveOccurred())
		Expect(creds.AccessKeyID).To(Equal("AKIDPOD"))
		Expect(lastAuth()).To(Equal("pod-token-one"))
	})

	It("reads the token file again on every retrieval", func() {
		setPodIdentity()
		m, err := Identities(getenv)
		Expect(err).NotTo(HaveOccurred())
		_, err = m[IdentityPodIdentity].Retrieve(context.Background())
		Expect(err).NotTo(HaveOccurred())

		Expect(os.WriteFile(tokenFile, []byte("pod-token-two"), 0o600)).To(Succeed())
		m[IdentityPodIdentity].(*aws.CredentialsCache).Invalidate()
		_, err = m[IdentityPodIdentity].Retrieve(context.Background())
		Expect(err).NotTo(HaveOccurred())
		Expect(lastAuth()).To(Equal("pod-token-two"))
	})

	DescribeTable("fails without leaking the previous token when the token file is unusable",
		func(breakFile func()) {
			setPodIdentity()
			m, err := Identities(getenv)
			Expect(err).NotTo(HaveOccurred())
			_, err = m[IdentityPodIdentity].Retrieve(context.Background())
			Expect(err).NotTo(HaveOccurred())

			breakFile()
			m[IdentityPodIdentity].(*aws.CredentialsCache).Invalidate()
			_, err = m[IdentityPodIdentity].Retrieve(context.Background())
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).NotTo(ContainSubstring("pod-token-one"))
		},
		Entry("missing", func() { Expect(os.Remove(tokenFile)).To(Succeed()) }),
		Entry("empty", func() { Expect(os.WriteFile(tokenFile, nil, 0o600)).To(Succeed()) }),
	)

	It("gives up on an agent that accepts the request and never answers", func() {
		previous := hubTimeout
		hubTimeout = 100 * time.Millisecond
		DeferCleanup(func() { hubTimeout = previous })
		hang = true
		setPodIdentity()
		m, err := Identities(getenv)
		Expect(err).NotTo(HaveOccurred())

		done := make(chan error, 1)
		go func() {
			_, err := m[IdentityPodIdentity].Retrieve(context.Background())
			done <- err
		}()
		Eventually(done).WithTimeout(5 * time.Second).Should(Receive(HaveOccurred()))
	})

	It("refreshes credentials that expire within a minute", func() {
		expiresIn = 30 * time.Second
		setPodIdentity()
		m, err := Identities(getenv)
		Expect(err).NotTo(HaveOccurred())
		for range 2 {
			_, err = m[IdentityPodIdentity].Retrieve(context.Background())
			Expect(err).NotTo(HaveOccurred())
		}
		mu.Lock()
		defer mu.Unlock()
		Expect(authSeen).To(HaveLen(2))
	})

	It("builds only irsa from the IRSA variables and AWS_REGION", func() {
		setIRSA()
		m, err := Identities(getenv)
		Expect(err).NotTo(HaveOccurred())
		Expect(m).To(HaveLen(1))
		Expect(m).To(HaveKey(IdentityIRSA))
		Expect(m[IdentityIRSA]).To(BeAssignableToTypeOf(&aws.CredentialsCache{}))
	})

	It("builds both and lists them podIdentity first", func() {
		setPodIdentity()
		setIRSA()
		m, err := Identities(getenv)
		Expect(err).NotTo(HaveOccurred())
		Expect(m).To(HaveLen(2))
		Expect(IdentityNames(m)).To(Equal([]string{IdentityPodIdentity, IdentityIRSA}))
	})

	It("fails naming all four identity variables when nothing is set", func() {
		_, err := Identities(getenv)
		Expect(err).To(HaveOccurred())
		for _, v := range []string{"AWS_CONTAINER_CREDENTIALS_FULL_URI", "AWS_CONTAINER_AUTHORIZATION_TOKEN_FILE", "AWS_WEB_IDENTITY_TOKEN_FILE", "AWS_ROLE_ARN"} {
			Expect(err.Error()).To(ContainSubstring(v))
		}
	})

	It("fails naming AWS_REGION when the IRSA variables are set without it", func() {
		setIRSA()
		delete(env, "AWS_REGION")
		_, err := Identities(getenv)
		Expect(err).To(MatchError(ContainSubstring("AWS_REGION")))
	})

	DescribeTable("leaves irsa out when only half of its variables are set",
		func(drop string) {
			setIRSA()
			delete(env, drop)
			_, err := Identities(getenv)
			Expect(err).To(MatchError(ContainSubstring("AWS_CONTAINER_CREDENTIALS_FULL_URI")))

			setPodIdentity()
			m, err := Identities(getenv)
			Expect(err).NotTo(HaveOccurred())
			Expect(m).NotTo(HaveKey(IdentityIRSA))
		},
		Entry("no AWS_ROLE_ARN", "AWS_ROLE_ARN"),
		Entry("no AWS_WEB_IDENTITY_TOKEN_FILE", "AWS_WEB_IDENTITY_TOKEN_FILE"),
	)

	It("builds podIdentity without an Authorization header when there is no token file variable", func() {
		setPodIdentity()
		delete(env, "AWS_CONTAINER_AUTHORIZATION_TOKEN_FILE")
		m, err := Identities(getenv)
		Expect(err).NotTo(HaveOccurred())
		Expect(m).To(HaveKey(IdentityPodIdentity))
		_, err = m[IdentityPodIdentity].Retrieve(context.Background())
		Expect(err).NotTo(HaveOccurred())
		Expect(lastAuth()).To(BeEmpty())
	})
})
