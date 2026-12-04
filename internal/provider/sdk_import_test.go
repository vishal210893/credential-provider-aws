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
