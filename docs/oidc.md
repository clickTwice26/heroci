# Cloud logins without keys (OIDC)

A job can log in to AWS, Google Cloud or Azure **without a cloud key stored in heroci**. The
heroci server signs a short-lived ID token that says which repository, branch and run the
job is building, and the cloud trusts tokens from your server for the roles you choose.
It works the way GitHub Actions' OIDC tokens do, with your server as the issuer.

## 1. Make the server an issuer

Clouds fetch the server's public keys, so the server needs a public **https** address with
a valid certificate. Put heroci's `listen` address behind a reverse proxy such as Caddy,
and forward at least these paths to it:

| Path | Purpose |
|---|---|
| `GET /.well-known/openid-configuration` | the discovery document clouds read |
| `GET /.well-known/jwks` | the public keys tokens are checked with |
| `GET /oidc/token` | where jobs ask for tokens (needs a job's request token) |

Then add to `/etc/hero/server.yml`, and restart:

```yaml
oidc:
  issuer: https://ci.example.com   # https, no path
```

The server makes its signing key at `data_dir/oidc/signing-key.pem` when it first starts.
To check it works: `curl https://ci.example.com/.well-known/openid-configuration`.

## 2. Let the job ask

```yaml
jobs:
  deploy:
    id_token: true
    steps:
      - run: ./deploy.sh
```

Only jobs with `id_token: true` can get tokens. Their steps get:
- `HERO_OIDC_REQUEST_URL` and `HERO_OIDC_REQUEST_TOKEN`;
- the same values as `ACTIONS_ID_TOKEN_REQUEST_URL` and `ACTIONS_ID_TOKEN_REQUEST_TOKEN`,
  GitHub's names, so actions such as `aws-actions/configure-aws-credentials`,
  `google-github-actions/auth` and `azure/login` work unchanged.

A step can also ask itself, naming the audience the cloud expects:

```bash
curl -fsS -H "Authorization: Bearer $HERO_OIDC_REQUEST_TOKEN" \
  "$HERO_OIDC_REQUEST_URL&audience=sts.amazonaws.com" \
  | sed 's/.*"value":"\([^"]*\)".*/\1/' > /tmp/id-token
```

Jobs on build agents reach the same URL, so agents need to reach the issuer address too.

## What a token says

Tokens are JWTs signed with RS256, valid for 10 minutes. Their claims have GitHub's names:

| Claim | Example |
|---|---|
| `iss` | `https://ci.example.com` |
| `aud` | what the step asked for; the issuer URL if it did not ask |
| `sub` | `repo:acme/app:ref:refs/heads/main`, `repo:acme/app:ref:refs/tags/v1.2.0`, or `repo:acme/app:pull_request` |
| `repository`, `repository_owner` | `acme/app`, `acme` |
| `ref`, `ref_type`, `sha` | `refs/heads/main`, `branch`, the commit |
| `event_name` | `push`, `pull_request`, `schedule`, `workflow_dispatch` (manual runs), `workflow_run` (`on.after`) |
| `run_id`, `run_attempt`, `job` | heroci's run number, attempt and job ID |
| `actor`, `runner_environment` | `hero`, `self-hosted` |

**Trust only the subjects you mean**: a trust policy that accepts any `sub` of your
repository lets every branch and pull request log in. Pull requests have their own subject,
`repo:<repo>:pull_request`, as on GitHub.

## AWS

1. In IAM, add an identity provider: type OpenID Connect, provider URL
   `https://ci.example.com`, audience `sts.amazonaws.com`.
2. Give a role a trust policy for it:

```json
{
  "Version": "2012-10-17",
  "Statement": [{
    "Effect": "Allow",
    "Principal": { "Federated": "arn:aws:iam::123456789012:oidc-provider/ci.example.com" },
    "Action": "sts:AssumeRoleWithWebIdentity",
    "Condition": {
      "StringEquals": {
        "ci.example.com:aud": "sts.amazonaws.com",
        "ci.example.com:sub": "repo:acme/app:ref:refs/heads/main"
      }
    }
  }]
}
```

3. In the job, with the token in a file as above, the AWS CLI and SDKs log in by themselves:

```yaml
    id_token: true
    env:
      AWS_ROLE_ARN: arn:aws:iam::123456789012:role/deploy
      AWS_WEB_IDENTITY_TOKEN_FILE: /tmp/id-token
```

Or use `aws-actions/configure-aws-credentials` with `role-to-assume:` (a Node action: the
machine or the job's image needs `node`).

## Google Cloud

1. Create a workload identity pool and an OIDC provider in it, with issuer
   `https://ci.example.com`, attribute mapping `google.subject=assertion.sub` and
   `attribute.repository=assertion.repository`, and a condition such as
   `assertion.repository == 'acme/app'`.
2. Let the pool's principal for your subject (`principal://iam.googleapis.com/projects/<number>/locations/global/workloadIdentityPools/<pool>/subject/repo:acme/app:ref:refs/heads/main`)
   impersonate a service account (`roles/iam.workloadIdentityUser`).
3. In the job, use `google-github-actions/auth` with `workload_identity_provider:` and
   `service_account:`, or ask for a token whose audience is the provider's full name and
   give it to `gcloud` in a credential configuration file
   (`gcloud iam workload-identity-pools create-cred-config`).

## Azure

1. On an app registration or user-assigned managed identity, add a federated credential:
   issuer `https://ci.example.com`, subject `repo:acme/app:ref:refs/heads/main`, audience
   `api://AzureADTokenExchange`.
2. In the job, use `azure/login` with `client-id:`, `tenant-id:` and `subscription-id:`, or
   ask for a token with that audience and run
   `az login --service-principal -u <client-id> -t <tenant-id> --federated-token "$(cat /tmp/id-token)"`.

## How it stays safe

- A job's request token works only while the job runs, and is hidden as `***` in logs.
- Tokens expire after 10 minutes; ask again for a new one.
- Shadow runs (`shadow: true`) get no tokens: shadow mode never deploys.
- Pull requests from forks are never built, so they never get tokens.
- The signing key stays on the server and is not in `hero backup` archives. If it is lost,
  the server makes a new one; clouds fetch the new public key when they next check a token.
