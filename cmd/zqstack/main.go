package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/zq-xu/zq-stack/cmd/zqstack/app"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := app.NewRootCommand().ExecuteContext(ctx)
	stop()
	if err != nil {
		os.Exit(1)
	}
}
