package migrate

// idToken converts permissions: id-token: write. A job's permissions
// replace its workflow's, as on GitHub.
func (c *converter) idToken(where string, w *Workflow, j *Job) bool {
	perms := j.Permissions
	if !perms.Set {
		perms = w.Permissions
	}
	if perms.IDToken {
		c.add(Mapped, where+" id_token", "id_token: true",
			"heroci signs the job's ID tokens: set oidc.issuer in server.yml, and in the cloud trust heroci's issuer "+
				"in place of token.actions.githubusercontent.com; the claims and the subject keep GitHub's names", docOIDC)
	}
	return perms.IDToken
}
