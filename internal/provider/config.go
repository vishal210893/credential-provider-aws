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
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"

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

// roleArnRE is the role ARN pattern of SchemaJSON.
var roleArnRE = regexp.MustCompile(`^arn:aws[a-z-]*:iam::[0-9]{12}:role/.+$`)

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
		switch {
		case r == "":
			return Settings{}, fmt.Errorf("settings %s: allowedRoles[%d] is empty", path, i)
		case strings.TrimSpace(r) != r:
			return Settings{}, fmt.Errorf("settings %s: allowedRoles[%d] %q has leading or trailing whitespace", path, i, r)
		case !roleArnRE.MatchString(strings.ReplaceAll(r, clusterPlaceholder, "x")):
			return Settings{}, fmt.Errorf("settings %s: allowedRoles[%d] %q is not a role ARN", path, i, r)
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
