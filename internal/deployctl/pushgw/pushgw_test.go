package pushgw

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type push struct {
	method, path, body string
}

func pushServer(t *testing.T, status int) (Client, *[]push) {
	t.Helper()
	var got []push
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = append(got, push{r.Method, r.URL.Path, string(body)})
		w.WriteHeader(status)
	}))
	t.Cleanup(server.Close)
	return Client{URL: server.URL, HTTP: server.Client()}, &got
}

func TestDeployedPushesInfo(t *testing.T) {
	client, got := pushServer(t, http.StatusOK)
	err := client.Deployed(context.Background(), Release{Service: "backend", Version: `v"1`, Colour: "green", Strategy: "canary"})
	if err != nil {
		t.Fatal(err)
	}
	want := push{http.MethodPut, "/metrics/job/kalzone_deploy/service/backend", `kalzone_deploy_info{version="v\"1",colour="green",strategy="canary"} 1` + "\n"}
	if (*got)[0] != want {
		t.Fatalf("got %+v", (*got)[0])
	}
}

func TestRolledBackPushesTimestampWithItsDetails(t *testing.T) {
	client, got := pushServer(t, http.StatusOK)
	rollback := Rollback{Service: "backend", Version: "v2", Previous: "v1", Step: "gate", Reason: `p95 "slow"`, Strategy: "bluegreen", RunURL: "https://ci/1", At: time.Unix(1700000000, 0)}
	if err := client.RolledBack(context.Background(), rollback); err != nil {
		t.Fatal(err)
	}
	labels := `version="v2",previous="v1",step="gate",reason="p95 \"slow\"",strategy="bluegreen",run_url="https://ci/1",at_ms="1700000000000"`
	want := push{http.MethodPut, "/metrics/job/kalzone_rollback/service/backend", "kalzone_deploy_last_rollback_timestamp_seconds{" + labels + "} 1700000000\n"}
	if (*got)[0] != want {
		t.Fatalf("got %+v", (*got)[0])
	}
}

func TestPushErrorStatusFails(t *testing.T) {
	client, _ := pushServer(t, http.StatusBadRequest)
	if err := client.RolledBack(context.Background(), Rollback{Service: "backend", At: time.Now()}); err == nil {
		t.Fatal("expected error")
	}
}

func TestTrafficPushesWeightPerColour(t *testing.T) {
	client, got := pushServer(t, http.StatusOK)
	err := client.Traffic(context.Background(), "api-prod", []Share{{"blue", 90}, {"green", 10}})
	if err != nil {
		t.Fatal(err)
	}
	body := "kalzone_traffic_weight_percent{colour=\"blue\"} 90\nkalzone_traffic_weight_percent{colour=\"green\"} 10\n"
	want := push{http.MethodPut, "/metrics/job/kalzone_traffic/service/api-prod", body}
	if (*got)[0] != want {
		t.Fatalf("got %+v", (*got)[0])
	}
}

func TestForgetDeletesEveryGroupOfTheService(t *testing.T) {
	client, got := pushServer(t, http.StatusAccepted)
	if err := client.Forget(context.Background(), "api-dev"); err != nil {
		t.Fatal(err)
	}
	want := []push{
		{http.MethodDelete, "/metrics/job/kalzone_deploy/service/api-dev", ""},
		{http.MethodDelete, "/metrics/job/kalzone_rollback/service/api-dev", ""},
		{http.MethodDelete, "/metrics/job/kalzone_traffic/service/api-dev", ""},
	}
	if len(*got) != len(want) {
		t.Fatalf("got %+v", *got)
	}
	for i := range want {
		if (*got)[i] != want[i] {
			t.Fatalf("call %d = %+v", i, (*got)[i])
		}
	}
}

func TestForgetReportsAFailingGateway(t *testing.T) {
	client, _ := pushServer(t, http.StatusInternalServerError)
	if err := client.Forget(context.Background(), "api-dev"); err == nil {
		t.Fatal("expected an error")
	}
}
