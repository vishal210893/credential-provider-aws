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
	"errors"

	"github.com/oam-dev/cluster-gateway/credential-providers/sdk"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

type fakeP struct{}

func (fakeP) Schema() []byte { return []byte(`{}`) }

func (fakeP) GetCredential(context.Context, sdk.CredentialRequest) (sdk.Credential, error) {
	return sdk.Credential{}, nil
}

var _ sdk.Provider = fakeP{}

var _ = Describe("SDK import", func() {
	It("marks an error as invalid config", func() {
		Expect(sdk.IsInvalidConfig(sdk.InvalidConfig(errors.New("x")))).To(BeTrue())
	})
})
