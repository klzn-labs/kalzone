package runtime

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
)

func (c Compose) ImageOf(ctx context.Context, container string) (string, error) {
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "docker", "inspect", "-f", "{{.Image}}", container)
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil && strings.Contains(stderr.String(), "No such") {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("inspect %s: %w: %s", container, err, stderr.String())
	}
	return strings.TrimSpace(string(out)), nil
}

func (c Compose) Remove(ctx context.Context, container string) error {
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "docker", "rm", "-f", container)
	cmd.Stdout, cmd.Stderr = c.Out, &stderr
	err := cmd.Run()
	if err == nil || strings.Contains(stderr.String(), "No such container") {
		return nil
	}
	return fmt.Errorf("remove %s: %w: %s", container, err, stderr.String())
}

func (c Compose) RemoveImage(ctx context.Context, id string) (bool, error) {
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "docker", "image", "rm", id)
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		return true, nil
	}
	if stillNeeded(stderr.String()) {
		return false, nil
	}
	return false, fmt.Errorf("remove image %s: %w: %s", id, err, stderr.String())
}

func stillNeeded(stderr string) bool {
	return strings.Contains(stderr, "is being used") || strings.Contains(stderr, "conflict") || strings.Contains(stderr, "No such image")
}

func (c Compose) Images(ctx context.Context, repository string) ([]string, error) {
	out, err := exec.CommandContext(ctx, "docker", "images", "--no-trunc", "--format", "{{.ID}}", repository).Output()
	if err != nil {
		return nil, fmt.Errorf("list images of %s: %w", repository, err)
	}
	return Unique(strings.Fields(string(out))), nil
}

func Unique(ids []string) []string {
	seen := map[string]bool{}
	result := []string{}
	for _, id := range ids {
		if id != "" && !seen[id] {
			seen[id] = true
			result = append(result, id)
		}
	}
	return result
}

func Repository(image string) string {
	name, _, _ := strings.Cut(image, "@")
	if slash := strings.LastIndex(name, "/"); strings.LastIndex(name, ":") > slash {
		name = name[:strings.LastIndex(name, ":")]
	}
	for _, prefix := range []string{"docker.io/library/", "docker.io/", "index.docker.io/"} {
		if rest, found := strings.CutPrefix(name, prefix); found {
			return rest
		}
	}
	return name
}
