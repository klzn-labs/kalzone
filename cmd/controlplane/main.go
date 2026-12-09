package main

import (
	"os"
	"time"

	"github.com/klzn-labs/kalzone/cmd/controlplane/options"
	"github.com/klzn-labs/kalzone/internal/httpserver"
	"go.uber.org/fx"
)

const startTimeout = 5 * time.Minute

func main() {
	if len(os.Args) > 1 && os.Args[1] == prepareCommand {
		os.Exit(runPrepare(os.Args[2:], os.Getenv, os.Lchown, os.Stdout, os.Stderr))
	}
	if len(os.Args) > 1 && os.Args[1] == setupLinkCommand {
		os.Exit(runSetupLink(os.Args[2:], os.Stdout, os.Stderr))
	}
	fx.New(options.Options(), fx.StartTimeout(startTimeout), fx.Invoke(httpserver.Run)).Run()
}
