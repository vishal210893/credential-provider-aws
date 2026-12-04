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
	"regexp"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/oam-dev/cluster-gateway/credential-providers/sdk"
	"k8s.io/utils/clock"
)

// Provider is the AWS EKS credential provider. It implements sdk.Provider, sdk.Describer,
// sdk.Authorizer and sdk.HealthChecker.
type Provider struct {
	settings   Settings
	identities map[string]aws.CredentialsProvider
	clients    Clients
	clock      clock.Clock
}

// New builds the provider. identities must not be empty.
func New(settings Settings, identities map[string]aws.CredentialsProvider, clients Clients, clk clock.Clock) *Provider {
	return &Provider{settings: settings, identities: identities, clients: clients, clock: clk}
}

func (p *Provider) Schema() []byte { return []byte(SchemaJSON) }

// regionRE is the shape of an AWS region name.
var regionRE = regexp.MustCompile(`^[a-z0-9-]+$`)

// check refuses a malformed region, an empty request cluster name or an identity the pod does
// not have (sdk.InvalidConfig), or roles that are not allowed for the request cluster (a plain error).
func (p *Provider) check(cfg Config, cluster string) error {
	if !regionRE.MatchString(cfg.Region) {
		return sdk.InvalidConfig(fmt.Errorf("region %q is not a valid AWS region name", cfg.Region))
	}
	if cluster == "" {
		return sdk.InvalidConfig(errors.New("the request has an empty cluster name"))
	}
	if _, ok := p.identities[p.identity(cfg)]; !ok {
		return sdk.InvalidConfig(fmt.Errorf("identity %q is not available in this pod (available: %s)", p.identity(cfg), strings.Join(IdentityNames(p.identities), ",")))
	}
	if !p.settings.allows(cfg.RoleArn, cluster) {
		return fmt.Errorf("roleArn %s is not allowed for cluster %s", cfg.RoleArn, cluster)
	}
	if cfg.AccountRoleArn != "" && !p.settings.allows(cfg.AccountRoleArn, cluster) {
		return fmt.Errorf("accountRoleArn %s is not allowed for cluster %s", cfg.AccountRoleArn, cluster)
	}
	return nil
}

// identity is the identity a config asks for: its own, or the default.
func (p *Provider) identity(cfg Config) string {
	if cfg.Identity != "" {
		return cfg.Identity
	}
	return p.settings.DefaultIdentity
}

// Authorize refuses a config whose identity is missing or whose roles are not allowed for the cluster.
func (p *Provider) Authorize(_ context.Context, req sdk.AuthorizeRequest) error {
	cfg, err := decodeConfig(req.ConfigJSON)
	if err != nil {
		return err
	}
	return p.check(cfg, req.Cluster)
}

// session decodes and checks the config, then runs the role chain. It does not rely on the SDK
// having called Authorize: a refused role is sdk.PermissionDenied here, never sent to STS.
func (p *Provider) session(ctx context.Context, configJSON []byte, cluster string) (Config, aws.CredentialsProvider, error) {
	cfg, err := decodeConfig(configJSON)
	if err != nil {
		return Config{}, nil, err
	}
	if err := p.check(cfg, cluster); err != nil {
		if !sdk.IsInvalidConfig(err) {
			err = sdk.PermissionDenied(err)
		}
		return Config{}, nil, err
	}
	// Retrieve the hub credentials here, so that a hub failure is not reported as the spoke
	// role refusing: the STS client would otherwise surface it from AssumeRole.
	name := p.identity(cfg)
	hub := p.identities[name]
	if _, err := hub.Retrieve(ctx); err != nil {
		return Config{}, nil, sdk.Unavailable(fmt.Errorf("hub identity %s: %w", name, err))
	}
	session, err := spokeSession(ctx, p.clients, hub, cfg, cluster)
	if err != nil {
		return Config{}, nil, err
	}
	return cfg, session, nil
}

func (p *Provider) GetCredential(ctx context.Context, req sdk.CredentialRequest) (sdk.Credential, error) {
	now := p.clock.Now()
	cfg, session, err := p.session(ctx, req.ConfigJSON, req.Cluster)
	if err != nil {
		return sdk.Credential{}, err
	}
	token, err := eksToken(ctx, p.clients.Presigner(cfg.Region, session), cfg.ClusterName)
	if err != nil {
		return sdk.Credential{}, err
	}
	return sdk.Credential{Token: token, Expiration: now.Add(tokenLife)}, nil
}

// Check retrieves credentials from every identity source.
func (p *Provider) Check(ctx context.Context) error {
	for _, name := range IdentityNames(p.identities) {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := p.identities[name].Retrieve(ctx); err != nil {
			return fmt.Errorf("identity %s: %w", name, err)
		}
	}
	return nil
}
