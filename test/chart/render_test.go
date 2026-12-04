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

package chart_test

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"

	. "github.com/onsi/ginkgo/v2"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/yaml"
)

// chartDir is relative to this package, which is where go test runs.
const chartDir = "../../charts/credential-provider-aws"

// minimal is the smallest valid values document.
const minimal = "allowedRoles:\n  - arn:aws:iam::222222222222:role/vela-{cluster}\n"

var docSeparator = regexp.MustCompile(`(?m)^---[ \t]*$`)

type objects []unstructured.Unstructured

// render runs `helm template <release> <chart dir> -n <namespace>` with the given values
// (a YAML document; may be empty) and returns the decoded objects, or helm's error output.
func render(release, namespace, valuesYAML string) (objects, error) {
	return helmTemplate(release, namespace, valuesYAML)
}

func helmTemplate(release, namespace, valuesYAML string, extraArgs ...string) (objects, error) {
	out, err := helmOutput(release, namespace, valuesYAML, extraArgs...)
	if err != nil {
		return nil, err
	}
	var objs objects
	for _, doc := range docSeparator.Split(out, -1) {
		var obj map[string]any
		if err := yaml.Unmarshal([]byte(doc), &obj); err != nil {
			return nil, fmt.Errorf("decode helm output: %w", err)
		}
		if len(obj) == 0 {
			continue
		}
		objs = append(objs, unstructured.Unstructured{Object: obj})
	}
	return objs, nil
}

// helmOutput returns the text helm template prints, for checks the decoded objects cannot make.
func helmOutput(release, namespace, valuesYAML string, extraArgs ...string) (string, error) {
	helm, err := exec.LookPath("helm")
	if err != nil {
		return "", fmt.Errorf("helm was not found on the PATH: %w", err)
	}
	args := append([]string{"template", release, chartDir, "-n", namespace}, extraArgs...)
	if valuesYAML != "" {
		file := filepath.Join(GinkgoT().TempDir(), "values.yaml")
		if err := os.WriteFile(file, []byte(valuesYAML), 0o600); err != nil {
			return "", err
		}
		args = append(args, "-f", file)
	}
	var stderr bytes.Buffer
	cmd := exec.Command(helm, args...)
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("helm template: %w: %s", err, stderr.String())
	}
	return string(out), nil
}

// one returns the single object of that kind and name, and fails the spec if there is none.
func (o objects) one(kind, name string) unstructured.Unstructured {
	GinkgoHelper()
	var found []unstructured.Unstructured
	for _, obj := range o {
		if obj.GetKind() == kind && obj.GetName() == name {
			found = append(found, obj)
		}
	}
	if len(found) != 1 {
		Fail(fmt.Sprintf("want one %s/%s, found %d in %v", kind, name, len(found), o.kinds()))
	}
	return found[0]
}

// kinds returns the sorted list of "Kind/name" of every object.
func (o objects) kinds() []string {
	out := make([]string, 0, len(o))
	for _, obj := range o {
		out = append(out, obj.GetKind()+"/"+obj.GetName())
	}
	sort.Strings(out)
	return out
}
