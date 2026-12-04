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
| `region` | yes | The AWS region of the cluster, for example `us-west-2`. |
| `roleArn` | yes | The spoke role to assume. It must have `eks:DescribeCluster` on the cluster and be mapped to a Kubernetes identity on the spoke. |
| `externalId` | yes | Sent as the external ID on every `sts:AssumeRole` call. |
| `accountRoleArn` | no | A role to assume first, before `roleArn`. Use it when the spoke role trusts a role in its own account rather than the hub role. |
| `identity` | no | `podIdentity` or `irsa`: which hub identity starts the chain. Defaults to `defaultIdentity` from the settings file. |

Example:

```json
{
  "clusterName": "team-a-prod",
  "region": "us-west-2",
  "roleArn": "arn:aws:iam::222222222222:role/vela-team-a-prod",
  "externalId": "team-a-prod-7f3c"
}
```

No other fields are allowed.

## Settings file

The provider reads a YAML settings file given with `--config-file`:

```yaml
allowedRoles:
  - arn:aws:iam::222222222222:role/vela-{cluster}
  - arn:aws:iam::333333333333:role/vela-shared
defaultIdentity: podIdentity
```

- `allowedRoles` (required, not empty): the roles a config may name in `roleArn` and `accountRoleArn`. A request whose roles are not on the list is refused before any call to AWS. An entry must match the role ARN exactly. `{cluster}` in an entry is replaced with the name cluster-gateway uses for the spoke, so one entry can cover one role per cluster. An entry with `{cluster}` never matches when that name is empty or contains anything other than letters, digits, `.`, `_` and `-`.
- `defaultIdentity` (optional): `podIdentity` (the default) or `irsa`. The pod must have this identity, or the provider does not start.

Unknown keys are an error. The file is read once at start-up.

## Hub identities

The provider gets its own AWS credentials from the pod environment. It does not use the AWS SDK's default credential chain, because that chain always prefers IRSA when both are present. Instead it builds one source per identity it finds:

| Identity | Enabled when these are set | Set by |
|---|---|---|
| `podIdentity` | `AWS_CONTAINER_CREDENTIALS_FULL_URI`; the token in `AWS_CONTAINER_AUTHORIZATION_TOKEN_FILE` is sent with each request and re-read every time | The EKS Pod Identity agent, when a Pod Identity association exists for the ServiceAccount. |
| `irsa` | `AWS_WEB_IDENTITY_TOKEN_FILE`, `AWS_ROLE_ARN` and `AWS_REGION` | The EKS pod identity webhook, when the ServiceAccount has the `eks.amazonaws.com/role-arn` annotation. |

If neither is present, the provider does not start. It also does not start when the IRSA variables are set without `AWS_REGION`. If both are present, a config can pick either with `identity`. The names of the identities the pod has are published in the registration Secret under the key `identities` (for example `podIdentity,irsa`).

The health check retrieves credentials from every identity the pod has.

## IAM setup

The chain for one request is: hub role, then the optional account role, then the spoke role.

1. **Hub role.** Bound to the provider's ServiceAccount. For Pod Identity its trust policy trusts the service principal `pods.eks.amazonaws.com` (actions `sts:AssumeRole` and `sts:TagSession`) and you create a Pod Identity association. For IRSA it trusts the hub cluster's OIDC provider for that ServiceAccount (`sts:AssumeRoleWithWebIdentity`). It needs `sts:AssumeRole` and `sts:TagSession` on the roles it assumes next.
2. **Account role (optional).** Set `accountRoleArn` to go through a role in another account first. Its trust policy names the hub role and requires the external ID. It needs `sts:AssumeRole` and `sts:TagSession` on the spoke role.
3. **Spoke role.** Its trust policy names the role that assumes it (the hub role, or the account role), requires the external ID (`sts:ExternalId`), allows `sts:TagSession`, and requires the session tag `vela-cluster` to equal the name cluster-gateway uses for the spoke. The provider sets that tag on every call. The role needs `eks:DescribeCluster` on its cluster, and the spoke cluster needs an EKS access entry (or an `aws-auth` mapping) that gives the role a Kubernetes identity and the permissions cluster-gateway needs.

Each assumed session lasts 900 seconds. The session name is `vela-<cluster>`.

Example trust policy for a spoke role in account `222222222222`, assumed directly by a hub role in account `111111111111`, for the spoke `team-a-prod`:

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
          "sts:ExternalId": "team-a-prod-7f3c",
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

## Flags

| Flag | Default | Meaning |
|---|---|---|
| `--config-file` | none, required | Path of the settings file. |
| `--name` | `aws` | Provider name, a DNS label. cluster-gateway refers to the provider by this name. |
| `--allowed-caller` | none, required | The only username allowed to call, for example `system:serviceaccount:vela-system:kubevela-cluster-gateway`. |

The remaining flags come from the SDK: `--namespace`, `--listen-address`, `--health-listen-address`, `--advertise-address`, `--deployment-name`, `--tls-cert-file`, `--tls-key-file`, `--tls-ca-file`, `--leader-elect-lease-duration`, `--leader-elect-renew-deadline`, `--leader-elect-retry-period` and `--health-check-interval`. Run `credential-provider-aws --help` for the full list, and see the SDK's README for the ports, RBAC and deployment.

## Limits

- It has not yet been run against real AWS. The tests use fakes and a local HTTP server.
- There is no Helm chart yet.
- AWS endpoint overrides from the environment (`AWS_ENDPOINT_URL`, `AWS_ENDPOINT_URL_*`, `AWS_CA_BUNDLE`) are not read. The provider always calls the public STS and EKS endpoints of the config's region.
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

The image is built from `golang:1.27` and runs on `gcr.io/distroless/static:nonroot` as a non-root user.

The specs include the SDK's conformance suite run against the provider. No spec calls AWS or any network beyond loopback.

## License

Apache License 2.0. See [LICENSE](LICENSE).
