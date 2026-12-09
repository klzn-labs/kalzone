package runtime

import (
	"reflect"
	"testing"
)

func TestRepositoryMatchesWhatDockerImagesLists(t *testing.T) {
	cases := map[string]string{
		"docker.io/adrianozdp/plateful-backend@sha256:abc": "adrianozdp/plateful-backend",
		"adrianozdp/hello-platform:r5-0123":                "adrianozdp/hello-platform",
		"docker.io/library/nginx:1.27":                     "nginx",
		"index.docker.io/grafana/grafana:11.2.0":           "grafana/grafana",
		"registry.kalz.one:5000/team/api@sha256:def":       "registry.kalz.one:5000/team/api",
		"registry.kalz.one:5000/team/api:v1":               "registry.kalz.one:5000/team/api",
	}
	for image, want := range cases {
		if got := Repository(image); got != want {
			t.Errorf("Repository(%q) = %q, want %q", image, got, want)
		}
	}
}

func TestUniqueKeepsFirstSeenOrder(t *testing.T) {
	got := Unique([]string{"b", "a", "b", "", "c", "a"})
	if !reflect.DeepEqual(got, []string{"b", "a", "c"}) {
		t.Fatalf("Unique = %v", got)
	}
}

func TestStillNeededRecognisesDockersRefusals(t *testing.T) {
	refusals := []string{
		"Error response from daemon: conflict: unable to delete 1a2b (cannot be forced) - image is being used by running container 9f",
		"Error response from daemon: conflict: unable to remove repository reference \"x\" (must force) - container 9f is using its referenced image 1a2b",
		"Error: No such image: sha256:1a2b",
	}
	for _, stderr := range refusals {
		if !stillNeeded(stderr) {
			t.Errorf("not recognised: %s", stderr)
		}
	}
	if stillNeeded("Cannot connect to the Docker daemon") {
		t.Error("a daemon failure is not a refusal")
	}
}
