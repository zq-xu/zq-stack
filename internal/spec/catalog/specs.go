package catalog

// gatewayChart is the pinned traefik chart under assets/charts.
const gatewayChart = "traefik-43.0.0.tgz"

// specs lists the components in install order.
var specs = []Spec{
	{
		Name:      GatewayName,
		Chart:     gatewayChart,
		Namespace: "traefik",
		// The gateway has no UI of its own; get reports the host ports
		// every *.localhost route rides on.
		Access:     Access{GatewayEntry: true},
		BaseValues: GatewayValues(),
	},
	prometheusSpec(),
	grafanaSpec(),
	radarSpec(),
	argocdSpec(),
	kargoSpec(),
	kedaSpec(),
}

// ingressClass is the shared prefix of every chart-native ingress block.
func ingressClass() string { return IngressClassName }

// withEnabled sets the chart's enabled toggle on a values map.
func withEnabled(v map[string]any, enabled bool) map[string]any {
	v["enabled"] = enabled
	return v
}

func prometheusSpec() Spec {
	return Spec{
		Name:         "prometheus",
		Chart:        "prometheus-31.0.0.tgz",
		Namespace:    "prometheus",
		Dependencies: []Dependency{Gateway()},
		Access: Access{
			Ingress:   IngressHost{Host: "prometheus.localhost", Scheme: "http"},
			Service:   "prometheus-server",
			Port:      80,
			LocalPort: 9090,
			URL:       "http://localhost:9090",
			APIPath:   "/api/v1",
		},
		// The server PVC keeps helm.sh/resource-policy=keep so uninstall
		// without --purge leaves the metric history in place.
		BaseValues: map[string]any{
			"server": map[string]any{
				"persistentVolume": map[string]any{
					"annotations": map[string]any{"helm.sh/resource-policy": "keep"},
				},
			},
		},
		IngressValues: map[string]any{
			"server": map[string]any{
				"ingress": map[string]any{
					"enabled":          true,
					"ingressClassName": ingressClass(),
					"hosts":            []any{"prometheus.localhost"},
					"path":             "/",
				},
			},
		},
		MinimalValues: prometheusMinimal(),
	}
}

// prometheusMinimal caps the server and every bundled sidecar chart at a
// footprint a laptop-sized kind cluster carries comfortably, and
// switches off alertmanager (it brings a 2Gi PVC) and pushgateway: a
// local dev setup rarely needs either, and they cost install time and
// containers. The limits stay so a user who re-enables them via
// `values` still gets capped workloads.
func prometheusMinimal() map[string]any {
	small := map[string]any{"resources": ResourceSpec("5m", "16Mi", "50m", "64Mi")}
	reload := func() map[string]any {
		return map[string]any{"resources": ResourceSpec("5m", "8Mi", "50m", "32Mi")}
	}
	return map[string]any{
		"server":          map[string]any{"resources": ResourceSpec("50m", "128Mi", "500m", "512Mi")},
		"configmapReload": map[string]any{"prometheus": reload()},
		"alertmanager": map[string]any{
			"enabled":         false,
			"resources":       ResourceSpec("5m", "16Mi", "50m", "64Mi"),
			"configmapReload": reload(),
		},
		"kube-state-metrics":       map[string]any{"resources": ResourceSpec("10m", "32Mi", "100m", "128Mi")},
		"prometheus-node-exporter": map[string]any{"resources": ResourceSpec("5m", "16Mi", "100m", "64Mi")},
		"prometheus-pushgateway":   withEnabled(small, false),
	}
}

// grafanaDatasourceURL is the in-cluster address of zqstack's prometheus
// server; grafana ships pre-wired to it so dashboards work out of the box.
const grafanaDatasourceURL = "http://prometheus-server.prometheus.svc.cluster.local"

