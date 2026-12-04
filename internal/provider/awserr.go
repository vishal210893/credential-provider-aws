package provider

import (
	"errors"
	"fmt"

	"github.com/aws/smithy-go"
	"github.com/oam-dev/cluster-gateway/credential-providers/sdk"
)

// awsError turns an AWS SDK error into an sdk error, prefixed with the operation, for example
// "sts:AssumeRole: AccessDenied: ... (request ID ...)". A nil err returns nil.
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
