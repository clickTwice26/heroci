// Package oidc makes heroci an OpenID Connect issuer, so a job can log in
// to AWS, Google Cloud or Azure without a stored key: the cloud trusts
// tokens heroci signs for one repository, branch or event, as it trusts
// GitHub Actions' tokens.
//
// The server publishes its discovery document and public keys under
// /.well-known/, signs short-lived ID tokens (JWTs, RS256), and hands
// them only to jobs that ask (id_token: true), through GitHub's request
// protocol: a job gets ACTIONS_ID_TOKEN_REQUEST_URL and
// ACTIONS_ID_TOKEN_REQUEST_TOKEN, so actions that use GitHub's tokens
// work as they are. The request token is good only while its job runs.
//
// Claims have GitHub's names and its subject format
// ("repo:owner/name:ref:refs/heads/main"), so cloud trust policies
// written for GitHub carry over with the issuer changed.
package oidc