func grafanaSpec() Spec {
	return Spec{
		Name:         "grafana",
		Chart:        "grafana-10.5.15.tgz",
		Namespace:    "grafana",
		Dependencies: []Dependency{Gateway()},
		Access: Access{
			Ingress:   IngressHost{Host: "grafana.localhost", Scheme: "http"},
			Service:   "grafana",
			Port:      80,
			LocalPort: 3000,
			URL:       "http://localhost:3000",
			APIPath:   "/api",
		},
		Login:      &Login{Username: "admin", Secret: "grafana", Key: "admin-password"},
		BaseValues: grafanaBase(),
		IngressValues: map[string]any{
			"ingress": map[string]any{
				"enabled":          true,
				"ingressClassName": ingressClass(),
				"hosts":            []any{"grafana.localhost"},
			},
		},
		MinimalValues: map[string]any{
			"resources":     ResourceSpec("25m", "96Mi", "250m", "256Mi"),
			"initChownData": map[string]any{"resources": ResourceSpec("5m", "16Mi", "50m", "64Mi")},
		},
	}
}

// grafanaBase keeps dashboards and data sources across pod restarts (the
// PVC keeps helm.sh/resource-policy=keep so uninstall without --purge
// leaves the data in place) and pre-provisions the Prometheus data
// source instead of returning an empty /api/datasources.
func grafanaBase() map[string]any {
	return map[string]any{
		"persistence": map[string]any{
			"enabled":     true,
			"annotations": map[string]any{"helm.sh/resource-policy": "keep"},
		},
		"datasources": map[string]any{
			"datasources.yaml": map[string]any{
				"apiVersion": 1,
				"datasources": []any{
					map[string]any{
						"name":      "Prometheus",
						"type":      "prometheus",
						"url":       grafanaDatasourceURL,
						"access":    "proxy",
						"isDefault": true,
					},
				},
			},
		},
	}
}

func radarSpec() Spec {
	return Spec{
		Name:         "radar",
		Chart:        "radar-1.21.5.tgz",
		Namespace:    "radar",
		Dependencies: []Dependency{Gateway()},
		Access: Access{
			Ingress:   IngressHost{Host: "radar.localhost", Scheme: "http"},
			Service:   "radar",
			Port:      9280,
			LocalPort: 9280,
			URL:       "http://localhost:9280",
		},
		IngressValues: map[string]any{
			"ingress": map[string]any{
				"enabled":   true,
				"className": ingressClass(),
				"hosts": []any{map[string]any{
					"host": "radar.localhost",
					"paths": []any{map[string]any{
						"path":     "/",
						"pathType": "Prefix",
					}},
				}},
			},
		},
		MinimalValues: map[string]any{
			"resources": ResourceSpec("50m", "64Mi", "500m", "256Mi"),
		},
	}
}

func argocdSpec() Spec {
	return Spec{
		Name:         "argocd",
		Chart:        "argo-cd-10.20.0.tgz",
		Namespace:    "argocd",
		Dependencies: []Dependency{Gateway()},
		// The chart sets nameOverride: argocd, so the server service is
		// plain "argocd-server" (release "argocd" contains the override).
		Access: Access{
			Ingress:   IngressHost{Host: "argocd.localhost", Scheme: "http"},
			Service:   "argocd-server",
			Port:      80,
			LocalPort: 8080,
			URL:       "http://localhost:8080",
			APIPath:   "/api/v1",
		},
		Login:         &Login{Username: "admin", Secret: "argocd-initial-admin-secret", Key: "password"},
		IngressValues: argocdIngress(),
		MinimalValues: argocdMinimal(),
	}
}

// argocdIngress routes the UI through the gateway in plain HTTP mode:
// http://argocd.localhost. HTTP mode is chart-level —
// configs.params."server.insecure" makes the server serve plain HTTP AND
// switches the Ingress backend to the http port (server.insecure as a
// values key does not exist). The manifest can override the param and
// configure TLS for a https route instead.
func argocdIngress() map[string]any {
	return map[string]any{
		"configs": map[string]any{
			"params": map[string]any{"server.insecure": true},
		},
		"server": map[string]any{
			"ingress": map[string]any{
				"enabled":          true,
				"ingressClassName": ingressClass(),
				"hostname":         "argocd.localhost",
				"path":             "/",
				"pathType":         "Prefix",
				"tls":              false,
			},
		},
	}
}

