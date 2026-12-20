package config

import (
	"strings"
	"testing"
)

// checkDeployRules parses a deploy with each provider block: valid must
// pass, and the others must fail with the given text.
func checkDeployRules(t *testing.T, provider, valid string, invalid map[string]string) {
	t.Helper()
	base := "version: 1\njobs:\n  a:\n    steps: [{run: x}]\ndeploy:\n  prod:\n    provider: " + provider + "\n"
	if _, err := Parse([]byte(base + "    " + valid + "\n")); err != nil {
		t.Errorf("valid %s deploy: %v", provider, err)
	}
	for block, want := range invalid {
		_, err := Parse([]byte(base + "    " + block + "\n"))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: error %v, want %q", block, err, want)
		}
	}
}

func TestCloudRunProviderRules(t *testing.T) {
	checkDeployRules(t, "cloud_run", "cloud_run: {service: web, region: europe-west4, image: 'eu.gcr.io/shop/web:${HERO_SHA}'}", map[string]string{
		"": "needs `cloud_run.service`",
		"cloud_run: {service: Web, region: r, image: 'x:${HERO_SHA}'}":   "must be a service name",
		"cloud_run: {service: web, region: r, image: 'x:latest'}":        "must contain ${HERO_SHA}",
		"cloud_run: {service: web, region: --x, image: 'x:${HERO_SHA}'}": "may not start with '-'",
	})
}
