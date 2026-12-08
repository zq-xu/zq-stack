package testkit

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
	"helm.sh/helm/v3/pkg/chart/loader"
	"helm.sh/helm/v3/pkg/chartutil"
	"helm.sh/helm/v3/pkg/engine"

	"github.com/zq-xu/zq-stack/assets"
)

// RenderRequest names one chart render: the embedded chart archive, the
// release identity and the final values.
type RenderRequest struct {
	Release   string
	Chart     string
	Namespace string
	Values    map[string]any
}

// RenderChart renders an embedded chart fully offline:
// chartutil.ToRenderValues (which coalesces defaults and validates every
// values.schema.json) and engine.Render over every template.
// Chart-schema and template field drift therefore fail make test with
// no daemon involved. The rendered documents are returned keyed by
// template path for content assertions.
func RenderChart(t testing.TB, req RenderRequest) map[string]string {
	t.Helper()
	data, err := assets.Charts.ReadFile("charts/" + req.Chart)
	if err != nil {
		t.Fatalf("read chart %s: %v", req.Chart, err)
	}
	chrt, err := loader.LoadArchive(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("load chart %s: %v", req.Chart, err)
	}
	vals, err := chartutil.ToRenderValues(chrt, req.Values, chartutil.ReleaseOptions{
		Name: req.Release, Namespace: req.Namespace, IsInstall: true,
	}, chartutil.DefaultCapabilities)
	if err != nil {
		t.Fatalf("render values for %s: %v", req.Release, err)
	}
	out, err := engine.Render(chrt, vals)
	if err != nil {
		t.Fatalf("render %s: %v", req.Release, err)
	}
	return out
}

// RequireLimits fails the test for every container (init containers
// included) in the rendered documents that lacks a memory or CPU limit,
// so a chart upgrade that adds a workload cannot slip past the minimal
// footprint unnoticed. Only YAML templates are checked; helm test hooks
// and paths containing any skip entry (subcharts the release disables,
// which engine.Render still renders) are ignored.
func RequireLimits(t testing.TB, docs map[string]string, skip ...string) {
	t.Helper()
	for path, text := range docs {
		if !checkable(path, skip) {
			continue
		}
		dec := yaml.NewDecoder(strings.NewReader(strings.ReplaceAll(text, "---#", "---\n#")))
		for {
			var doc any
			if err := dec.Decode(&doc); err != nil {
				if !errors.Is(err, io.EOF) {
					t.Fatalf("parse rendered %s: %v", path, err)
				}
				break
			}
			for _, name := range unlimitedContainers(doc) {
				t.Errorf("%s: container %s has no cpu+memory limits", path, name)
			}
		}
	}
}

// unlimitedContainers walks a rendered document and names every
// container without both a cpu and a memory limit.
func unlimitedContainers(node any) []string {
	var out []string
	switch v := node.(type) {
	case map[string]any:
		for key, child := range v {
			if key == "containers" || key == "initContainers" {
				out = append(out, checkContainers(child)...)
				continue
			}
			out = append(out, unlimitedContainers(child)...)
		}
	case []any:
		for _, child := range v {
			out = append(out, unlimitedContainers(child)...)
		}
	}
	return out
}

func checkContainers(list any) []string {
	var out []string
	items, _ := list.([]any)
	for _, item := range items {
		c, _ := item.(map[string]any)
		res, _ := c["resources"].(map[string]any)
		limits, _ := res["limits"].(map[string]any)
		if limits["cpu"] == nil || limits["memory"] == nil {
			out = append(out, fmt.Sprint(c["name"]))
		}
	}
	return out
}

func checkable(path string, skip []string) bool {
	if !strings.HasSuffix(path, ".yaml") && !strings.HasSuffix(path, ".yml") {
		return false
	}
	if strings.Contains(path, "/templates/tests/") {
		return false
	}
	for _, s := range skip {
		if strings.Contains(path, s) {
			return false
		}
	}
	return true
}
