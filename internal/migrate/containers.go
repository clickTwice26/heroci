package migrate

import (
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/clickTwice26/heroci/internal/config"
)

const containerWhy = "heroci runs it with docker or podman on the server or agent, with the checkout mounted at the same path"

// container converts a job's container:. Its env: is given to the job,
// as steps are its only users.
func (c *converter) container(where string, ct *Container, job *config.Job) {
	if ct == nil {
		return
	}
	where += " container"
	image, _, unknown := shellVars(ct.Image)
	if image == "" || len(unknown) > 0 {
		c.add(Manual, where, "not converted", "heroci container images may use matrix values, nothing else", docMatrix)
		return
	}
	job.Container = &config.Container{Image: image}
	c.add(Mapped, where, "container: "+image, containerWhy, docMatrix)
	for _, key := range ct.Keys {
		switch key {
		case "image":
		case "env":
			if job.Env == nil {
				job.Env = map[string]string{}
			}
			maps.Copy(job.Env, c.env(where+".env", ct.Env).vars)
		default:
			c.add(Manual, where+"."+key, "not converted", "heroci containers take an image only", docMatrix)
		}
	}
}

// services converts a job's services:.
func (c *converter) services(where string, services map[string]*Container, job *config.Job) {
	for _, name := range slices.Sorted(maps.Keys(services)) {
		svc := services[name]
		at := where + " services." + name
		if svc == nil || !labelName.MatchString(name) || svc.Image == "" || strings.Contains(svc.Image, "${{") {
			c.add(Manual, at, "not converted", "heroci services need a plain name and image", docMatrix)
			continue
		}
		out := &config.Service{Image: svc.Image, Env: c.env(at+".env", svc.Env).vars}
		out.Ports = c.servicePorts(at, svc.Ports)
		out.Health = c.serviceHealth(at, svc.Options)
		c.unknownKeys(at, svc.Keys, "image", "env", "ports", "options")
		if job.Services == nil {
			job.Services = map[string]*config.Service{}
		}
		job.Services[name] = out
		env := "HERO_SERVICE_" + strings.ToUpper(strings.ReplaceAll(name, "-", "_"))
		c.add(Mapped, at, "service "+svc.Image, containerWhy+". Steps in a container reach it as "+name+
			"; steps on the host at $"+env+"_HOST:$"+env+"_PORT, not at the port GitHub published", docMatrix)
	}
}

// servicePorts keeps the container side of "host:container" ports:
// heroci picks the host port itself.
func (c *converter) servicePorts(where string, ports []string) []int {
	var out []int
	for _, p := range ports {
		_, container, _ := strings.Cut(p, ":")
		if container == "" {
			container = p
		}
		container, _, _ = strings.Cut(container, "/")
		n, err := strconv.Atoi(container)
		if err != nil || n < 1 || n > 65535 {
			c.add(Manual, where+".ports", p+" not converted", "heroci publishes plain container ports", docMatrix)
			continue
		}
		out = append(out, n)
	}
	return out
}

// healthCmd finds --health-cmd in docker options, quoted or not.
var healthCmd = regexp.MustCompile(`--health-cmd[= ](?:"([^"]*)"|'([^']*)'|(\S+))`)

// serviceHealth takes --health-cmd from a service's docker options; the
// other options are dropped, and said so.
func (c *converter) serviceHealth(where, options string) string {
	if options == "" {
		return ""
	}
	health := ""
	if m := healthCmd.FindStringSubmatch(options); m != nil {
		health = m[1] + m[2] + m[3]
		options = strings.TrimSpace(strings.Replace(options, m[0], "", 1))
	}
	if options != "" {
		c.add(Mapped, where+".options", "not kept: "+options, "heroci runs the health command until it passes, and takes no other docker options", docMatrix)
	}
	return health
}
