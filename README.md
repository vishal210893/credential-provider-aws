# credential-provider-aws

A cluster credential provider for [cluster-gateway](https://github.com/oam-dev/cluster-gateway) that gives it access to Amazon EKS clusters.

It runs as a pod on the hub cluster. cluster-gateway calls it over gRPC with a cluster name and a per-spoke config. The provider assumes an IAM role in the spoke's account and returns:

- a short-lived EKS bearer token (`k8s-aws-v1.…`, a presigned `sts:GetCallerIdentity` URL, reported as valid for 14 minutes), and
- the cluster's API endpoint, CA certificate, version and health, from `eks:DescribeCluster`.

TLS serving, the caller check, validation of the config against the schema, caching, leader election, the registration Secret and health reporting come from the credential provider SDK in the cluster-gateway repository. This repository adds only the AWS calls.

## Per-spoke config

Each spoke cluster that uses this provider carries a JSON config. The provider publishes its schema in its registration Secret, and the SDK rejects configs that do not match.

| Field | Required | Meaning |
|---|---|---|
| `clusterName` | yes | The EKS cluster name in AWS. |
| `region` | yes | The AWS region of the cluster, for example `us-west-2`. Only lower-case letters, digits and `-` are accepted; anything else is refused as an invalid config before any call to AWS. |
| `roleArn` | yes | The spoke role to assume. It must have `eks:DescribeCluster` on the cluster and be mapped to a Kubernetes identity on the spoke. |
| `externalId` | yes | Sent unchanged as the external ID on every `sts:AssumeRole` call. It names the provider's ServiceAccount, see [External ID](#external-id). |
| `accountRoleArn` | no | A role to assume first, before `roleArn`. Use it when the spoke role trusts a role in its own account rather than the hub role. |
| `identity` | no | `podIdentity` or `irsa`: which hub identity starts the chain. Defaults to `defaultIdentity` from the settings file. |

Example:

```json
{
  "clusterName": "team-a-prod",
  "region": "us-west-2",
  "roleArn": "arn:aws:iam::222222222222:role/vela-team-a-prod",
  "externalId": "us-west-2/111111111111/hub1/vela-system/credential-provider-aws"
}
```

No other fields are allowed.

### External ID

The external ID names the provider's ServiceAccount on the hub cluster, in this format:

```
<region>/<hub account ID>/<hub cluster name>/<namespace>/<provider ServiceAccount>
```

For example, a provider running as the ServiceAccount `credential-provider-aws` in the namespace `vela-system` of the hub cluster `hub1` in account `111111111111`, region `us-west-2`:

```
us-west-2/111111111111/hub1/vela-system/credential-provider-aws
```

The provider sends the value unchanged; it does not check or build it. The trust policies of the account role and the spoke role enforce it with an `sts:ExternalId` condition, so a config that names another value is refused by AWS.

## Settings file

The provider reads a YAML settings file given with `--config-file`:

```yaml
allowedRoles:
  - arn:aws:iam::222222222222:role/vela-{cluster}
  - arn:aws:iam::333333333333:role/vela-shared
defaultIdentity: podIdentity
```

- `allowedRoles` (required, not empty): the roles a config may name in `roleArn` and `accountRoleArn`. A request whose roles are not on the list is refused before any call to AWS. An entry must match the role ARN exactly. `{cluster}` in an entry is replaced with the name cluster-gateway uses for the spoke, so one entry can cover one role per cluster. An entry with `{cluster}` never matches when that name contains anything other than letters, digits, `.`, `_` and `-`. Every entry must be a role ARN (`arn:aws…:iam::<12-digit account>:role/<name>`, with `{cluster}` allowed in it) without leading or trailing spaces; the provider does not start otherwise, and the error names the entry and its index.
- `defaultIdentity` (optional): `podIdentity` (the default) or `irsa`. The pod must have this identity, or the provider does not start.

Unknown keys are an error. The file is read once at start-up.

A request with an empty cluster name is refused as an invalid config, whatever the allowlist says.

## Hub identities

The provider gets its own AWS credentials from the pod environment. It does not use the AWS SDK's default credential chain, because that chain always prefers IRSA when both are present. Instead it builds one source per identity it finds:

| Identity | Enabled when these are set | Set by |
|---|---|---|
| `podIdentity` | `AWS_CONTAINER_CREDENTIALS_FULL_URI`; the token in `AWS_CONTAINER_AUTHORIZATION_TOKEN_FILE` is sent with each request and re-read every time | The EKS Pod Identity agent, when a Pod Identity association exists for the ServiceAccount. |
| `irsa` | `AWS_WEB_IDENTITY_TOKEN_FILE`, `AWS_ROLE_ARN` and `AWS_REGION` | The EKS pod identity webhook, when the ServiceAccount has the `eks.amazonaws.com/role-arn` annotation. |

If neither is present, the provider does not start. It also does not start when the IRSA variables are set without `AWS_REGION`. If both are present, a config can pick either with `identity`. The names of the identities the pod has are published in the registration Secret under the key `identities` (for example `podIdentity,irsa`).

Each identity's credentials are cached and refreshed one minute before they expire. Each request to the Pod Identity agent or to STS for the IRSA exchange times out after 10 seconds.

The health check retrieves credentials from every identity the pod has. It uses the cached credentials, so a broken identity shows in readiness when the cached credentials are next refreshed, not at once.

Before each role chain the provider retrieves the hub credentials itself. If that fails, the request fails as temporary (`UNAVAILABLE`) with the text `hub identity <name>: <error>`, whatever the error is, even an `AccessDenied` from the hub's own token exchange. It is never reported as a refusal, so cluster-gateway keeps serving the cached credentials of the spokes on that identity instead of dropping them.

## IAM setup

The chain for one request is: hub role, then the optional account role, then the spoke role. The examples use a hub role `vela-credential-provider` in account `111111111111` and the external ID `us-west-2/111111111111/hub1/vela-system/credential-provider-aws`.

1. **Hub role.** Bound to the provider's ServiceAccount. For Pod Identity its trust policy trusts the service principal `pods.eks.amazonaws.com` (actions `sts:AssumeRole` and `sts:TagSession`) and you create a Pod Identity association. For IRSA it trusts the hub cluster's OIDC provider for that ServiceAccount (`sts:AssumeRoleWithWebIdentity`). One hub role may trust both, so the same role works for either identity. The hub role needs `sts:AssumeRole` on the role it assumes next. When it assumes the spoke role directly, it also needs `sts:TagSession` on the spoke role.
2. **Account role (optional).** Set `accountRoleArn` to go through a role in another account first. Its trust policy names the hub role and requires the external ID. With EKS Pod Identity, the session tags of the hub session are passed on to the roles assumed from it, so the account role's trust policy must allow `sts:TagSession` as well as `sts:AssumeRole` for the hub role. This is required with Pod Identity; it is still to be confirmed on the first run against real AWS. The account role needs `sts:AssumeRole` and `sts:TagSession` on the spoke role.
3. **Spoke role.** Its trust policy names the role that assumes it (the hub role, or the account role), requires the external ID (`sts:ExternalId`), allows `sts:TagSession`, and requires the session tag `vela-cluster` to equal the name cluster-gateway uses for the spoke. The provider sets that tag on every call. The role needs `eks:DescribeCluster` on its cluster, and the spoke cluster needs an EKS access entry (or an `aws-auth` mapping) that gives the role a Kubernetes identity and the permissions cluster-gateway needs.

Each assumed session lasts 900 seconds. The session name is `vela-<cluster>`.

Example trust policy for a spoke role in account `222222222222`, assumed directly by the hub role, for the spoke `team-a-prod`:

```json
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Effect": "Allow",
      "Principal": { "AWS": "arn:aws:iam::111111111111:role/vela-credential-provider" },
      "Action": "sts:AssumeRole",
      "Condition": {
        "StringEquals": {
          "sts:ExternalId": "us-west-2/111111111111/hub1/vela-system/credential-provider-aws",
          "aws:RequestTag/vela-cluster": "team-a-prod"
        }
      }
    },
    {
      "Effect": "Allow",
      "Principal": { "AWS": "arn:aws:iam::111111111111:role/vela-credential-provider" },
      "Action": "sts:TagSession",
      "Condition": {
        "StringEquals": { "aws:RequestTag/vela-cluster": "team-a-prod" }
      }
    }
  ]
}
```

A spoke role can also be shared by several clusters of one account. Its trust policy then lists the allowed `vela-cluster` values. Isolation is weaker than with one role per spoke: any of the listed spokes' configs can use the role, so the provider's `allowedRoles` becomes the main control.

```json
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Effect": "Allow",
      "Principal": { "AWS": "arn:aws:iam::111111111111:role/vela-credential-provider" },
      "Action": "sts:AssumeRole",
      "Condition": {
        "StringEquals": {
          "sts:ExternalId": "us-west-2/111111111111/hub1/vela-system/credential-provider-aws",
          "aws:RequestTag/vela-cluster": ["spoke-a", "spoke-b"]
        }
      }
    },
    {
      "Effect": "Allow",
      "Principal": { "AWS": "arn:aws:iam::111111111111:role/vela-credential-provider" },
      "Action": "sts:TagSession",
      "Condition": {
        "StringEquals": { "aws:RequestTag/vela-cluster": ["spoke-a", "spoke-b"] }
      }
    }
  ]
}
```

## Errors

Errors returned for AWS calls name the operation and, when AWS sent one, the request ID, for example `sts:AssumeRole: AccessDenied: ... (request ID 0c6b7f1e-...)`. They never contain keys, session tokens or bearer tokens.

## Flags

| Flag | Default | Meaning |
|---|---|---|
| `--config-file` | none, required | Path of the settings file. |
| `--name` | `aws` | Provider name, a DNS label. cluster-gateway refers to the provider by this name. |
| `--allowed-caller` | none, required | The only username allowed to call, for example `system:serviceaccount:vela-system:kubevela-cluster-gateway`. |

`--namespace` and `--deployment-name` must have a value at start-up. `--namespace` defaults to the pod's namespace, read from the ServiceAccount's mounted `namespace` file. `--deployment-name` defaults to the `DEPLOYMENT_NAME` environment variable, so set that variable (or the flag) in the Deployment. Positional arguments are refused.

The remaining flags come from the SDK: `--namespace`, `--listen-address`, `--health-listen-address`, `--advertise-address`, `--deployment-name`, `--tls-cert-file`, `--tls-key-file`, `--tls-ca-file`, `--leader-elect-lease-duration`, `--leader-elect-renew-deadline`, `--leader-elect-retry-period` and `--health-check-interval`. Run `credential-provider-aws --help` for the full list, and see the SDK's README for the ports, RBAC and deployment.

## Limits

- It has not yet been run against real AWS. The tests use fakes and a local HTTP server.
- There is no Helm chart yet.
- AWS endpoint overrides from the environment (`AWS_ENDPOINT_URL`, `AWS_ENDPOINT_URL_*`, `AWS_CA_BUNDLE`) are not read. The provider's STS and EKS calls go to the regional endpoints of the config's `region`. The IRSA token exchange goes to the regional STS endpoint of `AWS_REGION` from the pod.
- The settings file, including the allowlist, is read only at start-up. Restart the pod after changing it.
- A cluster name used with a `{cluster}` allowlist entry may only contain letters, digits, `.`, `_` and `-`.

## How the SDK is imported

The provider imports the SDK as `github.com/oam-dev/cluster-gateway/credential-providers/sdk`. That module is not published under its module path yet. Until it is, `go.mod` replaces it with a commit on a fork:

```
replace github.com/oam-dev/cluster-gateway/credential-providers => github.com/guidewire-oss/cluster-gateway/credential-providers v0.0.0-20261204052232-7c850176ad03
```

The replacement is a normal module version, so `go build` and the Docker build fetch it from the network like any other dependency. Once the SDK is published upstream, the `replace` line can be removed.

## Build and test

Requires Go 1.27.

```
make build   # bin/credential-provider-aws
make test    # all specs (Ginkgo), CGO_ENABLED=0
make lint    # go vet and gofmt
make image   # docker build -t credential-provider-aws:dev .
```

The image is built from `golang:1.27` and runs on `gcr.io/distroless/static:nonroot` as the numeric user `65532:65532`, so `runAsNonRoot: true` works without `runAsUser`.

The specs include the SDK's conformance suite run against the provider. No spec calls AWS or any network beyond loopback.

## License

Apache License 2.0. See [LICENSE](LICENSE).
