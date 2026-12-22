package server

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/clickTwice26/heroci/internal/config"
	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/oidc"
	"github.com/clickTwice26/heroci/internal/workspace"
)

// DefaultConfigPath is where hero serve looks for its configuration.
const DefaultConfigPath = "/etc/hero/server.yml"

// Config is server.yml.
type Config struct {
	Version       int             `yaml:"version"`
	Listen        string          `yaml:"listen"`         // webhook address, e.g. "127.0.0.1:8080"
	DataDir       string          `yaml:"data_dir"`       // database, mirrors, logs, inbox
	Workers       int             `yaml:"workers"`        // runs at the same time
	MaxAttempts   int             `yaml:"max_attempts"`   // tries for a run interrupted by a crash
	ShutdownGrace config.Duration `yaml:"shutdown_grace"` // time running runs get to finish on stop
	// ReconcileEvery is how often branch heads are compared with what was
	// built, to catch pushes whose webhook never arrived.
	ReconcileEvery config.Duration `yaml:"reconcile_every"`
	GitHub         *GitHub         `yaml:"github"` // optional: report runs as check runs
	// SecretsKeyFile is the key that seals secrets (hero keygen). Default:
	// the systemd credential secrets.key if there is one, else
	// /etc/hero/secrets.key. Without it, secrets cannot be set or used.
	SecretsKeyFile string           `yaml:"secrets_key_file"`
	Repos          map[string]*Repo `yaml:"repos"` // "owner/name" → settings
	// Labels are this server's labels for runs_on, besides its OS and
	// architecture, which it always has.
	Labels []string `yaml:"labels"`
	Agents *Agents  `yaml:"agents"` // optional: other machines that run jobs
	OIDC   *OIDC    `yaml:"oidc"`   // optional: sign ID tokens for jobs to log in to clouds
	// Notify are the channels that hear about failures, deploys and
	// waiting approvals, by a name of your choice.
	Notify map[string]*Notify `yaml:"notify"`
}

// OIDC makes the server an OpenID Connect issuer.
type OIDC struct {
	// Issuer is the server's public https URL, without a path: clouds
	// fetch Issuer/.well-known/openid-configuration from it, and jobs ask
	// Issuer/oidc/token for tokens.
	Issuer string `yaml:"issuer"`
}

// Agents configures the port hero agents connect to.
type Agents struct {
	Listen string   `yaml:"listen"` // e.g. ":7443"; open it to the agents' machines only
	Hosts  []string `yaml:"hosts"`  // names or IPs agents reach the server by; they go in its certificate
}

// Repo is one repository heroci builds.
type Repo struct {
	CloneURL          string `yaml:"clone_url"`
	WebhookSecretFile string `yaml:"webhook_secret_file"`
	Report            *bool  `yaml:"report"` // show runs on GitHub; default true when github is set
	Badge             bool   `yaml:"badge"`  // serve a public status badge
	// Shadow runs the pipeline on every push and pull request, but never
	// deploys and never reports to GitHub: for trying heroci next to
	// another CI system (`hero compare` shows both).
	Shadow bool `yaml:"shadow"`

	secret []byte // read from WebhookSecretFile by LoadConfig
}

// Secret is the webhook secret, loaded from WebhookSecretFile.
func (r *Repo) Secret() []byte { return r.secret }

// LoadConfig reads, completes and validates server.yml, and loads the
// webhook secrets it points to.
func LoadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path) //nolint:gosec // the operator's own config file
	if err != nil {
		return nil, errcode.Wrap(errcode.ServerConfig, err, "read %s", path)
	}
	var c Config
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil {
		return nil, errcode.Wrap(errcode.ServerConfig, err, "%s", path)
	}
	c.fillDefaults()
	if problems := c.validate(); len(problems) > 0 {
		return nil, errcode.New(errcode.ServerConfig, "%s:\n  %s", path, strings.Join(problems, "\n  "))
	}
	return &c, nil
}

// ParseLoose reads server.yml without validating it or loading the files
// it names. Backup and restore use it, where those files may be missing.
func ParseLoose(data []byte) (*Config, error) {
	var c Config
	if err := yaml.Unmarshal(data, &c); err != nil {
		return nil, errcode.Wrap(errcode.ServerConfig, err, "server.yml")
	}
	c.fillDefaults()
	return &c, nil
}

// KeyFiles lists the secret files the config names: the secrets key, the
// webhook secrets, the GitHub and notify credentials and, with agents:, the agents
// CA (without it, a restored server would have to join every agent again).
func (c *Config) KeyFiles() []string {
	files := []string{c.SecretsKeyFile}
	for _, name := range sortedRepoNames(c.Repos) {
		if r := c.Repos[name]; r != nil && r.WebhookSecretFile != "" {
			files = append(files, r.WebhookSecretFile)
		}
	}
	if c.GitHub != nil {
		files = append(files, c.GitHub.PrivateKeyFile, c.GitHub.TokenFile)
	}
	for _, n := range c.Notify {
		if n != nil {
			files = append(files, n.URLFile, n.SecretFile, n.PasswordFile)
		}
	}
	if c.Agents != nil {
		files = append(files, filepath.Join(c.DataDir, "agents", "ca-key.pem"), filepath.Join(c.DataDir, "agents", "ca.pem"))
	}
	files = slices.DeleteFunc(files, func(f string) bool { return f == "" })
	for i := range files {
		files[i] = filepath.Clean(files[i])
	}
	slices.Sort(files)
	return slices.Compact(files)
}

