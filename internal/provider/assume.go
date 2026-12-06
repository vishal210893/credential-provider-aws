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
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/aws/aws-sdk-go-v2/service/sts/types"
	"github.com/oam-dev/cluster-gateway/credential-providers/sdk"
)

const (
	sessionSeconds = 900
	tokenLife      = 14 * time.Minute
	tagKey         = "vela-cluster"
)

// spokeSession assumes cfg.AccountRoleArn (when set) and then cfg.RoleArn, and returns the
// spoke role's session credentials.
func spokeSession(ctx context.Context, c Clients, hub aws.CredentialsProvider, cfg Config, cluster string) (aws.CredentialsProvider, error) {
	creds := hub
	if cfg.AccountRoleArn != "" {
		var err error
		if creds, err = assumeRole(ctx, c.STS(cfg.Region, creds), cfg.AccountRoleArn, cfg, cluster, nil); err != nil {
			return nil, err
		}
	}
	tags := []types.Tag{{Key: aws.String(tagKey), Value: aws.String(cluster)}}
	return assumeRole(ctx, c.STS(cfg.Region, creds), cfg.RoleArn, cfg, cluster, tags)
}

func assumeRole(ctx context.Context, client stsAPI, roleArn string, cfg Config, cluster string, tags []types.Tag) (aws.CredentialsProvider, error) {
	out, err := client.AssumeRole(ctx, &sts.AssumeRoleInput{
		RoleArn:         aws.String(roleArn),
		RoleSessionName: aws.String(sessionName(cluster)),
		ExternalId:      aws.String(cfg.ExternalID),
		DurationSeconds: aws.Int32(sessionSeconds),
		Tags:            tags,
	})
	if err != nil {
		return nil, awsError("sts:AssumeRole for cluster "+cluster, err)
	}
	if out == nil || out.Credentials == nil || out.Credentials.AccessKeyId == nil || out.Credentials.SecretAccessKey == nil || out.Credentials.SessionToken == nil {
		return nil, sdk.Unavailable(fmt.Errorf("sts:AssumeRole for cluster %s: no credentials returned for %s", cluster, roleArn))
	}
	creds := aws.Credentials{
		AccessKeyID:     aws.ToString(out.Credentials.AccessKeyId),
		SecretAccessKey: aws.ToString(out.Credentials.SecretAccessKey),
		SessionToken:    aws.ToString(out.Credentials.SessionToken),
		Source:          "AssumeRole",
		CanExpire:       true,
		Expires:         aws.ToTime(out.Credentials.Expiration),
	}
	return aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) { return creds, nil }), nil
}
