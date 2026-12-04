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

import "strings"

const clusterPlaceholder = "{cluster}"

// allows reports whether roleArn matches an allowedRoles entry for this request cluster.
func (s Settings) allows(roleArn, cluster string) bool {
	if roleArn == "" {
		return false
	}
	// The cluster name is filled into an ARN, so it may not change the ARN's structure.
	safeCluster := cluster != "" && strings.Trim(cluster, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789._-") == ""
	for _, entry := range s.AllowedRoles {
		if !safeCluster && strings.Contains(entry, clusterPlaceholder) {
			continue
		}
		if strings.ReplaceAll(entry, clusterPlaceholder, cluster) == roleArn {
			return true
		}
	}
	return false
}

// sessionName is the STS role session name for a request cluster.
func sessionName(cluster string) string {
	// STS allows [\w+=,.@-] and at most 64 characters.
	name := "vela-" + strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', strings.ContainsRune("_+=,.@-", r):
			return r
		}
		return '-'
	}, cluster)
	if len(name) > 64 {
		name = name[:64]
	}
	return name
}
