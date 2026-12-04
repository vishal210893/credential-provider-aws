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
	"fmt"
	"net/http"

	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"

	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"
	"github.com/oam-dev/cluster-gateway/credential-providers/sdk"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("awsError", func() {
	// Exactly one kind is true: {IsPermissionDenied, IsInvalidConfig, IsUnavailable}.
	denied := []bool{true, false, false}
	invalid := []bool{false, true, false}
	unavailable := []bool{false, false, true}

	apiErr := func(code string) error {
		return &smithy.GenericAPIError{Code: code, Message: "boom"}
	}

	DescribeTable("maps AWS errors to SDK error kinds",
		func(err error, kind []bool, text string) {
			got := awsError("sts:AssumeRole", err)
			Expect(got).To(MatchError(text))
			Expect([]bool{sdk.IsPermissionDenied(got), sdk.IsInvalidConfig(got), sdk.IsUnavailable(got)}).To(Equal(kind))
		},
		Entry("AccessDenied", apiErr("AccessDenied"), denied, "sts:AssumeRole: AccessDenied: boom"),
		Entry("AccessDeniedException", apiErr("AccessDeniedException"), denied, "sts:AssumeRole: AccessDeniedException: boom"),
		Entry("UnauthorizedOperation", apiErr("UnauthorizedOperation"), denied, "sts:AssumeRole: UnauthorizedOperation: boom"),
		Entry("ValidationError", apiErr("ValidationError"), invalid, "sts:AssumeRole: ValidationError: boom"),
		Entry("InvalidParameterException", apiErr("InvalidParameterException"), invalid, "sts:AssumeRole: InvalidParameterException: boom"),
		Entry("MalformedPolicyDocument", apiErr("MalformedPolicyDocument"), invalid, "sts:AssumeRole: MalformedPolicyDocument: boom"),
		Entry("ResourceNotFoundException", apiErr("ResourceNotFoundException"), invalid, "sts:AssumeRole: ResourceNotFoundException: boom"),
		Entry("Throttling", apiErr("Throttling"), unavailable, "sts:AssumeRole: Throttling: boom"),
		Entry("ServiceUnavailable", apiErr("ServiceUnavailable"), unavailable, "sts:AssumeRole: ServiceUnavailable: boom"),
		Entry("InternalFailure", apiErr("InternalFailure"), unavailable, "sts:AssumeRole: InternalFailure: boom"),
		Entry("an unknown code", apiErr("SomethingNew"), unavailable, "sts:AssumeRole: SomethingNew: boom"),
		Entry("context.DeadlineExceeded", context.DeadlineExceeded, unavailable, "sts:AssumeRole: context deadline exceeded"),
		Entry("a plain error", errors.New("dial tcp: timeout"), unavailable, "sts:AssumeRole: dial tcp: timeout"),
		Entry("a wrapped API error maps by its code", fmt.Errorf("operation error STS: %w", apiErr("AccessDenied")), denied, "sts:AssumeRole: AccessDenied: boom"),
	)

	responseErr := func(requestID string, err error) error {
		return &smithy.OperationError{ServiceID: "STS", OperationName: "AssumeRole", Err: &awshttp.ResponseError{
			ResponseError: &smithyhttp.ResponseError{Response: &smithyhttp.Response{Response: &http.Response{StatusCode: 403}}, Err: err},
			RequestID:     requestID,
		}}
	}

	DescribeTable("appends the AWS request ID when the error carries one",
		func(err error, kind []bool, text string) {
			got := awsError("sts:AssumeRole", err)
			Expect(got).To(MatchError(text))
			Expect([]bool{sdk.IsPermissionDenied(got), sdk.IsInvalidConfig(got), sdk.IsUnavailable(got)}).To(Equal(kind))
		},
		Entry("AccessDenied", responseErr("0c6b7f1e-req", apiErr("AccessDenied")), denied, "sts:AssumeRole: AccessDenied: boom (request ID 0c6b7f1e-req)"),
		Entry("Throttling", responseErr("0c6b7f1e-req", apiErr("Throttling")), unavailable, "sts:AssumeRole: Throttling: boom (request ID 0c6b7f1e-req)"),
		Entry("an empty request ID", responseErr("", apiErr("AccessDenied")), denied, "sts:AssumeRole: AccessDenied: boom"),
	)

	It("returns nil for a nil error", func() {
		Expect(awsError("x", nil)).To(BeNil())
	})
})
