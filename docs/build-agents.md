# Build agents

The server runs jobs itself. Add **agents** when a job needs another machine: another OS
or architecture, a GPU, or more CPUs. An agent is the same `hero` binary, running
`hero agent run`.

## How a job picks a machine

```yaml
jobs:
  test:                       # no runs_on: runs on the server
    steps: [{ run: go test ./... }]
  train:
    runs_on: [linux, gpu]     # needs a machine with both labels
    steps: [{ run: make train }]
```

- The server has its OS and architecture as labels (`linux`, `amd64`, ...), plus
  `labels:` from server.yml. A job it matches runs on the server.
- Any other job goes to an active agent with every label. Agents run one job at a time;
  the job waits until one is free.
- If no agent has the labels, the job fails at once with HERO-E2102.
- `hero run` on your computer ignores `runs_on`.

## Turn on the agents port

In server.yml:

```yaml
agents:
  listen: ":7443"                 # open this port to the agents' machines only
  hosts: [ci.example.com]         # how agents reach the server; goes in its certificate
labels: [docker]                  # optional: extra labels for the server itself
```

Restart heroci. On first start it creates a small certificate authority in
`<data_dir>/agents/`. Back it up with the rest of the data dir.

## Add an agent

From your computer:

```bash
hero agents add gpu-1 --labels linux,gpu
```

It prints a command with a one-time token. Run that command on the agent machine within
24 hours:

```bash
hero agent join https://ci.example.com:7443 gpu-1.XXXX --fingerprint sha256:...
hero agent run
```

For a permanent agent, install `contrib/systemd/hero-agent.service`. It runs as the
`hero-agent` user, with its identity in `/var/lib/hero-agent`.

```bash
hero agents                  # name, state, labels, last seen
hero agents revoke gpu-1     # it can no longer connect, from its next request
```

To change an agent's labels, revoke it and add it again.

## Security

- **Agents connect out** to the server, so they need no open port and work behind NAT.
- **Mutual TLS.** Both sides trust only the server's own CA. On join, the agent checks
  the CA's fingerprint, so it cannot be tricked into joining another server.
- **Tokens** work once, expire after 24 hours, and the server stores only their hash.
- **Certificates** last 24 hours and are renewed while the agent runs. The server accepts
  only each agent's latest certificate, and checks the agent on every request, so
  revoking takes effect at once.
- **Labels are the server's.** The server decides an agent's labels when it is added,
  not the agent.
- **An agent gets only its job:** the checkout, and the secrets that job lists. Secret
  values are masked in the log on the agent and again on the server.

## What happens when things fail

- **The agent stops or loses the network:** it posts the log at least every 5 seconds.
  After 60 seconds of silence, the job fails with "agent stopped answering".
- **The run is cancelled:** the agent's next log post gets 410 Gone, and it stops the
  job.
- **The server restarts:** its runs are retried, as always. Agents drop the jobs the new
  server does not know, and claim new ones.
- **Artifacts** are sent back to the server and kept as usual. Caches and step skipping
  stay on the server; agents do not use them yet.
