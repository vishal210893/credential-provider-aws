package provider

import (
	"context"
	"errors"
	"fmt"

	"github.com/aws/smithy-go"
	"github.com/oam-dev/cluster-gateway/credential-providers/sdk"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("awsError", func() {
	apiErr := func(code string) error {
		return &smithy.GenericAPIError{Code: code, Message: "boom"}
	}

	DescribeTable("maps AWS errors to SDK error kinds",
		func(err error, is func(error) bool, text string) {
			got := awsError("sts:AssumeRole", err)
			Expect(is(got)).To(BeTrue())
			Expect(got).To(MatchError(text))
		},
		Entry("AccessDenied", apiErr("AccessDenied"), sdk.IsPermissionDenied, "sts:AssumeRole: AccessDenied: boom"),
		Entry("AccessDeniedException", apiErr("AccessDeniedException"), sdk.IsPermissionDenied, "sts:AssumeRole: AccessDeniedException: boom"),
		Entry("UnauthorizedOperation", apiErr("UnauthorizedOperation"), sdk.IsPermissionDenied, "sts:AssumeRole: UnauthorizedOperation: boom"),
		Entry("ValidationError", apiErr("ValidationError"), sdk.IsInvalidConfig, "sts:AssumeRole: ValidationError: boom"),
		Entry("InvalidParameterException", apiErr("InvalidParameterException"), sdk.IsInvalidConfig, "sts:AssumeRole: InvalidParameterException: boom"),
		Entry("MalformedPolicyDocument", apiErr("MalformedPolicyDocument"), sdk.IsInvalidConfig, "sts:AssumeRole: MalformedPolicyDocument: boom"),
		Entry("ResourceNotFoundException", apiErr("ResourceNotFoundException"), sdk.IsInvalidConfig, "sts:AssumeRole: ResourceNotFoundException: boom"),
		Entry("Throttling", apiErr("Throttling"), sdk.IsUnavailable, "sts:AssumeRole: Throttling: boom"),
		Entry("ServiceUnavailable", apiErr("ServiceUnavailable"), sdk.IsUnavailable, "sts:AssumeRole: ServiceUnavailable: boom"),
		Entry("InternalFailure", apiErr("InternalFailure"), sdk.IsUnavailable, "sts:AssumeRole: InternalFailure: boom"),
		Entry("an unknown code", apiErr("SomethingNew"), sdk.IsUnavailable, "sts:AssumeRole: SomethingNew: boom"),
		Entry("context.DeadlineExceeded", context.DeadlineExceeded, sdk.IsUnavailable, "sts:AssumeRole: context deadline exceeded"),
		Entry("a plain error", errors.New("dial tcp: timeout"), sdk.IsUnavailable, "sts:AssumeRole: dial tcp: timeout"),
		Entry("a wrapped API error maps by its code", fmt.Errorf("operation error STS: %w", apiErr("AccessDenied")), sdk.IsPermissionDenied, "sts:AssumeRole: AccessDenied: boom"),
	)

	It("returns nil for a nil error", func() {
		Expect(awsError("x", nil)).To(BeNil())
	})
})
