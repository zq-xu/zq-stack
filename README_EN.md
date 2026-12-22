# zq-stack

zq-stack is a local dev-environment orchestrator for individual developers. It ships as a single binary, `zqstack`, which uses one `<resource> <verb>` command grammar to deploy docker services, a kind cluster, and helm components inside that cluster.

[中文](README.md) · [Architecture](docs/en/architecture.md) · [Contributor conventions](AGENTS.md)

## Contents

- [Scope](#scope)
- [Components](#components)
- [Requirements](#requirements)
- [Install](#install)
- [Quick start](#quick-start)
- [Command reference](#command-reference)
- [Configuration](#configuration)
- [Endpoints](#endpoints)
- [Credentials and security](#credentials-and-security)
- [Data and uninstall](#data-and-uninstall)
- [Troubleshooting](#troubleshooting)
- [Limitations](#limitations)
- [Development](#development)

## Scope

| In scope | Out of scope |
| --- | --- |
| Single-machine development, integration testing, demos | Production or shared environments |
| Offline or slow networks (charts are embedded; images are reused after the first pull) | Multi-user authentication, real TLS chains |
| Reproducible version sets (every image and chart is pinned) | Tracking upstream latest |

Design decisions:

- Every published host port binds to the IPv4 loopback only (`127.0.0.1`); nothing is reachable from the LAN.
- Containers use `restartPolicy=unless-stopped`: they come back after a docker or host restart, and stay down if you stopped them by hand.
- There is one configuration source, `manifest.yaml`. Every field is optional; omitted fields use built-in defaults.
- Minimal resources by default: every container and every in-cluster workload carries CPU/memory limits, sized to run stably on a laptop rather than for throughput. Raise them in the manifest (see [Resource limits](#resource-limits)).

## Components

### Local services and cluster

| Command | Component | Version | Host ports |
| --- | --- | --- | --- |
| `gitea` | Gitea (web + ssh) | `gitea/gitea:28.4.0` | 3000 / 2222 |
| `registry` | Docker Registry + Joxit UI | `registry:3.1.2` / `joxit/docker-registry-ui:2.6.0` | 5001 / 8080 |
| `redis` | Redis | `redis:8.12.0-alpine` | 6379 |
| `kafka` | Kafka (single-node KRaft) | `apache/kafka:4.4.0` | 9092 |
| `rustfs` | RustFS (S3-compatible object store, API + console) | `rustfs/rustfs:1.1.0` | 9000 / 9001 |
| `kind` | kind cluster (single or multi-node) | `kindest/node:v1.37.0` | 8088 / 8443 (gateway) |

### In-cluster components (`zqstack k8s <component>`)

| Component | Chart | Purpose | URL on local kind |
| --- | --- | --- | --- |
| traefik | `traefik-43.0.0` | Shared ingress gateway | gateway ports 8088 / 8443 |
| radar | `radar-1.21.5` | Kubernetes visualization | `http://radar.localhost:8088` |
| prometheus | `prometheus-31.0.0` | Metrics (no alertmanager / pushgateway by default) | `http://prometheus.localhost:8088` |
| grafana | `grafana-10.5.15` | Dashboards (Prometheus data source pre-provisioned) | `http://grafana.localhost:8088` |
| argocd | `argo-cd-10.20.0` | GitOps delivery | `http://argocd.localhost:8088` |
| kargo | `kargo-1.12.7` | GitOps promotion | `https://kargo.localhost:8443` |
| keda | `keda-2.21.1` | Event-driven autoscaling | no UI |

Chart inventory and upgrade conventions: [assets/charts/README.md](assets/charts/README.md).

## Requirements

| Dependency | Requirement | Used for |
| --- | --- | --- |
| OS | macOS or Linux | The state file uses `flock`; Windows is not supported |
| Docker-compatible runtime | Docker Desktop / Colima / OrbStack / Rancher Desktop | Local services and kind nodes; common sockets are auto-discovered when `DOCKER_HOST` is unset |
| [kind](https://kind.sigs.k8s.io/) CLI | Any recent release | Creating and deleting the cluster; the node image is pinned by zqstack, so it does not drift with the kind version |
| Go | 1.26+ | Building from source only |
| kubectl | Optional | Manual troubleshooting; zqstack talks to the cluster through client-go and the Helm SDK and needs neither kubectl nor the helm CLI |

Sizing: docker services alone need nothing special. Running kind together with prometheus, grafana, argocd and kargo, allocate at least 6 GiB of memory to Docker.

## Install

### One-line install

[Releases](https://github.com/zq-xu/zq-stack/releases) ship prebuilt archives for `darwin`/`linux` × `amd64`/`arm64`; no Go toolchain needed:

```bash
curl -fsSL https://raw.githubusercontent.com/zq-xu/zq-stack/main/install.sh | sh
```

The script detects OS and architecture, verifies `checksums.txt`, and installs the latest release to `/usr/local/bin` (falling back to `sudo` if not writable). Pin a version or directory: `curl -fsSL ... | VERSION=v0.1.0 BINDIR=$HOME/.local/bin sh`. You can also download the `tar.gz` manually from the Releases page.

Releasing: pushing a `v*` tag triggers the [release workflow](.github/workflows/release.yml) (lint, tests, cross-compile, create the Release). Tags containing `-` (e.g. `v1.0.0-rc.1`) are marked as pre-releases.

### Build from source

```bash
git clone git@github.com:zq-xu/zq-stack.git
cd zq-stack
make install                 # build and install to /usr/local/bin
zqstack version
zqstack doctor               # environment check; non-zero exit if a required item fails
```

`make build` only produces `bin/zqstack`. Choose another install directory with `BINDIR`:

```bash
make install BINDIR=$HOME/.local/bin
```

| Symptom | Cause | Fix |
| --- | --- | --- |
| `Permission denied` | `/usr/local/bin` is not writable | `sudo make install`, or point `BINDIR` at a writable directory |
| `zqstack: command not found` | Install directory is not on `PATH` | Add it to `PATH` and open a new shell |

## Quick start

### Initialize

```bash
zqstack init              # create the data root and ~/.zq-stack/manifest.yaml (an existing file is kept)
```

The generated template declares every service; trim it as needed, or write a minimal `manifest.yaml` of your own. Manifest lookup order:

| Priority | Source |
| --- | --- |
| 1 | Explicit `-f` path (must exist) |
| 2 | `./manifest.yaml` |
| 3 | `~/.zq-stack/manifest.yaml` |
| 4 | Built-in defaults |

A single service (e.g. `zqstack redis install`) runs fine on the built-in defaults; `stack install` needs at least one declared service.

### One command for everything

Declare the services you want in the manifest, then install them all at once:

```yaml
# manifest.yaml — declaring is installing
redis: {}
kafka: {}
k8s:
  grafana: {}
  prometheus: {}
```

```bash
zqstack stack install     # redis, kafka, the kind cluster (implied by the components), traefik (dependency), prometheus, grafana
zqstack stack get         # status, frontend/backend endpoints and initial logins of everything installed
```

Rules:

- Only services the manifest **names** are installed (`gitea` / `registry` / `redis` / `kafka` / `rustfs` / `kindCluster` / `k8s.<component>`). An empty value such as `redis: {}` counts as a declaration; anything not named is left alone.
- Declaring any `k8s` component implies the local kind cluster. With `--kubeconfig` / `--context` the target is an external cluster and no kind cluster is created.
- Installed services are skipped, so the command is safe to re-run. One failing service does not stop the rest; failures are summarized and the exit code is non-zero. If kind itself fails, the in-cluster components are skipped.
- A manifest that declares nothing is an error, so an empty run never passes silently.

### One service at a time

The flow below deploys one docker service, the local cluster, and one in-cluster component, with a check after each step.

```bash
# 1. A single docker service
zqstack gitea install
zqstack gitea get            # status, endpoints, initial admin login (password masked)

# 2. The local kind cluster
zqstack kind install
export KUBECONFIG=~/.zq-stack/kind/kubeconfig

# 3. An in-cluster component (the gateway is installed first as a dependency)
zqstack k8s grafana install
zqstack k8s grafana get --show-password

# 4. All recorded installs with live status
zqstack stack get
```

Verification:

- In `zqstack stack get`, docker resources show `running` and helm releases show `deployed`.
- `http://grafana.localhost:8088` opens and accepts the login.
- Registry and kind can be installed in either order; the nodes are wired to the registry either way.

Cleanup:

```bash
zqstack k8s grafana uninstall
zqstack kind uninstall
zqstack gitea uninstall          # keeps data
zqstack gitea uninstall --purge  # also deletes the data directory
```

## Command reference

```text
zqstack <resource> <verb> [flags]        # gitea | registry | redis | kafka | rustfs | kind
zqstack k8s <component> <verb> [flags]   # traefik | radar | prometheus | grafana | argocd | kargo | keda
zqstack stack install                    # install everything the manifest declares
zqstack stack get [--show-password]      # status and endpoints of everything installed
zqstack stack update                     # converge everything installed to the manifest (keep data)
zqstack stack uninstall [--purge]        # remove everything installed (data kept by default)
zqstack stack start                      # start installed containers and kind nodes (data and state untouched)
zqstack stack stop                       # stop installed containers and kind nodes (nothing is removed)
zqstack init                             # create the data root and a default manifest.yaml (never overwrites)
zqstack doctor | version
```

### Verbs

| Verb | Behavior | Boundary |
| --- | --- | --- |
| `install` | Deploy and record the install | Idempotent: a healthy target is skipped or converged in place; non-running leftovers and stuck releases are repaired; manifest changes still need `update` |
| `get` | Print live status, endpoints, initial credentials | Read-only |
| `update` | Converge to the manifest, keeping data | Docker services pull new images first, then recreate; see below for kind |
| `uninstall` | Remove runtime objects and the install record | Keeps data by default; `--purge` deletes it |

`get` masks passwords by default; add `--show-password` to print them (gitea, grafana, argocd, kargo).

`stack start` / `stop` are local-stack only: `--kubeconfig` / `--context` (an external cluster) is refused, and no new configuration is applied (they only start or stop existing containers and nodes; config changes go through `update`).

### get output

`zqstack stack get` (whole stack) and each service's own `get` print the same layout: a status line, then the endpoints (`frontend` is for browsers, `backend` for programs) and details:

```text
gitea: running
  frontend:  web       http://localhost:3000
  backend:   api       http://localhost:3000/api/v1
  backend:   ssh       git@localhost:2222
  backend:   network   http://zqstack-gitea:3000 (zqstack network)
  data:      ~/.zq-stack/gitea
  login:     admin / ******** (use --show-password)

grafana: deployed
  namespace: grafana
  revision:  1
  frontend:  ui        http://grafana.localhost:8088
  backend:   cluster   grafana.grafana.svc.cluster.local:80
  login:     admin / ********
```

The whole-stack `get` lists installed services only. A service the manifest declares but that is not installed shows `not installed (declared in manifest)`; one that is neither declared nor installed is omitted.

### kind update policy

| Change | Handling | Needs `--yes` |
| --- | --- | --- |
| No immutable field changed | Converge in place: refresh kubeconfig, registry wiring and node labels; no workload restarts | No |
| `clusterName`, `nodeImage`, node role/image/port mappings | Delete and recreate the cluster; in-cluster resources are lost and helm install records are cleared | Yes |

After a recreate, the old directories under `~/.zq-stack/kind/pv-data/` stay on disk but are not reattached: the provisioner names directories by PV identity, and the new cluster creates new PVs. Back up anything you need first.

### Helper commands

| Command | Description |
| --- | --- |
| `zqstack init` | Creates the data root (default `~/.zq-stack`) and seeds it with the built-in example `manifest.yaml`; an existing manifest is never overwritten. It needs no loaded manifest, so it works on a fresh machine |
| `zqstack doctor` | Read-only check of the docker daemon, kind and kubectl binaries, data-root writability, and whether the host ports the manifest would publish are free. A port taken by another process is reported with the nearest free port as a suggestion; one held by a running zqstack container is expected. Exits 1 if docker, kind, the data root or a port check fails, so it works as a script preflight |
| `zqstack version` | Version and commit; same as `--version` |

### Global flags

| Flag | Description |
| --- | --- |
| `-f, --manifest` | Manifest path. When omitted: `./manifest.yaml`, then `<dataRoot>/manifest.yaml`, then built-in defaults. An explicit path must exist |
| `--data-root` | Data root, default `~/.zq-stack` |
| `--kubeconfig` | kubeconfig of the target cluster; setting it marks the cluster as external |
| `--context` | kube context, default `kind-<clusterName>` |
| `--dry-run` | Print the planned actions only |

## Configuration

`manifest.yaml` has three sections:

| Section | Content |
| --- | --- |
| `gitea` / `registry` / `redis` / `kafka` / `rustfs` | Docker services: image, host ports, `containerName`, `dataDir` |
| `kindCluster` | Cluster name, node image, `nodes` (one entry per node container; decides single vs. multi-node) |
| `k8s.<component>` | Helm components: `namespace`, `values` (passed through to the chart) |

A section being present is what declares it: that is the install list for `zqstack stack install`.

```yaml
apiVersion: zqstack.dev/v1alpha1
kind: Manifest
dataRoot: ~/.zq-stack
gitea:
  webPort: 3000
kindCluster:
  nodes:
    - role: control-plane
    - role: worker          # multi-node topology
k8s:
  grafana:
    values:
      persistence:
        size: 5Gi
```

Validation at load time (violations are errors):

- Unknown fields and legacy key names are rejected, so typos are never silently ignored.
- Component names under `k8s` must be known components.
- Host ports must be in range, and no two bindings may share the same address, port and protocol.
- Container names must be unique; at least one `control-plane` node is required.

When the control-plane node has no `extraPortMappings`, the gateway ports are mapped by default: `127.0.0.1:8088→30080` (http) and `8443→30443` (https), on the IPv4 loopback only (Colima/Lima open one SSH tunnel per address family for a dual-stack port and the two race, which makes the gateway return empty replies). Set `extraPortMappings: []` to disable them. A custom list replaces the defaults entirely, so keep the gateway mappings if you still want them.

### Resource limits

Defaults are the smallest amounts that run stably; throughput is not a goal:

| Service | Memory | CPU | Note |
| --- | --- | --- | --- |
| gitea | 256m | 0.5 | |
| registry / registry UI | 128m / 32m | 0.25 / 0.1 | |
| redis | 128m | 0.25 | |
| kafka | 640m | 1 | JVM heap is set to half the memory cap (at least 128m) |
| in-cluster components | requests/limits on every workload | | argocd ships with dex and notifications disabled; prometheus ships with alertmanager (and its 2Gi PVC) and pushgateway disabled, re-enable them through `values` when needed |

Docker services are tuned through `resources`; `"0"` means unlimited. The memory cap is also the memory+swap cap:

```yaml
gitea:
  resources:
    memory: 1g
    cpus: "2"
registry:
  uiResources:          # the registry UI container has its own block
    memory: 64m
```

In-cluster defaults live in the built-in values. Keys set under `k8s.<component>.values` win, using the chart's own `resources` keys:

```yaml
k8s:
  grafana:
    values:
      resources:
        limits: {cpu: 500m, memory: 512Mi}
```

The full field list with defaults is in [assets/manifest.yaml](assets/manifest.yaml); every option is documented there in comments.

## Endpoints

### Docker services

| Service | Host | Inside the docker network |
| --- | --- | --- |
| gitea web | `http://localhost:3000` | `gitea:3000` |
| gitea ssh | `git@localhost:2222` | `gitea:22` |
| registry API | `localhost:5001` | `registry:5000` |
| registry UI | `http://localhost:8080` | `registry-ui:80` |
| redis | `localhost:6379` | `redis:6379` |
| kafka | `localhost:9092` | `zqstack-kafka:9092` (container name, also the advertised address) |

All services join the docker network `zqstack`; container names and aliases both resolve as DNS names.

### Registry and kind

The same image reference works from the host and from inside the cluster:

```bash
docker tag myapp:1 localhost:5001/myapp:1
docker push localhost:5001/myapp:1
# Pods in the cluster use  image: localhost:5001/myapp:1
```

kind nodes join the `zqstack` network, and containerd redirects `localhost:5001` to the registry container. zqstack also publishes the `kube-public/local-registry-hosting` ConfigMap (KEP-1755) so tools such as Tilt and Skaffold can discover the registry; it is removed when the registry is uninstalled.

### In-cluster ingress

On local kind, UI components register traefik routes automatically, with URLs of the form `http(s)://<name>.localhost:<gateway port>`. Browsers and curl resolve `*.localhost` to loopback, so no hosts-file edits are needed.

Your own applications only need a standard Ingress:

```yaml
spec:
  ingressClassName: traefik
  rules:
    - host: myapp.localhost      # reachable at http://myapp.localhost:8088
```

With `--kubeconfig` or `--context` pointing at an external cluster, no gateway routes are injected and `get` prints `kubectl port-forward` commands instead.

## Credentials and security

| Target | Credential source | Location |
| --- | --- | --- |
| gitea | Admin login and `SECRET_KEY` generated on first install | `<dataDir>/admin-credentials.json` (mode 0600) |
| grafana / argocd | Secrets initialized by the chart | In-cluster Secret, read by `get` |
| kargo | Admin password and token signing key generated on first install | `<dataRoot>/kargo/` (mode 0600); override by setting both `passwordHash` and `tokenSigningKey` under `k8s.kargo.values.api.adminAccount` |

- Credentials are for local development only and the ports are loopback-only. Do not sync `~/.zq-stack` to shared storage.
- `uninstall --purge` deletes the credential files; the next install generates new ones.

## Data and uninstall

```text
~/.zq-stack/
├── state/state.json         # install records (atomic writes, file lock)
├── manifest.yaml            # optional: global manifest (can be generated by zqstack init)
├── kind/{kubeconfig,pv-data/}
├── gitea/  registry/  redis/  kafka/
└── kargo/                   # kargo's generated admin credentials
```

| Operation | Docker services | kind | Helm components |
| --- | --- | --- | --- |
| `uninstall` | Remove containers (including anonymous volumes); keep the data directory | Delete the cluster; keep kubeconfig and `pv-data/` | Uninstall the release; keep the namespace and PVCs |
| `uninstall --purge` | Also delete the data directory | Also delete `~/.zq-stack/kind/` | Also delete the namespace (only if no other release remains in it) and component data |

Safeguards:

- `--purge` refuses dangerous targets such as the filesystem root, the home directory, or the current directory, so a misconfigured `dataRoot` or `dataDir` cannot cause damage.
- The PVCs of prometheus and grafana carry `helm.sh/resource-policy=keep`; uninstalling without `--purge` never deletes monitoring data.
- Uninstalling traefik while other helm components are installed prints a note that their routes will stop working.
- kargo's cert-manager prerequisite is removed only by `kargo uninstall --purge`.

## Troubleshooting

| Symptom | Likely cause | Fix |
| --- | --- | --- |
| `doctor` reports `docker: FAIL` | Daemon not running, or socket not discovered | Start the Docker runtime; set `DOCKER_HOST` for non-standard locations |
| Error `both bind ...` | Two ports in the manifest collide | Change one of them |
| Port bind fails | Another process holds the port, e.g. macOS AirPlay on 5000 | Run `zqstack doctor` and apply the suggested port in the manifest (registry already defaults to 5001 to avoid 5000) |
| `kind update` reports immutable fields changed | Cluster name, node image, role or port mappings were modified | Pass `--yes` once recreation is acceptable |
| helm install times out after 5 minutes | Slow image pulls or low resources | Check the network and Docker memory, then rerun `update` (a stuck dependency is repaired) |
| `*.localhost` is unreachable | Gateway not installed, or the 8088/8443 mappings are disabled | `zqstack k8s traefik get` to see the gateway endpoints; check `extraPortMappings` |
| Browser warns about the kargo certificate | The https entry point uses a self-signed certificate | Trust it manually for local use, or use `curl -k` |
| `get` shows `not installed (declared in manifest)` | The container, cluster or release was deleted out of band, or never installed | `install` it again, or run `zqstack stack install` to fill the gaps |

## Limitations

- macOS and Linux only; the kind cluster and the docker services share one Docker daemon.
- Each component is pinned to one chart version; upgrading a chart means replacing the tgz in the repository and rebuilding.
- `zqstack stack update` converges the whole stack but has no `--yes`: when immutable `kindCluster` topology fields change, run `zqstack kind update --yes` separately to confirm the rebuild.
- Whole-stack `uninstall` removes everything installed, not only what the manifest declares. It asks no confirmation, and `--purge` deletes data as well.
- kafka uses a fixed `CLUSTER_ID` and is meant for local single-node use only.

## Development

```bash
make build      # build to bin/zqstack
make install    # build and install (override with BINDIR)
make test       # go test -race ./...
make lint       # go vet and gofmt check
make fmt        # gofmt -w .
make tidy       # go mod tidy
```

| Document | Content |
| --- | --- |
| [docs/en/architecture.md](docs/en/architecture.md) | Layers, core mechanisms, network topology, test strategy, extension points |
| [AGENTS.md](AGENTS.md) | Code layout, structure rules for new commands, key conventions |
| [assets/charts/README.md](assets/charts/README.md) | Embedded chart inventory and upgrade conventions |
| [assets/manifest.yaml](assets/manifest.yaml) | Complete configuration example |

## License

See [LICENSE](LICENSE).