func sortedRepoNames(repos map[string]*Repo) []string {
	return slices.Sorted(maps.Keys(repos))
}

func (c *Config) fillDefaults() {
	if c.Listen == "" {
		c.Listen = "127.0.0.1:8080"
	}
	if c.DataDir == "" {
		c.DataDir = "/var/lib/hero"
	}
	if c.Workers == 0 {
		c.Workers = 2
	}
	if c.MaxAttempts == 0 {
		c.MaxAttempts = 2
	}
	if c.ReconcileEvery == 0 {
		c.ReconcileEvery = config.Duration(5 * time.Minute)
	}
	if c.ShutdownGrace == 0 {
		c.ShutdownGrace = config.Duration(5 * time.Minute)
	}
	if c.SecretsKeyFile == "" {
		c.SecretsKeyFile = defaultKeyFile(os.Getenv("CREDENTIALS_DIRECTORY"))
	}
}

// defaultKeyFile prefers the key systemd hands over with
// LoadCredential=secrets.key: it can stay readable only by root on disk.
func defaultKeyFile(credentialsDir string) string {
	if credentialsDir != "" {
		path := filepath.Join(credentialsDir, "secrets.key")
		if _, err := os.Stat(path); err == nil { //nolint:gosec // systemd sets CREDENTIALS_DIRECTORY, not a user
			return path
		}
	}
	return "/etc/hero/secrets.key"
}

// validate returns every problem, and loads secrets as it goes.
func (c *Config) validate() []string {
	var problems []string
	if c.Version != 1 {
		problems = append(problems, fmt.Sprintf("version: must be 1 (got %d)", c.Version))
	}
	if c.Workers < 1 || c.MaxAttempts < 1 || c.ShutdownGrace < 0 {
		problems = append(problems, "workers and max_attempts must be at least 1, shutdown_grace positive")
	}
	if c.ReconcileEvery < config.Duration(time.Minute) {
		problems = append(problems, "reconcile_every: must be at least 1m, to be kind to GitHub")
	}
	if len(c.Repos) == 0 {
		problems = append(problems, "repos: at least one repository is required")
	}
	for _, name := range slices.Sorted(maps.Keys(c.Repos)) {
		problems = append(problems, c.validateRepo(name)...)
	}
	if c.GitHub != nil {
		problems = append(problems, c.GitHub.validate()...)
	}
	problems = append(problems, c.validateNotify()...)
	for _, l := range c.Labels {
		if !labelPattern.MatchString(l) {
			problems = append(problems, fmt.Sprintf("labels: %q may only use letters, digits, '-' and '_'", l))
		}
	}
	if c.OIDC != nil {
		if err := oidc.CheckURL(c.OIDC.Issuer); err != nil {
			problems = append(problems, "oidc.issuer: "+err.Error())
		}
	}
	if c.Agents != nil && (c.Agents.Listen == "" || len(c.Agents.Hosts) == 0) {
		problems = append(problems, "agents: needs listen (e.g. \":7443\") and hosts (how agents reach this server)")
	}
	return problems
}

var labelPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

func (c *Config) validateRepo(name string) []string {
	repo := c.Repos[name]
	prefix := "repos." + name + ": "
	switch {
	case !workspace.ValidRepo(name):
		return []string{prefix + `name must be "owner/name"`}
	case repo == nil || repo.CloneURL == "":
		return []string{prefix + "clone_url is required"}
	case repo.WebhookSecretFile == "":
		return []string{prefix + "webhook_secret_file is required"}
	}
	secret, err := readSecret(repo.WebhookSecretFile)
	if err != nil {
		return []string{prefix + err.Error()}
	}
	repo.secret = secret
	return nil
}

// readSecret reads the webhook secret file named by key.
func readSecret(path string) ([]byte, error) {
	secret, err := readPrivateFile("webhook_secret_file", path)
	if err != nil {
		return nil, err
	}
	if len(secret) < 16 {
		return nil, fmt.Errorf("webhook secret in %s is shorter than 16 characters", path)
	}
	return secret, nil
}

// readPrivateFile reads a file holding a secret, named by the setting key,
// and refuses one other users can read.
func readPrivateFile(key, path string) ([]byte, error) {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%s %s does not exist", key, path)
	}
	if err != nil {
		return nil, err
	}
	if info.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("%s %s can be read by other users; run: chmod 600 %s", key, path, path)
	}
	data, err := os.ReadFile(path) //nolint:gosec // path comes from the operator's config
	if err != nil {
		return nil, err
	}
	return bytes.TrimSpace(data), nil
}

// CloneURL returns the configured clone URL of a repository.
func (c *Config) CloneURL(repo string) (string, bool) {
	r, ok := c.Repos[repo]
	if !ok || r == nil {
		return "", false
	}
	return r.CloneURL, true
}
