#!/bin/sh
# Installs or updates heroci on this server. hero connect uploads this
# script with the files next to it and runs it with sudo. Safe to run
# again: it never overwrites server.yml, a key or a webhook secret.
set -eu
dir=$(dirname "$0")
repo_secret="$1" # webhook secret file of the repository hero connect adds

say() { printf '  %s\n' "$*"; }

command -v systemctl >/dev/null || { echo "hero connect needs a Linux server with systemd" >&2; exit 1; }

# 1. The binary. The previous one stays as hero.previous for rollback.
if [ -x /usr/local/bin/hero ]; then
	cp -p /usr/local/bin/hero /usr/local/bin/hero.previous
fi
install -m 0755 "$dir/hero" /usr/local/bin/hero.new
mv -f /usr/local/bin/hero.new /usr/local/bin/hero
say "installed $(/usr/local/bin/hero version)"

# 2. The hero user, which runs hero serve and the builds.
if ! id hero >/dev/null 2>&1; then
	useradd --system --home-dir /var/lib/hero --shell /usr/sbin/nologin hero
	say "created user hero"
fi
install -d -o hero -g hero -m 0750 /etc/hero /var/lib/hero

# 3. Keys: the secrets key and the repository's webhook secret.
if [ ! -e /etc/hero/secrets.key ]; then
	/usr/local/bin/hero keygen /etc/hero/secrets.key >/dev/null
	chown hero:hero /etc/hero/secrets.key
	say "created /etc/hero/secrets.key: keep a copy somewhere safe"
fi
if [ ! -e "$repo_secret" ]; then
	umask 077
	od -An -tx1 -N32 /dev/urandom | tr -d ' \n' >"$repo_secret"
	chown hero:hero "$repo_secret"
	say "created webhook secret $repo_secret"
fi

# 4. server.yml, only if there is none: an existing one is the operator's.
if [ ! -e /etc/hero/server.yml ]; then
	install -o hero -g hero -m 0640 "$dir/server.yml" /etc/hero/server.yml
	say "wrote /etc/hero/server.yml"
else
	say "kept the existing /etc/hero/server.yml"
fi

# 5. The systemd unit, then a check before (re)starting anything.
install -m 0644 "$dir/hero.service" /etc/systemd/system/hero.service
runuser -u hero -- /usr/local/bin/hero serve --check --config /etc/hero/server.yml
systemctl daemon-reload
systemctl enable --quiet hero
systemctl restart hero
say "hero serve started"

# 6. Let the user who ran this reach hero serve from their computer.
if [ -n "${SUDO_USER:-}" ] && [ "$SUDO_USER" != root ]; then
	usermod -aG hero "$SUDO_USER"
	say "added $SUDO_USER to the hero group"
fi
