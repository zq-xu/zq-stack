# assets/charts

Vendored helm chart archives (`.tgz`) used by zqstack to deploy the
in-cluster components. Versions are pinned for reproducibility and the
archives are embedded into the binary (`assets.Charts`, go:embed), so
installs need no network access for charts.

Currently pinned:

| Component | Chart archive | Source |
| --- | --- | --- |
| traefik | `traefik-43.0.0.tgz` | [traefik/traefik](https://traefik.github.io/charts) (shared ingress gateway) |
| radar | `radar-1.21.5.tgz` | [skyhook-io/radar](https://github.com/skyhook-io/radar) `deploy/helm/radar` (version stamped from release tag v1.21.5; image tags have no `v` prefix) |
| prometheus | `prometheus-31.0.0.tgz` | prometheus-community/prometheus |
| grafana | `grafana-10.5.15.tgz` | grafana/grafana |
| argocd | `argo-cd-10.20.0.tgz` | argo/argo-cd |
| kargo | `kargo-1.12.7.tgz` | oci://ghcr.io/akuity/kargo-charts/kargo |
| keda | `keda-2.21.1.tgz` | kedacore/keda |
| cert-manager | `cert-manager-v1.21.3.tgz` | [jetstack/cert-manager](https://charts.jetstack.io) (kargo prerequisite, auto-installed with `crds.enabled=true`) |

Conventions:

- One chart archive per component, version in the file name.
- Adding/upgrading a chart = pull the new tgz, remove the old one, and
  update `cfg.Chart` in the component package under
  `cmd/zqstack/cli/k8s/<component>/`.
- Take the latest stable version when adding a chart.
