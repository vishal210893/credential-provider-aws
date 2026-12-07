{{/* Fixed: the binary derives its address, Lease and Secret names from the provider name. */}}
{{- define "credential-provider-aws.name" -}}
credential-provider-aws
{{- end }}

{{- define "credential-provider-aws.selectorLabels" -}}
app.kubernetes.io/name: {{ include "credential-provider-aws.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{- define "credential-provider-aws.labels" -}}
{{ include "credential-provider-aws.selectorLabels" . }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version }}
{{- with .Values.commonLabels }}
{{ toYaml . }}
{{- end }}
{{- end }}

{{/* Render-time guards; included once, from serviceaccount.yaml. */}}
{{- define "credential-provider-aws.validate" -}}
{{- $v := .Values }}
{{- if ne .Release.Namespace (toString $v.gateway.secretNamespace) }}
{{- fail (printf "gateway.secretNamespace (%v) must equal the release namespace (%s)" $v.gateway.secretNamespace .Release.Namespace) }}
{{- end }}
{{- if not $v.gateway.serviceAccount }}
{{- fail "gateway.serviceAccount must be set to the ServiceAccount cluster-gateway runs as" }}
{{- end }}
{{- $labels := dict "gateway.secretNamespace" $v.gateway.secretNamespace "gateway.serviceAccount" $v.gateway.serviceAccount }}
{{- if $v.gateway.namespace }}
{{- $_ := set $labels "gateway.namespace" $v.gateway.namespace }}
{{- end }}
{{- range $key, $label := $labels }}
{{- if not (and (kindIs "string" $label) (regexMatch "^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$" $label)) }}
{{- fail (printf "%s (%v) must be a DNS-1123 label: lower-case letters, digits and -, at most 63 characters" $key $label) }}
{{- end }}
{{- end }}
{{- $le := $v.leaderElection }}
{{- range $key, $d := dict "leaderElection.leaseDuration" $le.leaseDuration "leaderElection.renewDeadline" $le.renewDeadline "leaderElection.retryPeriod" $le.retryPeriod "healthCheckInterval" $v.healthCheckInterval }}
{{- if not (and (kindIs "string" $d) (regexMatch "^([0-9]+(ms|s|m|h))+$" $d)) }}
{{- fail (printf "%s (%v) must be a duration such as 15s, 500ms or 1m30s" $key $d) }}
{{- end }}
{{- end }}
{{- if or (not (kindIs "slice" $v.allowedRoles)) (empty $v.allowedRoles) }}
{{- fail "allowedRoles must be a list of at least one IAM role ARN" }}
{{- end }}
{{- range $i, $role := $v.allowedRoles }}
{{- if not (kindIs "string" $role) }}
{{- fail (printf "allowedRoles[%d] must be a string" $i) }}
{{- end }}
{{- if eq $role "" }}
{{- fail (printf "allowedRoles[%d] is empty" $i) }}
{{- end }}
{{- if ne (trim $role) $role }}
{{- fail (printf "allowedRoles[%d] has leading or trailing whitespace: %q" $i $role) }}
{{- end }}
{{- /* Same check as the binary's LoadSettings. */}}
{{- if not (regexMatch "^arn:aws[a-z-]*:iam::[0-9]{12}:role/.+$" (replace "{cluster}" "x" $role)) }}
{{- fail (printf "allowedRoles[%d] is not a role ARN: %q" $i $role) }}
{{- end }}
{{- end }}
{{- if and $v.defaultIdentity (not (has $v.defaultIdentity (list "podIdentity" "irsa"))) }}
{{- fail (printf "defaultIdentity (%v) must be podIdentity, irsa or empty" $v.defaultIdentity) }}
{{- end }}
{{- if not (or (kindIs "float64" $v.replicas) (kindIs "int64" $v.replicas)) }}
{{- fail "replicas must be a number" }}
{{- end }}
{{- if ne (float64 $v.replicas) (floor $v.replicas) }}
{{- fail "replicas must be a whole number" }}
{{- end }}
{{- if lt (float64 $v.replicas) 1.0 }}
{{- fail "replicas must be at least 1" }}
{{- end }}
{{- end }}
