package provider

import (
	"errors"
	"fmt"

	"github.com/aws/smithy-go"
	"github.com/oam-dev/cluster-gateway/credential-providers/sdk"
)

// awsError turns an AWS SDK error into an sdk error, prefixed with the operation, for example
// "sts:AssumeRole: AccessDenied: ...". A nil err returns nil.
func awsError(op string, err error) error {
	if err == nil {
		return nil
	}
	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		return sdk.Unavailable(fmt.Errorf("%s: %s", op, err))
	}
	e := fmt.Errorf("%s: %s: %s", op, apiErr.ErrorCode(), apiErr.ErrorMessage())
	switch apiErr.ErrorCode() {
	case "AccessDenied", "AccessDeniedException", "UnauthorizedOperation":
		return sdk.PermissionDenied(e)
	case "ValidationError", "InvalidParameterException", "MalformedPolicyDocument", "ResourceNotFoundException":
		return sdk.InvalidConfig(e)
	}
	return sdk.Unavailable(e)
}
