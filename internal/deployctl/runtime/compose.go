package runtime

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/klzn-labs/kalzone/internal/deployctl/router"
	"github.com/klzn-labs/kalzone/internal/deployctl/service"
)

type Release struct {
	Service     service.Service
	Colour      string
	Image       string
	Version     string
	ConfigFile  string
	SecretsFile string
}

type Compose struct {
	File       string
	WorkerFile string
	Project    string
	Network    string
	Out        io.Writer
}

func (c Compose) fileFor(svc service.Service) string {
	if svc.IsWorker() {
		return c.WorkerFile
	}
	return c.File
}

func (c Compose) Start(ctx context.Context, r Release) error {
	project := c.Project + "-" + router.ColourService(r.Service.Name, r.Colour)
	cmd := exec.CommandContext(ctx, "docker", "compose", "-f", c.fileFor(r.Service), "-p", project,
		"up", "-d", "--wait", "--wait-timeout", "180", "--pull", "missing")
	cmd.Env = append(os.Environ(), r.env()...)
	cmd.Stdout, cmd.Stderr = c.Out, c.Out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("start %s: %w", project, err)
	}
	return nil
}

func (c Compose) Stop(ctx context.Context, svc, colour string) error {
	container := router.ColourService(svc, colour)
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "docker", "stop", container)
	cmd.Stdout, cmd.Stderr = c.Out, &stderr
	err := cmd.Run()
	if err == nil || strings.Contains(stderr.String(), "No such container") {
		return nil
	}
	return fmt.Errorf("stop %s: %w: %s", container, err, stderr.String())
}

func (r Release) env() []string {
	return []string{
		"SERVICE=" + r.Service.Name,
		"COLOUR=" + r.Colour,
		"IMAGE=" + r.Image,
		"VERSION=" + r.Version,
		"PORT=" + strconv.Itoa(r.Service.Port),
		"HEALTH_PATH=" + r.Service.HealthPath,
		"MEM_LIMIT=" + r.Service.MemLimit,
		"CONFIG_FILE=" + r.ConfigFile,
		"SECRETS_FILE=" + r.SecretsFile,
		"COMMAND=" + r.Service.Command,
	}
}

func (c Compose) Address(ctx context.Context, container string) (string, error) {
	out, err := exec.CommandContext(ctx, "docker", "inspect", "-f", fmt.Sprintf(`{{(index .NetworkSettings.Networks %q).IPAddress}}`, c.Network), container).Output()
	if err != nil {
		return "", fmt.Errorf("address of %s: %w", container, err)
	}
	ip := strings.TrimSpace(string(out))
	if ip == "" || ip == "<no value>" {
		return "", fmt.Errorf("%s is not on the %s network", container, c.Network)
	}
	return ip, nil
}
