package router

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/klzn-labs/kalzone/internal/deployctl/service"
	"gopkg.in/yaml.v3"
)

var backend = service.Service{Name: "backend", Port: 8080, Entrypoint: "backend", Rule: "PathPrefix(`/`)"}

func TestRenderDropsZeroWeights(t *testing.T) {
	got := Render(backend, []Weight{{Colour: "blue", Percent: 100}, {Colour: "green", Percent: 0}})
	want := []weightedRef{{Name: "backend-blue", Weight: 100}}
	if refs := got.HTTP.Services["backend"].Weighted.Services; !reflect.DeepEqual(refs, want) {
		t.Fatalf("refs = %+v", refs)
	}
}

func TestRenderSplitsTraffic(t *testing.T) {
	got := Render(backend, []Weight{{Colour: "blue", Percent: 95}, {Colour: "green", Percent: 5}})
	want := []weightedRef{{Name: "backend-blue", Weight: 95}, {Name: "backend-green", Weight: 5}}
	if refs := got.HTTP.Services["backend"].Weighted.Services; !reflect.DeepEqual(refs, want) {
		t.Fatalf("refs = %+v", refs)
	}
	main := got.HTTP.Routers["backend"]
	if main.Rule != backend.Rule || main.EntryPoints[0] != "backend" || main.TLS != nil {
		t.Fatalf("main router = %+v", main)
	}
}

func TestRenderWithoutWeightsHasNoMainRouter(t *testing.T) {
	got := Render(backend, nil)
	if _, ok := got.HTTP.Routers["backend"]; ok {
		t.Fatal("main router rendered without weights")
	}
	if _, ok := got.HTTP.Services["backend"]; ok {
		t.Fatal("weighted service rendered without weights")
	}
}

func TestRenderAddsTLSOnlyWhenAsked(t *testing.T) {
	frontend := backend
	frontend.Name, frontend.TLS = "frontend", true
	got := Render(frontend, []Weight{{Colour: "blue", Percent: 100}})
	if tls := got.HTTP.Routers["frontend"].TLS; tls == nil || tls.CertResolver != "le" {
		t.Fatalf("tls = %+v", tls)
	}
}

func TestRenderSmokeRoutesBothColours(t *testing.T) {
	got := Render(backend, nil)
	for _, colour := range Colours {
		name := "backend-" + colour
		smoke := got.HTTP.Routers[name+"-smoke"]
		wantRule := "Header(`X-Plateful-Service`, `backend`) && Header(`X-Plateful-Color`, `" + colour + "`)"
		if smoke.Service != name || smoke.Rule != wantRule || smoke.EntryPoints[0] != "internal" {
			t.Fatalf("smoke router = %+v", smoke)
		}
		if url := got.HTTP.Services[name].LoadBalancer.Servers[0].URL; url != "http://"+name+":8080" {
			t.Fatalf("server url = %s", url)
		}
	}
}

func TestRouteWritesTraefikFile(t *testing.T) {
	dir := t.TempDir()
	if err := (Router{Dir: dir}).Route(backend, []Weight{{Colour: "green", Percent: 100}}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "backend.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]map[string]map[string]map[string]any
	if err := yaml.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	weighted := parsed["http"]["services"]["backend"]["weighted"].(map[string]any)
	first := weighted["services"].([]any)[0].(map[string]any)
	if first["name"] != "backend-green" || first["weight"] != 100 {
		t.Fatalf("weighted = %+v", weighted)
	}
	if _, ok := parsed["http"]["routers"]["backend"]["entryPoints"]; !ok {
		t.Fatalf("router keys wrong: %s", raw)
	}
}

func TestRemoveDeletesTheRouteFileAndToleratesItMissing(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "api-dev.yml")
	if err := os.WriteFile(path, []byte("http: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := Router{Dir: dir}
	if err := r.Remove("api-dev"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("route file still there: %v", err)
	}
	if err := r.Remove("api-dev"); err != nil {
		t.Fatalf("second remove: %v", err)
	}
}
