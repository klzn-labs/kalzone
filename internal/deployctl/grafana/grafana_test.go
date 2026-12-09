package grafana

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

type captured struct {
	method, path, user, password string
	body                         Annotation
}

func grafanaServer(t *testing.T, status int, reply string) (Client, *captured) {
	t.Helper()
	got := &captured{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.method, got.path = r.Method, r.URL.Path
		got.user, got.password, _ = r.BasicAuth()
		json.NewDecoder(r.Body).Decode(&got.body)
		w.WriteHeader(status)
		w.Write([]byte(reply))
	}))
	t.Cleanup(server.Close)
	return Client{URL: server.URL, User: "admin", Password: "secret", HTTP: server.Client()}, got
}

func TestCreatePostsAnnotation(t *testing.T) {
	client, got := grafanaServer(t, http.StatusOK, `{"id":42,"message":"Annotation added"}`)
	id, err := client.Create(context.Background(), Annotation{Time: 1000, Tags: []string{"deploy"}, Text: "hi"})
	if err != nil || id != 42 {
		t.Fatalf("id = %d, err = %v", id, err)
	}
	if got.method != http.MethodPost || got.path != "/api/annotations" {
		t.Fatalf("request = %s %s", got.method, got.path)
	}
	if got.user != "admin" || got.password != "secret" || got.body.Tags[0] != "deploy" {
		t.Fatalf("captured = %+v", got)
	}
}

func TestUpdatePatchesRegionEnd(t *testing.T) {
	client, got := grafanaServer(t, http.StatusOK, `{}`)
	if err := client.Update(context.Background(), 42, Annotation{Time: 1000, TimeEnd: 2000}); err != nil {
		t.Fatal(err)
	}
	if got.method != http.MethodPatch || got.path != "/api/annotations/42" || got.body.TimeEnd != 2000 {
		t.Fatalf("captured = %+v", got)
	}
}

func TestErrorStatusFails(t *testing.T) {
	client, _ := grafanaServer(t, http.StatusUnauthorized, `{}`)
	if _, err := client.Create(context.Background(), Annotation{}); err == nil {
		t.Fatal("expected error")
	}
}
