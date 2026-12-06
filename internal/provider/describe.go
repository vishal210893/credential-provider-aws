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
	"encoding/json"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/eks"
	"github.com/aws/aws-sdk-go-v2/service/eks/types"
	"github.com/oam-dev/cluster-gateway/credential-providers/sdk"
)

// DescribeCluster checks the config, runs the role chain and describes the cluster with the spoke session.
func (p *Provider) DescribeCluster(ctx context.Context, req sdk.DescribeRequest) (sdk.ClusterDescription, error) {
	cfg, session, err := p.session(ctx, req.ConfigJSON, req.Cluster)
	if err != nil {
		return sdk.ClusterDescription{}, err
	}
	out, err := p.clients.EKS(cfg.Region, session).DescribeCluster(ctx, &eks.DescribeClusterInput{Name: aws.String(cfg.ClusterName)})
	if err != nil {
		return sdk.ClusterDescription{}, awsError("eks:DescribeCluster for cluster "+req.Cluster, err)
	}
	return describe(req.Cluster, out)
}

// describe maps the EKS answer for cluster to the SDK's description.
func describe(cluster string, out *eks.DescribeClusterOutput) (sdk.ClusterDescription, error) {
	if out == nil || out.Cluster == nil {
		return sdk.ClusterDescription{}, sdk.Unavailable(fmt.Errorf("eks:DescribeCluster for cluster %s: no cluster in the answer", cluster))
	}
	c := out.Cluster

	var ca []byte
	if c.CertificateAuthority != nil && aws.ToString(c.CertificateAuthority.Data) != "" {
		var err error
		if ca, err = base64.StdEncoding.DecodeString(*c.CertificateAuthority.Data); err != nil {
			return sdk.ClusterDescription{}, sdk.Unavailable(fmt.Errorf("eks:DescribeCluster: certificate authority data of %s is not base64: %w", aws.ToString(c.Arn), err))
		}
	}

	var issues []sdk.Issue
	if c.Health != nil {
		for _, i := range c.Health.Issues {
			issues = append(issues, sdk.Issue{Code: string(i.Code), Message: aws.ToString(i.Message), Severity: "Error"})
		}
	}

	phase := sdk.PhaseUnknown
	switch c.Status {
	case types.ClusterStatusActive:
		phase = sdk.PhaseReady
		if len(issues) > 0 {
			phase = sdk.PhaseDegraded
		}
	case types.ClusterStatusUpdating:
		phase = sdk.PhaseUpdating
	case types.ClusterStatusFailed:
		phase = sdk.PhaseDegraded
	case types.ClusterStatusCreating, types.ClusterStatusDeleting:
		phase = sdk.PhaseUnavailable
	}

	details, err := json.Marshal(map[string]string{
		"arn":             aws.ToString(c.Arn),
		"status":          string(c.Status),
		"platformVersion": aws.ToString(c.PlatformVersion),
	})
	if err != nil {
		return sdk.ClusterDescription{}, sdk.Unavailable(fmt.Errorf("eks:DescribeCluster: encode details: %w", err))
	}

	return sdk.ClusterDescription{
		Endpoint:    aws.ToString(c.Endpoint),
		CAPEM:       ca,
		Phase:       phase,
		Version:     aws.ToString(c.Version),
		Issues:      issues,
		DetailsJSON: details,
	}, nil
}
