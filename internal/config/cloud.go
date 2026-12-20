package config

import (
	"regexp"
	"strings"

	"github.com/clickTwice26/heroci/internal/errcode"
)

// Checks for the cloud providers' settings.

// SHAVar is replaced by the commit in cloud providers' image names.
const SHAVar = "${HERO_SHA}"

// cloudRunService leaves room for "-<release ID>" in a revision's name,
// which Cloud Run limits to 63 characters.
var cloudRunService = regexp.MustCompile(`^[a-z]([a-z0-9-]{0,43}[a-z0-9])?$`)

func (c *checker) checkCloudRun(p []string, r *CloudRun) {
	if r == nil || r.Service == "" || r.Region == "" || r.Image == "" {
		c.add(errcode.ConfigInvalid, p, "the cloud_run provider needs `cloud_run.service`, `cloud_run.region` and `cloud_run.image`")
		return
	}
	if !cloudRunService.MatchString(r.Service) {
		c.add(errcode.ConfigInvalid, at(p, "service"), "%q must be a service name of at most 45 lowercase letters, digits and '-'", r.Service)
	}
	c.checkCloudImage(at(p, "image"), r.Image)
	c.noFlags(p, r.Region, r.Project)
}

func (c *checker) checkECS(p []string, e *ECS) {
	if e == nil || e.Cluster == "" || e.Service == "" || e.Image == "" {
		c.add(errcode.ConfigInvalid, p, "the ecs provider needs `ecs.cluster`, `ecs.service` and `ecs.image`")
		return
	}
	c.checkCloudImage(at(p, "image"), e.Image)
	c.noFlags(p, e.Cluster, e.Service, e.Region)
}

// checkCloudImage wants one image per commit. With a moving tag such as
// latest, going back to an earlier release could run the broken image.
func (c *checker) checkCloudImage(p []string, image string) {
	if !strings.Contains(image, SHAVar) {
		c.add(errcode.ConfigInvalid, p, "%q must contain %s, so every release has its own image; have a job push it", image, SHAVar)
	}
	c.noFlags(p, image)
}
