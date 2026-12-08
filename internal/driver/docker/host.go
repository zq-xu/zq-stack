package docker

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
)

// DiscoverHost returns the docker endpoint to reach the local daemon
// when the standard ones are absent — no DOCKER_HOST and no
// /var/run/docker.sock: the active docker CLI context first, then the
// well-known sockets of Docker Desktop, Colima, OrbStack and Rancher
// Desktop. Empty means the default is usable or nothing was found.
func DiscoverHost() string {
	return discoverHost("/var/run/docker.sock", os.Getenv("DOCKER_HOST"))
}

func discoverHost(defaultSock, envHost string) string {
	if envHost != "" || socketExists(defaultSock) {
		return ""
	}
	if name := os.Getenv("DOCKER_CONTEXT"); name != "" && name != "default" {
		// An explicitly selected context never falls back to another
		// local socket.
		return contextHost()
	}
	if h := contextHost(); h != "" {
		return h
	}
	return runtimeSocketHost()
}

// contextHost resolves the active docker CLI context (DOCKER_CONTEXT,
// else currentContext in ~/.docker/config.json) to its endpoint.
func contextHost() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	name := os.Getenv("DOCKER_CONTEXT")
	if name == "" {
		name = readCurrentContext(filepath.Join(home, ".docker/config.json"))
	}
	if name == "" || name == "default" {
		return ""
	}
	metas := filepath.Join(home, ".docker/contexts/meta")
	entries, err := os.ReadDir(metas)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if host := readContextHost(filepath.Join(metas, e.Name(), "meta.json"), name); host != "" {
			return host
		}
	}
	return ""
}

// readCurrentContext returns the currentContext of the docker CLI
// config file, or "".
func readCurrentContext(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var cfg struct {
		CurrentContext string `json:"currentContext"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return ""
	}
	return cfg.CurrentContext
}

// readContextHost returns the endpoint of the context meta file when
// it describes the named context and points at a live socket.
func readContextHost(path, name string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var meta struct {
		Name      string `json:"Name"`
		Endpoints struct {
			Docker struct {
				Host string `json:"Host"`
			} `json:"docker"`
		} `json:"Endpoints"`
	}
	if err := json.Unmarshal(data, &meta); err != nil || meta.Name != name {
		return ""
	}
	if u, err := url.Parse(meta.Endpoints.Docker.Host); err == nil {
		if u.Scheme != "" && u.Scheme != "unix" {
			return meta.Endpoints.Docker.Host // remote endpoint: ssh://, tcp://
		}
		if socketExists(u.Path) {
			return meta.Endpoints.Docker.Host
		}
	}
	return ""
}

// runtimeSocketHost returns the first live socket among the well-known
// container runtimes.
func runtimeSocketHost() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	for _, p := range []string{
		filepath.Join(home, ".docker/run/docker.sock"),     // Docker Desktop
		filepath.Join(home, ".colima/default/docker.sock"), // Colima (named profile)
		filepath.Join(home, ".colima/docker.sock"),         // Colima (default profile)
		filepath.Join(home, ".orbstack/run/docker.sock"),   // OrbStack
		filepath.Join(home, ".rd/docker.sock"),             // Rancher Desktop
	} {
		if socketExists(p) {
			return "unix://" + p
		}
	}
	return ""
}
