package server

import (
	"fmt"
	"maps"
	"net"
	"net/mail"
	"slices"
	"strings"

	"github.com/clickTwice26/heroci/internal/notify"
	"github.com/clickTwice26/heroci/internal/store"
)

// Notify is one channel of server.yml's `notify:`: where to send messages,
// and about what.
type Notify struct {
	Type   string   `yaml:"type"`   // slack, discord, webhook or email
	Events []string `yaml:"events"` // store.EventKinds; default all
	Repos  []string `yaml:"repos"`  // default all

	URLFile    string `yaml:"url_file"`    // slack, discord, webhook: the URL lets anyone post, so it is a secret
	SecretFile string `yaml:"secret_file"` // webhook: signs the body; optional

	SMTP         string   `yaml:"smtp"` // email: host:port
	Username     string   `yaml:"username"`
	PasswordFile string   `yaml:"password_file"`
	From         string   `yaml:"from"`
	To           []string `yaml:"to"`

	channel notify.Channel // built by validate
}

// validateNotify checks every channel and loads its secrets.
func (c *Config) validateNotify() []string {
	var problems []string
	for _, name := range slices.Sorted(maps.Keys(c.Notify)) {
		prefix := "notify." + name + ": "
		n := c.Notify[name]
		if !labelPattern.MatchString(name) {
			problems = append(problems, prefix+"the name may only use letters, digits, '-' and '_'")
		}
		if n == nil {
			problems = append(problems, prefix+"type is required")
			continue
		}
		for _, e := range n.Events {
			if !slices.Contains(store.EventKinds(), e) {
				problems = append(problems, fmt.Sprintf("%sunknown event %q; use %s", prefix, e, strings.Join(store.EventKinds(), ", ")))
			}
		}
		for _, repo := range n.Repos {
			if _, ok := c.Repos[repo]; !ok {
				problems = append(problems, fmt.Sprintf("%s%q is not in repos", prefix, repo))
			}
		}
		channel, err := n.build()
		if err != nil {
			problems = append(problems, prefix+err.Error())
		}
		n.channel = channel
	}
	return problems
}

func (n *Notify) build() (notify.Channel, error) {
	isEmail := n.Type == "email"
	switch {
	case !isEmail && (n.SMTP != "" || n.Username != "" || n.PasswordFile != "" || n.From != "" || len(n.To) > 0):
		return nil, fmt.Errorf("smtp, username, password_file, from and to are only for type: email")
	case isEmail && n.URLFile != "":
		return nil, fmt.Errorf("url_file is not for type: email")
	case n.Type != "webhook" && n.SecretFile != "":
		return nil, fmt.Errorf("secret_file is only for type: webhook")
	}
	switch n.Type {
	case "slack", "discord", "webhook":
		return n.buildHTTP()
	case "email":
		return n.buildEmail()
	}
	return nil, fmt.Errorf("type must be slack, discord, webhook or email (got %q)", n.Type)
}

func (n *Notify) buildHTTP() (notify.Channel, error) {
	if n.URLFile == "" {
		return nil, fmt.Errorf("url_file is required")
	}
	url, err := readPrivateFile("url_file", n.URLFile)
	if err != nil {
		return nil, err
	}
	if !secureURL(string(url)) {
		return nil, fmt.Errorf("url_file %s must hold an https:// URL (http:// only to this machine)", n.URLFile)
	}
	switch n.Type {
	case "slack":
		return notify.Slack{URL: string(url)}, nil
	case "discord":
		return notify.Discord{URL: string(url)}, nil
	}
	w := notify.Webhook{URL: string(url)}
	if n.SecretFile != "" {
		if w.Secret, err = readPrivateFile("secret_file", n.SecretFile); err != nil {
			return nil, err
		}
		if len(w.Secret) < 16 {
			return nil, fmt.Errorf("the secret in %s is shorter than 16 characters", n.SecretFile)
		}
	}
	return w, nil
}

func (n *Notify) buildEmail() (notify.Channel, error) {
	if _, _, err := net.SplitHostPort(n.SMTP); err != nil {
		return nil, fmt.Errorf("smtp must be host:port, e.g. smtp.example.com:587")
	}
	if n.From == "" || len(n.To) == 0 {
		return nil, fmt.Errorf("from and to are required")
	}
	for _, address := range append([]string{n.From}, n.To...) {
		if a, err := mail.ParseAddress(address); err != nil || a.Address != address {
			return nil, fmt.Errorf("%q is not an email address like ci@example.com", address)
		}
	}
	if (n.Username == "") != (n.PasswordFile == "") {
		return nil, fmt.Errorf("username and password_file go together")
	}
	m := notify.Email{Server: n.SMTP, Username: n.Username, From: n.From, To: n.To}
	if n.PasswordFile != "" {
		password, err := readPrivateFile("password_file", n.PasswordFile)
		if err != nil {
			return nil, err
		}
		m.Password = string(password)
	}
	return m, nil
}

// notifyTargets lists the channels for the sender, by name.
func (c *Config) notifyTargets() []notify.Target {
	var targets []notify.Target
	for _, name := range slices.Sorted(maps.Keys(c.Notify)) {
		n := c.Notify[name]
		targets = append(targets, notify.Target{Name: name, Channel: n.channel, Events: n.Events, Repos: n.Repos})
	}
	return targets
}