// argocdMinimal caps every argocd workload and switches off the two
// optional ones a local dev setup does not need: dex (SSO — the local
// admin account stays) and the notifications controller.
func argocdMinimal() map[string]any {
	tiny := func() map[string]any {
		return map[string]any{"resources": ResourceSpec("10m", "32Mi", "100m", "128Mi")}
	}
	return map[string]any{
		"controller":      map[string]any{"resources": ResourceSpec("50m", "128Mi", "500m", "512Mi")},
		"server":          map[string]any{"resources": ResourceSpec("25m", "64Mi", "250m", "256Mi")},
		"repoServer":      map[string]any{"resources": ResourceSpec("25m", "64Mi", "250m", "256Mi")},
		"applicationSet":  tiny(),
		"redis":           map[string]any{"resources": ResourceSpec("10m", "16Mi", "100m", "64Mi")},
		"redisSecretInit": tiny(),
		"dex":             map[string]any{"enabled": false},
		"notifications":   map[string]any{"enabled": false},
	}
}

func kargoSpec() Spec {
	return Spec{
		Name:      "kargo",
		Chart:     "kargo-1.12.7.tgz",
		Namespace: "kargo",
		// kargo applies Certificate/Issuer resources at install time and
		// needs cert-manager CRDs and its admission webhook to be ready;
		// the shared gateway serves its https route on a local kind
		// cluster.
		Dependencies: []Dependency{certManager(), Gateway()},
		Access: Access{
			Ingress:   IngressHost{Host: "kargo.localhost", Scheme: "https"},
			Service:   "kargo-api",
			Port:      443,
			LocalPort: 9999,
			URL:       "https://localhost:9999",
		},
		IngressValues: kargoIngress(),
		MinimalValues: kargoMinimal(),
	}
}

func certManager() Dependency {
	return Dependency{
		ReleaseName: "cert-manager",
		Namespace:   "cert-manager",
		Chart:       "cert-manager-v1.21.3.tgz",
		Values: map[string]any{
			"crds":            map[string]any{"enabled": true},
			"resources":       ResourceSpec("10m", "32Mi", "100m", "128Mi"),
			"webhook":         map[string]any{"resources": ResourceSpec("10m", "32Mi", "100m", "128Mi")},
			"cainjector":      map[string]any{"resources": ResourceSpec("10m", "64Mi", "100m", "128Mi")},
			"startupapicheck": map[string]any{"resources": ResourceSpec("10m", "16Mi", "100m", "64Mi")},
		},
	}
}

// kargoIngress routes the API through the shared gateway:
// https://kargo.localhost (chart-managed self-signed cert via the
// cert-manager dependency). TLS terminates at traefik, so kargo-api must
// serve plain HTTP upstream — leaving api.tls enabled marks the Service
// appProtocol https and traefik would then verify the self-signed
// backend cert and fail every request with 500.
func kargoIngress() map[string]any {
	upstream := func() map[string]any {
		return map[string]any{"enabled": false, "terminatedUpstream": true}
	}
	return map[string]any{
		"api": map[string]any{
			"host": "kargo.localhost",
			"tls":  upstream(),
			"ingress": map[string]any{
				"enabled":          true,
				"ingressClassName": ingressClass(),
			},
		},
		"externalWebhooksServer": map[string]any{"tls": upstream()},
	}
}

// kargoMinimal caps every kargo workload.
func kargoMinimal() map[string]any {
	tiny := func() map[string]any {
		return map[string]any{"resources": ResourceSpec("10m", "32Mi", "100m", "128Mi")}
	}
	return map[string]any{
		"api":                    map[string]any{"resources": ResourceSpec("25m", "64Mi", "250m", "256Mi")},
		"controller":             map[string]any{"resources": ResourceSpec("25m", "64Mi", "500m", "256Mi")},
		"managementController":   tiny(),
		"webhooksServer":         tiny(),
		"externalWebhooksServer": tiny(),
		"garbageCollector":       tiny(),
	}
}

func kedaSpec() Spec {
	return Spec{
		Name:      "keda",
		Chart:     "keda-2.21.1.tgz",
		Namespace: "keda",
		// The chart defaults to 1 CPU / 1000Mi limits per workload.
		MinimalValues: map[string]any{
			"resources": map[string]any{
				"operator":     ResourceSpec("25m", "64Mi", "250m", "256Mi"),
				"metricServer": ResourceSpec("25m", "64Mi", "250m", "256Mi"),
				"webhooks":     ResourceSpec("10m", "32Mi", "100m", "128Mi"),
			},
		},
	}
}
