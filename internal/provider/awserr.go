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
	"errors"
	"fmt"

	"github.com/aws/smithy-go"
	"github.com/oam-dev/cluster-gateway/credential-providers/sdk"
)

// awsError turns an AWS SDK error into an sdk error, prefixed with op, for example
// "sts:AssumeRole for cluster spoke-a: AccessDenied: ... (request ID ...)". Callers name the
// cluster in op so an operator can tell which spoke failed; op must hold nothing secret. A nil
// err returns nil.
func awsError(op string, err error) error {
	if err == nil {
		return nil
	}
	var reqID string
	var withID interface{ ServiceRequestID() string }
	if errors.As(err, &withID) && withID.ServiceRequestID() != "" {
		reqID = fmt.Sprintf(" (request ID %s)", withID.ServiceRequestID())
	}
	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		return sdk.Unavailable(fmt.Errorf("%s: %s%s", op, err, reqID))
	}
	e := fmt.Errorf("%s: %s: %s%s", op, apiErr.ErrorCode(), apiErr.ErrorMessage(), reqID)
	switch apiErr.ErrorCode() {
	case "AccessDenied", "AccessDeniedException", "UnauthorizedOperation":
		return sdk.PermissionDenied(e)
	case "ValidationError", "InvalidParameterException", "MalformedPolicyDocument", "ResourceNotFoundException":
		return sdk.InvalidConfig(e)
	}
	return sdk.Unavailable(e)
}
