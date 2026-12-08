# zq-stack Architecture

This document describes zqstack's layering, core mechanisms, and key design decisions. It is written for developers who read or extend the source. For installation and usage see the [README](../../README_EN.md); for code layout rules and conventions see [AGENTS.md](../../AGENTS.md).

## Contents

- [1. Design goals](#1-design-goals)
- [2. Overall architecture](#2-overall-architecture)
- [3. Command model](#3-command-model)
- [4. Core mechanisms](#4-core-mechanisms)
  - [4.1 Configuration pipeline](#41-configuration-pipeline)
  - [4.2 Dependency injection](#42-dependency-injection)
  - [4.3 State management](#43-state-management)
  - [4.4 Data directory](#44-data-directory)
  - [4.5 Deploying docker services](#45-deploying-docker-services)
  - [4.6 Minimal resources and declarations](#46-minimal-resources-and-declarations)
- [5. Network topology](#5-network-topology)
  - [5.1 Shared docker network](#51-shared-docker-network)
  - [5.2 kind and the local registry](#52-kind-and-the-local-registry)
  - [5.3 kafka dual listeners](#53-kafka-dual-listeners)
  - [5.4 Port exposure and readiness probes](#54-port-exposure-and-readiness-probes)
  - [5.5 Unified ingress gateway](#55-unified-ingress-gateway)
- [6. Component deployment](#6-component-deployment)
  - [6.1 Helm components and readiness](#61-helm-components-and-readiness)
  - [6.2 Prerequisite dependencies](#62-prerequisite-dependencies)
  - [6.3 Namespaces and purge safety](#63-namespaces-and-purge-safety)
- [7. Versioning and reproducibility](#7-versioning-and-reproducibility)
- [8. Test strategy](#8-test-strategy)
- [9. Extending zqstack](#9-extending-zqstack)

---

## 1. Design goals

| Goal | How it is met |
| --- | --- |
| Single binary, works offline | Helm charts are embedded with `go:embed`; installing a component never contacts a remote chart repository |
| Reproducible | Every docker image and chart is pinned; no floating tags in the build |
| Local-only exposure | Every host port binds to loopback; nothing reaches the LAN |
| Survives restarts | Containers use `restartPolicy=unless-stopped`; `uninstall` keeps data by default |
| Testable core flows | Each service receives narrow interfaces through its `Deps`, so the main flows run without real daemons |
| Traceable state | Every install is recorded in `state.json`; `zqstack stack get` reports live state |

## 2. Overall architecture

Four layers with strictly one-way dependencies, enforced by the AST checks in `internal/standards_test.go`: entry and assembly → command declarations → domain services → driver base.

```text
┌────────────────────────────────────────────────────────────────┐
│  Entry and assembly  cmd/zqstack/main.go · cmd/zqstack/app/     │
│  app is the only assembly root: builds drivers and services,    │
│  injects cross-service callbacks, hands stack the ordered Units │
└──────────────────────────────┬─────────────────────────────────┘
                               ▼
┌────────────────────────────────────────────────────────────────┐
│  Command declarations  cmd/zqstack/cmd/ (10 flat files, 1:1    │
│  with the top-level subcommands)                                │
│  init stack gitea registry redis kafka kind k8s doctor version  │
│  Command assembly only, no business logic                       │
└──────────────────────────────┬─────────────────────────────────┘
                               ▼
┌────────────────────────────────────────────────────────────────┐
│  Command base and domain services  internal/                    │
│  cmdkit/   global flags · manifest loading · NewLifecycleCommand│
│  service/  container · gitea · registry · redis · kafka ·       │
│            cluster · component · doctor · stack                 │
│            container is the shared base of docker services;     │
│            sibling packages never import each other             │
└──────────────────────────────┬─────────────────────────────────┘
                               ▼
┌────────────────────────────────────────────────────────────────┐
│  Driver base  internal/driver/                                 │
│  docker · helm · kind · kube · persist · probe · state · target │
│  Static and format: internal/{manifest,catalog,output},         │
│  assets, manifests                                              │
└────────────────────────────────────────────────────────────────┘
```

| Layer | Responsibility | Does not |
| --- | --- | --- |
| Entry and assembly | Build drivers and services, bind services to the command factories | Hold business logic |
| Command declarations | Declare the cobra command tree, 1:1 with the top-level subcommands | Hold helpers or business logic |
| Domain services | Orchestrate `Install` / `Update` / `Get` / `Uninstall` of each resource | Import cobra or cmdkit |
| Driver base | Hide Docker, kind, Helm, Kubernetes and state differences | Know about the command tree; only `runtime/kind` may import `runtime/docker` |

A service depends only on narrow interfaces it defines itself (`Docker`, `StateStore`, `Helm`, ...), and `app.Drivers` binds the real drivers. In tests the whole driver set is replaced by the fakes in `internal/testkit` (see [4.2](#42-dependency-injection)). `internal/testkit` is imported by `_test.go` files only, so test support never leaks into production packages.

## 3. Command model

```text
zqstack <resource> <verb> [--flags]
zqstack k8s <component> <verb> [--flags]
```

| Category | Values |
| --- | --- |
| resource | `gitea` · `registry` · `redis` · `kafka` · `kind` |
| component | `traefik` · `radar` · `prometheus` · `grafana` · `argocd` · `kargo` · `keda` |
| top-level | `init` · `stack` · `doctor` · `version` |

Every resource has four verbs with the same semantics:

| Verb | Semantics | Notes |
| --- | --- | --- |
| `install` | Deploy and record state | Idempotent: a healthy target is skipped or converged in place; non-running leftovers and stuck releases are repaired; manifest changes still need `update` |
| `get` | Read live status and endpoints | Read-only; passwords are masked unless `--show-password` is given |
| `update` | Converge to the manifest, keeping data | Docker services pull images first, then recreate; kind converges in tiers (below) |
| `uninstall` | Remove runtime objects | Keeps data by default; `--purge` deletes it |

`update` for kind is tiered by change type:

| Change | Handling |
| --- | --- |
| Immutable topology unchanged (clusterName, nodeImage, node role/image/port mappings) | Converge in place: refresh kubeconfig, registry wiring and node labels; no workload restarts, no confirmation |
| Immutable topology changed | Requires `--yes`: delete and recreate the cluster and clear its helm records; old `pv-data/` directories stay on disk but are not reattached |

The boundaries of `uninstall --purge` are in [6.3](#63-namespaces-and-purge-safety).

The four verbs are bound to a service's `Lifecycle` methods through `cmdkit.NewLifecycleCommand`:

```text
cobra RunE ──► Prepare ──► LoadManifest (path resolution + flag overrides + defaults + validation)
                      └──► service.Install/Update/Get/Uninstall(ctx, manifest, ...)
```

`NewLifecycleCommand` attaches `--show-password`, `--purge` and `--yes` where needed; the `app` factories build the service per run, bound to that run's flags and output.

### Whole-stack commands

`zqstack stack install`, `zqstack stack get`, `zqstack stack update` and `zqstack stack uninstall` belong to no single resource; `service/stack` orchestrates them. `zqstack stack start` / `stop` are local-stack only: an external cluster (`--kubeconfig` / `--context`) is refused outright; `start` runs in catalog order and `stop` in reverse over installed containers and kind nodes, removing nothing and applying no new configuration (config changes go through `update`). Every resource implements `stack.Unit` (`Name`, `InCluster`, `Installed`, `Ready`, `Install`, `Update`, `Uninstall`, `Get`), and `app` assembles them in dependency order: registry, gitea, redis, kafka, kind, followed by the helm components from `catalog.All()` (traefik first): traefik, prometheus, grafana, radar, argocd, kargo, keda. `Installed` means present in any state (a failed helm release, a stopped container, a state record whose container was removed by hand) and drives `get` and `uninstall`; `Ready` means healthy (release `deployed`, containers `running`) and drives `install`'s skip decision. Against an external cluster (`--kubeconfig` / `--context`) all four commands only see in-cluster components: the local kind cluster, docker services, the docker network and the data root are never touched.

| Command | Behavior |
| --- | --- |
| `install` | Takes the declared services (kind is implied by declared components, but not for an external cluster). For each: skip if ready, otherwise call its `Install` (which repairs a failed or pending release, or recreates stopped containers). One failure does not stop the run; a kind failure skips the in-cluster components. An overview is printed at the end and failures are folded into one error. Nothing declared is an error |
| `get` | For each service: installed → its `Get`; declared but missing → `not installed (declared in manifest)`; neither → nothing. When the local kind cluster does not exist, in-cluster components count as not installed instead of dialing an unreachable API |
| `update` | Calls `Update` service-by-service in catalog order and converges installed services to the latest manifest; data is kept by default, failures are aggregated at the end without stopping the run |
| `uninstall [--purge]` | Removes every installed service in the **reverse** of the catalog order (in-cluster components → kind → docker services), so dependents go before their dependencies. It mirrors `get` rather than `install`: whatever is installed goes, declared or not. One failure does not stop the run and failures fold into one error; `--purge` is passed to every service and there is no confirmation prompt. When the target is the local kind cluster that is about to be deleted, in-cluster components are not helm-uninstalled one by one (deleting the cluster takes them); with `--purge` their component data directories (e.g. kargo's login) are removed once the cluster delete actually succeeded (not on `--dry-run`). After a fully successful run it tidies up: the shared `zqstack` docker network is deleted when no container is attached (only if it carries the `managed-by=zqstack` label); `--purge` additionally deletes `state/state.json` once no install record is left, and the data root too if that leaves it empty (kept when other files such as `manifest.yaml` live there). A failed or `--dry-run` run does not tidy |
| `start` / `stop` | Local stack only (an external cluster is refused): `start` runs in catalog order and `stop` in reverse over installed docker services and kind nodes; nothing is removed and no new configuration is applied |

`Unit.Install` / `Unit.Uninstall` are the same implementations as the single-resource `install` / `uninstall`, so the whole-stack and per-service commands behave alike. `get` output shares one layout through `output.PrintEndpoints` / `PrintField`: `frontend` (browser) and `backend` (programs, including the in-network `<container>:<port>` or the in-cluster Service DNS).

`init` bypasses `LoadManifest`, so it works on a fresh machine with no manifest. Through `Init` in `service/stack` it writes the embedded `manifests.Default` to `<dataRoot>/manifest.yaml` and never overwrites an existing file.

`doctor` is a read-only environment check: it pings the docker daemon (building a client proves nothing), looks up `kind` and `kubectl` on `PATH`, verifies the data root is writable, and checks that the host ports the manifest would publish are free. The scope is the services the manifest declares plus those recorded as installed in `state.json` (the whole default environment when the manifest declares none); a service that is neither declared nor installed has its default ports out of scope, while one installed by hand with a single-resource command is still checked. A failure of docker, kind, the data root or a port check returns an error; a missing kubectl is only reported.

Port check policy:

| Situation | Handling |
| --- | --- |
| Port is free | Pass |
| Port is busy and the matching zqstack container (the service container, or a kind node carrying the gateway mapping) is running **and actually publishes that port** | Treated as installed; pass |
| Port is busy and held by another process (including a same-named container that is running but publishes an old port, e.g. after a manifest port change) | Fail with a suggestion: the first free port above the conflicting one, skipping ports the manifest already declares and ports already suggested in this run |

Doctor only suggests; it neither rewrites the manifest nor silently changes ports at install time. A port ends up in the containerd registry redirect, gitea clone URLs, gateway URLs and more, so `manifest.yaml` has to remain the single source of truth.

Occupancy detection takes two steps (`runtime/probe.Occupied`): try to bind, where `EADDRINUSE` or `EACCES` means occupied; if the bind succeeds, try to connect. The second step covers a macOS quirk: a process listening on `0.0.0.0` with `SO_REUSEADDR` does not stop a bind to `127.0.0.1` on the same port. Any other bind failure (say, no IPv6 loopback on the host) says nothing about the port and counts as free.

## 4. Core mechanisms

### 4.1 Configuration pipeline

`manifest.yaml` is the single configuration source, loaded through a one-way pipeline:

```text
manifest.Load(path)        Resolve the path, read YAML with strict parsing (KnownFields):
        │                  unknown fields and legacy key names are errors.
        │                  No -f: ./manifest.yaml → <dataRoot>/manifest.yaml → built-in defaults
        │                  An explicit -f path that does not exist is an error
        ▼
flag overrides             Global flags (--data-root, ...) win over the manifest
        ▼
ApplyDefaults()            Fill every default (images, ports, container names,
                           namespaces, cluster topology)
        ▼
ExpandPaths()              Expand ~ (dataRoot and each dataDir)
        ▼
Validate()                 apiVersion/kind, port ranges, address:port/protocol collisions,
                           unique container names, known k8s components, node roles and
                           control-plane count, port-mapping fields
```

Defaults live in `internal/spec/manifest/defaults.go`, including pinned images and default component namespaces; changing a default touches that one file.

### 4.2 Dependency injection

Each service defines minimal narrow interfaces in its own package and receives them explicitly through `Deps`, never an aggregate god object:

```go
// internal/service/container
type Deps struct {
    Docker func() (Docker, error)                       // open a docker client
    State  func(dataRoot string) (StateStore, error)    // open the install records
    Out    io.Writer                                    // all user-facing output
    DryRun bool
}
```

`app.Drivers` holds the real drivers (`Docker` / `Kind` / `Helm` / `Kube` / `State` / `LookPath` / `PortInUse`). The `app` assembly builds the services per run from the run's `cmdkit.Env` (flag snapshot and output) and adapts the drivers to each service's narrow interfaces; services are never shared across runs.

| Scenario | Driver source |
| --- | --- |
| Production | `app.NewRootCommand()` uses `RealDrivers()`, bound to the real Docker / kind / Helm / kube / state |
| Tests | `app.NewRootCommandWith(drv)` injects the fake drivers from `internal/testkit` |

What this buys:

1. The orchestration of install / update / uninstall — including rollback, purge branches and dry-run — is testable without any daemon.
2. No package-level flag variables: `cmdkit.OptionsFrom(cmd)` reads the parsed values on each run and passes them to the service through `Env`. All user-facing output goes through `Deps.Out`.
3. Cross-service coordination is injected by `app` as callbacks (for example the registry's `cluster.WireRegistry`), so sibling service packages never import each other.

### 4.3 State management

`~/.zq-stack/state/state.json` records what zqstack has installed:

```json
{
  "gitea": {
    "name": "gitea",
    "kind": "docker",
    "installedAt": "2026-11-27T22:59:00+08:00",
    "dataDir": "/Users/you/.zq-stack/gitea",
    "meta": { "containerID": "id-zqstack-gitea", "containerName": "zqstack-gitea" }
  },
  "radar@kind-zqstack": {
    "name": "radar@kind-zqstack",
    "kind": "helm",
    "installedAt": "2026-11-27T23:10:00+08:00",
    "namespace": "radar",
    "meta": { "chart": "radar-1.21.5.tgz", "context": "kind-zqstack", "kubeconfig": "/Users/you/.zq-stack/kind/kubeconfig" }
  }
}
```

| Convention | Description |
| --- | --- |
| `kind` field | `docker` / `kind` / `helm`, one per resource class |
| helm record key | `<component>@<kube context>`; the same component on different clusters never collides |
| `meta.kubeconfig` | The kubeconfig in effect at install time; it shows which cluster an external-cluster component landed on |
| kind record `meta` | Carries `topology` (the immutable-topology fingerprint) and `labelKeys` (node label keys managed by the manifest); `kind update` uses them to choose between in-place convergence and recreation |
| Auto-installed dependencies | Also recorded (e.g. cert-manager), so later installs see them as already installed instead of colliding on the release name |
| When written | After a successful `install` / `update`; removed after `uninstall` |
| Cascading cleanup | When a kind cluster is destroyed (`uninstall` or recreate), the helm records under that cluster's context are cleared; records for external clusters are untouched |

Concurrency and crash safety:

- **Atomic writes**: write a temp file in the same directory, then `rename`; a crash never leaves half a JSON document.
- **File lock**: writers hold `flock` on `state.json.lock`, so concurrent zqstack processes cannot interleave read-modify-write cycles and drop each other's records. Readers take no lock. `flock` is a Unix interface, which is why Windows is unsupported.

Whether something is installed is decided by live state, never by the record: `zqstack stack get` and `zqstack stack install` query containers, clusters and helm releases directly, so a resource deleted out of band shows up in `get` as declared-but-not-installed and `install` reinstalls it. Records only serve `update` / `uninstall` convergence (old container names, topology fingerprint, data directory).

Exception: while the local kind cluster is stopped its API is unreachable, so in-cluster components fall back to `state.json` (matched by the `<component>@<kube context>` record) to decide whether they are installed; `get` shows `stopped`, `uninstall` does not miss component data, and `update` does not fail on the unreachable API.

### 4.4 Data directory

```text
~/.zq-stack/                    ← override with --data-root / manifest dataRoot
├── state/
│   ├── state.json              # install records
│   └── state.json.lock         # write lock
├── kind/
│   ├── kubeconfig              # dedicated kubeconfig (keeps ~/.kube/config clean)
│   └── pv-data/                # PV data of the built-in StorageClass
├── gitea/  registry/  redis/  kafka/   # data directory of each docker service
└── kargo/                      # kargo's generated admin credentials (0600)
```

Data directories are decoupled from container lifecycle: `uninstall` keeps them by default, so reinstalling a docker service picks up the previous directory; only `--purge` deletes.

Deletion goes through `persist.Purge`, which refuses dangerous targets — the filesystem root, the home directory, the current directory — so a misconfigured `dataRoot` or `dataDir` cannot make `--purge` destroy unrelated data.

The kind `pv-data/` directory is also kept by default, but after a cluster recreate the provisioner names directories by the new PV identities, so old directories are not reattached. Back them up first if the data matters.

### 4.5 Deploying docker services

The install / update / uninstall of gitea, registry, redis and kafka share the executors in `internal/service/container`; a service package only supplies a `container.Spec` (container specs, data directory, `After` / `AfterUninstall` hooks, and so on).

Install steps:

```text
dry-run? ─► create docker client ─► build container specs ─► inspect same-named containers
   ─► all running: print "already running" and return (idempotent)
   ─► pull images (skipped when present locally)
   ─► removeLeftovers (remove non-running leftovers, reverse start order)
   ─► provision:
        EnsureNetwork (zqstack)
        MkdirAll (data directory)
        runContainers (start in order; roll back the started ones if any fails)
        wait for ports to become ready (see 5.4)
        record state ─► run the Spec.After hook ─► print summary
```

A failing `After` hook rolls back: the containers just started are removed in reverse order, the state record is deleted, and the returned error says so. Otherwise the next `install` would return early as already running and `get` would advertise a login that does not work. `After` runs after the record because the registry's kind wiring reads that record. Gitea's admin bootstrap runs as the `git` user (gitea refuses to run `gitea admin` as root). `uninstall` takes container names from `Spec.Names` instead of building specs, so tearing down a never-installed gitea does not generate a credentials file.

`update` pulls the new images first, then removes the old containers in reverse order (including stale names recorded in state), then runs the same `provision`. A failed pull leaves the old containers running, and the recreate does not pull a second time.

The docker client resolves the daemon address the standard way. When neither `DOCKER_HOST` nor `/var/run/docker.sock` exists, it tries the active docker CLI context, then the well-known sockets of Docker Desktop, Colima, OrbStack and Rancher Desktop.

### 4.6 Minimal resources and declarations

**Declarations**: loading also records which sections the manifest file itself names (`Manifest.Declared`). `ApplyDefaults` fills every section, and the filled structs cannot tell intent apart, so the declaration set is read from the raw document right after decoding. An empty value (`redis: {}`) still declares; declaring `kindCluster` or any `k8s` component implies the local kind cluster.

**Docker caps**: `resources` on `gitea` / `redis` / `kafka` and `resources` plus `uiResources` on `registry` default to the minimal values in `internal/spec/manifest/resources.go`. They are validated at load time (parseable, at least docker's 6m floor) and travel through `ContainerSpec.MemoryBytes` / `NanoCPUs` into `HostConfig.Resources`. The memory cap also sets `MemorySwap`, so a container cannot spill into swap past its limit; `"0"` means unlimited. The kafka JVM heap is derived from the memory cap (half, at least 128m); a fixed heap could exceed the container limit and get OOM-killed.

**In-cluster caps**: each `catalog.Spec` may carry `MinimalValues`: requests/limits for every workload of that chart, plus switching off optional parts such as argocd's dex and notifications and prometheus' alertmanager and pushgateway. Values merge in a fixed order, user `values` > component extension (e.g. kargo credentials) > `BaseValues` > `IngressValues` (gateway routes, local kind only) > `MinimalValues`, merged by `component.MergeValues`; on a key clash the earlier source wins. Each component's `render_test.go` renders the chart offline and asserts that every container (init containers included) has cpu and memory limits, so a chart upgrade that adds a workload fails the test.

## 5. Network topology

### 5.1 Shared docker network

All local service containers join a bridge network named `zqstack` (created on demand). Container names and aliases both resolve as DNS names:

| Container | Address inside the network |
| --- | --- |
| zqstack-gitea | `gitea:3000`, `gitea:22` |
| zqstack-registry | `registry:5000` |
| zqstack-registry-ui | `registry-ui:80` |
| zqstack-redis | `redis:6379` |
| zqstack-kafka | `zqstack-kafka:9092` (the alias `kafka` also resolves) |

### 5.2 kind and the local registry

A kind cluster only joins kind's own network by default, which leaves two gaps: nodes cannot reach zqstack services, and Pods cannot pull from the local registry. zqstack closes both automatically:

```text
Host
  │  docker push localhost:5001/img
  ▼
zqstack-registry (:5000)  ◄──────────────────────────────┐
  ▲                                                      │
  │ ① kind nodes: docker network connect zqstack         │
  │                                                      │
zqstack-control-plane / zqstack-worker                   │
  │                                                      │
  │ ② containerd mirror redirect                         │
  │    /etc/containerd/certs.d/localhost:5001/hosts.toml │
  │    [host."http://zqstack-registry:5000"]             │
  ▼                                                      │
In-cluster Pod: image: localhost:5001/img ───────────────┘
```

1. **kind config**: `containerdConfigPatches` enables the `/etc/containerd/certs.d` config directory.
2. **Node wiring**: `cluster.Service.WireRegistry` connects every node to the `zqstack` network and writes `hosts.toml` through `docker exec`. It runs on `kind install` / `kind update` and on `registry install` / `update` / `uninstall` (via the `container.Spec.After` and `AfterUninstall` hooks, with the callback injected by `app`), so the install order of registry and kind does not matter, and nodes refresh automatically when the registry configuration changes.
3. **Tool discovery (KEP-1755)**: `WireRegistry` publishes the `local-registry-hosting` ConfigMap in `kube-public` (`host` / `hostFromClusterNetwork` / `hostFromContainerRuntime` / `help`) for tools such as Tilt and Skaffold; uninstalling the registry removes it.
4. **Naming convention**: both the host and the cluster use `localhost:5001/<image>` — the host through the published port, the cluster through the containerd redirect.

`kind install` waits for every node to become Ready (up to 3 minutes) before returning: kind's own `--wait` only covers the control plane, so worker and CNI readiness is checked separately.

### 5.3 kafka dual listeners

With a single listener, host clients stall at the metadata step: the advertised address is a container DNS name the host cannot resolve. zqstack uses two PLAINTEXT listeners, one per audience:

```text
Host clients ── localhost:9092 ──► EXTERNAL listener (container :9094)
                                      │  advertises localhost:9092
Containers / Pods ─ zqstack-kafka:9092 ─► PLAINTEXT listener (container :9092)
                                      │  advertises zqstack-kafka:9092
                            CONTROLLER (container :9093, KRaft internal)
```

The published host port maps to the EXTERNAL listener, and `KAFKA_ADVERTISED_LISTENERS` advertises an address reachable from each side, so the metadata a client receives always resolves. The cluster uses a fixed `CLUSTER_ID` and is intended for local single-node use only.

### 5.4 Port exposure and readiness probes

| Item | Implementation |
| --- | --- |
| Bind address | Every published port, kind port mappings included, binds `127.0.0.1` only (a dual-stack binding makes Colima/Lima's per-family SSH tunnels race); nothing is reachable from the LAN |
| Restart policy | `unless-stopped`: containers return after a docker or host restart; one stopped manually with `docker stop` stays stopped |
| Readiness probe | After start, each published port is polled with its declared probe (HTTP or TCP), for at most 60 seconds; when install / update returns, the ports accept connections |
| TCP probe false positives | Docker Desktop's host port proxy accepts connections before the service listens, then drops them; the probe holds an established connection briefly and treats an immediate peer close as not ready |

For the endpoint list see the [README](../../README_EN.md#endpoints).

### 5.5 Unified ingress gateway

The local kind cluster uses traefik as a shared ingress gateway (chart pinned at `traefik-43.0.0.tgz`). Built-in components and your own applications are reached directly through it, with no port-forward:

| Stage | Implementation |
| --- | --- |
| Port chain | The traefik Service uses fixed NodePorts `30080` / `30443`. When the control-plane node has no `extraPortMappings`, `127.0.0.1:8088→30080` and `8443→30443` are mapped by default (`[]` disables them; a custom list replaces the defaults entirely) |
| IngressClass | `traefik`, set as the default IngressClass |
| Component routes | radar / grafana / prometheus / argocd / kargo depend on `catalog.Gateway()` (installed on demand on local kind), and `catalog.Spec.IngressValues` injects each chart's native ingress values; routes are `http(s)://<name>.localhost:<port>` |
| TLS handling | traefik terminates TLS: kargo is served at `https://kargo.localhost:8443` while kargo-api stays plain HTTP upstream (keeping upstream TLS makes traefik verify the self-signed backend certificate and return 500); argocd runs with `server.insecure` and is exposed over plain HTTP |
| `get` output | On local kind it prints the direct URL and initial credentials; on an external cluster it prints `port-forward` commands |
| Your applications | A standard Ingress (`ingressClassName: traefik`) in your chart or YAML is enough; zqstack needs no change |

"Local kind" is decided by `target.IsLocalKind`: no `--kubeconfig` / `--context` was given, or the given values still resolve to zqstack's own cluster (for example an explicit `kind-zqstack`). Anything else is an external cluster: no gateway routes are injected and the gateway dependency is not installed.

Uninstalling traefik lists the other helm components still installed and notes that their routes will stop working.

## 6. Component deployment

### 6.1 Helm components and readiness

`zqstack k8s <component> <verb>` operates releases through the Helm Go SDK, using charts embedded from `assets/charts`:

- **install / update set `Wait=true`** with a 5-minute timeout: success means the workloads are ready, not merely submitted.
- **update matches `helm upgrade --install`**: it falls back to install when the release is missing.
- **install is idempotent**: a missing release is installed; an existing one (`deployed`, or left `pending-*` / `failed` by an interrupted run) is converged through the manager's `Update` path instead of failing, the same semantics as docker services.
- **Quiet waits**: the helm SDK's debug log (one line per unready resource per poll) is dropped; install/upgrade/uninstall waits print one opening line plus an elapsed-time line every 10 seconds, and the full `install` labels progress as `[i/n] ==> installing <name>`.
- **Stuck releases heal themselves**: `pending-install`, `pending-upgrade` and `failed` do not count as installed, so whole-stack `install` does not skip them, and both `install` and `update` repair them first. A release that never worked (interrupted or failed first install) is uninstalled and installed afresh; an interrupted upgrade over a release that did work is rolled back to the last good revision (keeping chart-managed volumes) and then upgraded.
- **uninstall waits for cluster-level resources to disappear** (5-minute timeout) instead of using helm's `Wait=true`: the release manifest is scanned for Namespaces, APIServices and Validating/MutatingWebhookConfigurations without `helm.sh/resource-policy: keep`, and those are polled until gone. Helm's own wait also waits for keep-policy resources (kargo's CRDs, PVCs), which are never deleted, and would always time out. A following namespace delete or reinstall still does not race the chart's own namespaces, webhooks and APIServices.
- **Namespace changes**: after changing `namespace` in the manifest, `update` removes the release from the old namespace before installing.
- **get** prints release status, namespace and revision, plus the endpoint and initial credentials.

### 6.2 Prerequisite dependencies

Some components have hard prerequisites (kargo needs cert-manager's CRDs and webhook; UI components need the traefik gateway). `catalog.Spec` declares them through `Dependencies`:

```go
Dependencies: []catalog.Dependency{{
    ReleaseName: "cert-manager",
    Namespace:   "cert-manager",
    Chart:       "cert-manager-v1.21.3.tgz",
    Values:      map[string]any{"crds": map[string]any{"enabled": true}},
}}
```

Before deploying the main component, install / update checks each dependency:

| Dependency release state | Handling |
| --- | --- |
| Missing | Install it and wait for readiness |
| Present but unhealthy (e.g. `failed` after an image-pull timeout) | Upgrade it back to healthy instead of mistaking it for installed |
| Deployed | Skip |

Every path records the dependency in state (see [4.3](#43-state-management)). A dependency marked `LocalKindOnly` (the gateway) applies on local kind only.

`uninstall --purge` also removes scaffolding dependencies that the installer brought along (kargo's cert-manager); dependencies that are first-class components in their own right (traefik) keep their own lifecycle.

### 6.3 Namespaces and purge safety

| Safeguard | Description |
| --- | --- |
| Dedicated namespace by default | One namespace per component, overridable through `k8s.<name>.namespace` |
| `uninstall` keeps the namespace | Only the release is removed; the namespace and PVCs stay |
| Purge guard | Before deleting a namespace, `--purge` lists the releases still in it and keeps the namespace if any remain |
| PVC retention | The PVCs of prometheus and grafana carry `helm.sh/resource-policy=keep`, so uninstalling without `--purge` never deletes monitoring data |
| Guarded directory deletion | Component data directories are deleted through `persist.Purge`, which refuses dangerous paths (see [4.4](#44-data-directory)) |

What `uninstall --purge` removes per resource:

| Resource | Removed |
| --- | --- |
| docker service | The container, anonymous volumes, and the data directory `~/.zq-stack/<service>/` |
| kind | The cluster and `~/.zq-stack/kind/` (kubeconfig and `pv-data/`) |
| helm component | The release, the component data directory (e.g. kargo credentials), scaffolding dependencies; the namespace only when no other release remains in it |

## 7. Versioning and reproducibility

Everything that affects reproducibility is pinned in two places:

| Carrier | Location | Examples |
| --- | --- | --- |
| docker images | `internal/spec/manifest/defaults.go` | `gitea/gitea:28.4.0`, `apache/kafka:4.4.0`, `redis:8.12.0-alpine` |
| kind node image | `internal/spec/manifest/defaults.go` | `kindest/node:v1.37.0`, independent of the kind CLI version |
| helm charts | `assets/charts/*.tgz` | `radar-1.21.5.tgz`, `kargo-1.12.7.tgz` |

- `TestDefaultImagesArePinned` guards against floating tags (`latest`, `stable`, ...).
- Chart inventory and upgrade conventions: [assets/charts/README.md](../../assets/charts/README.md).
- `make test` runs with `-race`, so concurrency bugs surface in local checks; `make lint` runs `go vet` and a gofmt check.

## 8. Test strategy

The injection seams from [4.2](#42-dependency-injection) make each layer testable:

| Layer | Technique | Focus |
| --- | --- | --- |
| Services | `internal/testkit` fakes (recording Docker / kind / Helm / kube / state calls), injected through `Deps` | Full install / update / uninstall orchestration: rollback, purge branches, dry-run, dependency order, update not pulling images twice |
| cmdkit | Real flag assembly | Manifest pipeline, `NewLifecycleCommand`, DryRun |
| runtime/helm | In-memory storage + fake kube client (the fixture Helm's own tests use) | install / update / uninstall, purge guard, update falling back to install |
| runtime/kind | Injected command runner capturing arguments and the rendered kind config | Argument assembly, registry redirect rendering, topology fingerprint, deleting a missing cluster is not an error |
| runtime/docker | Pure-function and probe tests | Port binding, restartPolicy, spec validation, socket discovery, readiness probes |
| doctor port check | Injected `Deps.PortInUse` and fake docker | Installed-but-undeclared service checked, suggestion for a foreign holder, manifest-declared ports skipped, running zqstack container accepted, stopped container not explaining a busy port, no free port nearby |
| manifest / state / persist / runtime/probe | Plain unit tests | Defaults, validation, atomic writes, file lock, dangerous-path refusal; real listeners for occupancy probing (including a wildcard listener) |

The shape of the command tree (every resource × verb present, `--purge` defined) is covered by the tree tests in `internal/commands_test.go`; pure assembly shells are not tested again. The coverage principle: the main flow must be testable without touching a daemon, while thin SDK wrappers may be tested only for their pure-function parts.

## 9. Extending zqstack

The full rules are in [AGENTS.md](../../AGENTS.md); below is the shortest path.

**Add a docker service** (say `minio`):

1. `internal/spec/manifest/`: add the schema and defaults (pin the image; defaults go in `defaults.go`).
2. `internal/service/minio/`: describe the containers and data directory with a `container.Spec`, build on `container.New(spec, deps)`, and export `New(Deps)` plus `Install` / `Update` / `Get` / `Uninstall`.
3. `cmd/zqstack/cmd/minio.go`: declare the command with `cmdkit.NewLifecycleCommand`; `cmd/zqstack/app` assembles the service and adds it to the ordered `Unit` list of stack.
4. Tests: a spec test plus a fake-driven flow test (see `internal/service/gitea`).

**Add a helm component** (say `loki`):

1. `assets/charts/`: add the pinned tgz and update its README inventory.
2. `internal/spec/manifest/defaults.go`: add the default namespace.
3. `internal/spec/catalog/specs.go`: register a `Spec` (chart, namespace, dependencies, access entry, `MinimalValues`); no cmd code is needed.
4. Make sure `internal/service/component/render_test.go` passes: it renders the chart offline and asserts that every container carries limits.
5. If it has a UI, declare the `catalog.Gateway()` dependency and `IngressValues` in the `Spec`; other prerequisites go in `Dependencies`, and install order is handled for you.

**Add a verb**: every resource exposes `Install` / `Update` / `Get` / `Uninstall`, 1:1 with the CLI subcommands. A new verb first extends `cmdkit.Lifecycle` and `NewLifecycleCommand`; the logic lives in the services and reaches drivers through `Deps`.
