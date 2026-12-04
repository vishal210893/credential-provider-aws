package provider

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"

	"github.com/oam-dev/cluster-gateway/credential-providers/sdk"
	"sigs.k8s.io/yaml"
)

const (
	IdentityPodIdentity = "podIdentity"
	IdentityIRSA        = "irsa"
)

// Config is the per-spoke config. It has already passed SchemaJSON when provider code sees it.
type Config struct {
	ClusterName    string `json:"clusterName"`
	Region         string `json:"region"`
	RoleArn        string `json:"roleArn"`
	ExternalID     string `json:"externalId"`
	AccountRoleArn string `json:"accountRoleArn,omitempty"`
	Identity       string `json:"identity,omitempty"`
}

// SchemaJSON is the OpenAPI v3 schema of Config, published in the registration.
const SchemaJSON = `{"type":"object","additionalProperties":false,"required":["clusterName","region","roleArn","externalId"],"properties":{"clusterName":{"type":"string","minLength":1},"region":{"type":"string","minLength":1},"roleArn":{"type":"string","pattern":"^arn:aws[a-z-]*:iam::[0-9]{12}:role/.+$"},"externalId":{"type":"string","minLength":1},"accountRoleArn":{"type":"string","pattern":"^arn:aws[a-z-]*:iam::[0-9]{12}:role/.+$"},"identity":{"type":"string","enum":["podIdentity","irsa"]}}}`

func decodeConfig(configJSON []byte) (Config, error) {
	var c Config
	if err := json.Unmarshal(configJSON, &c); err != nil {
		return Config{}, sdk.InvalidConfig(fmt.Errorf("decode config: %w", err))
	}
	return c, nil
}

// Settings is the provider's own settings file.
type Settings struct {
	AllowedRoles    []string `json:"allowedRoles"`
	DefaultIdentity string   `json:"defaultIdentity"`
}

func LoadSettings(path string) (Settings, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Settings{}, fmt.Errorf("read settings: %w", err)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return Settings{}, fmt.Errorf("settings file %s is empty", path)
	}
	var s Settings
	if err := yaml.UnmarshalStrict(data, &s); err != nil {
		return Settings{}, fmt.Errorf("parse settings %s: %w", path, err)
	}
	if len(s.AllowedRoles) == 0 {
		return Settings{}, fmt.Errorf("settings %s: allowedRoles must not be empty", path)
	}
	for i, r := range s.AllowedRoles {
		if r == "" {
			return Settings{}, fmt.Errorf("settings %s: allowedRoles[%d] is empty", path, i)
		}
	}
	switch s.DefaultIdentity {
	case "":
		s.DefaultIdentity = IdentityPodIdentity
	case IdentityPodIdentity, IdentityIRSA:
	default:
		return Settings{}, fmt.Errorf("settings %s: defaultIdentity %q must be %s or %s", path, s.DefaultIdentity, IdentityPodIdentity, IdentityIRSA)
	}
	return s, nil
}
