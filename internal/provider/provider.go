package provider

import (
	"context"
	"fmt"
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

// source decodes the config and returns it with the hub credential source of its identity.
func (p *Provider) source(configJSON []byte) (Config, aws.CredentialsProvider, error) {
	cfg, err := decodeConfig(configJSON)
	if err != nil {
		return Config{}, nil, err
	}
	name := cfg.Identity
	if name == "" {
		name = p.settings.DefaultIdentity
	}
	hub, ok := p.identities[name]
	if !ok {
		return Config{}, nil, sdk.InvalidConfig(fmt.Errorf("identity %q is not available in this pod (available: %s)", name, strings.Join(IdentityNames(p.identities), ",")))
	}
	return cfg, hub, nil
}

// Authorize refuses a config whose identity is missing or whose roles are not allowed for the cluster.
func (p *Provider) Authorize(_ context.Context, req sdk.AuthorizeRequest) error {
	cfg, _, err := p.source(req.ConfigJSON)
	if err != nil {
		return err
	}
	if !p.settings.allows(cfg.RoleArn, req.Cluster) {
		return fmt.Errorf("roleArn %s is not allowed for cluster %s", cfg.RoleArn, req.Cluster)
	}
	if cfg.AccountRoleArn != "" && !p.settings.allows(cfg.AccountRoleArn, req.Cluster) {
		return fmt.Errorf("accountRoleArn %s is not allowed for cluster %s", cfg.AccountRoleArn, req.Cluster)
	}
	return nil
}

func (p *Provider) GetCredential(ctx context.Context, req sdk.CredentialRequest) (sdk.Credential, error) {
	now := p.clock.Now()
	cfg, hub, err := p.source(req.ConfigJSON)
	if err != nil {
		return sdk.Credential{}, err
	}
	session, err := spokeSession(ctx, p.clients, hub, cfg, req.Cluster)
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
