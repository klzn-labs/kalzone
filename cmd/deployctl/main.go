package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/klzn-labs/kalzone/internal/deployctl/deploy"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	err := run(ctx, os.Args[1:])
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "deployctl:", err)
		os.Exit(exitCode(err))
	}
}

var exitCodes = map[deploy.Step]int{deploy.StepStart: 10, deploy.StepSmoke: 11, deploy.StepGate: 12, deploy.StepOther: 13, deploy.StepReady: 14}

func exitCode(err error) int {
	return exitCodes[deploy.StepOf(err)]
}
