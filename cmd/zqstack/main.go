package main

import (
	"os"

	"github.com/zq-xu/zq-stack/cmd/zqstack/app"
)

func main() {
	if err := app.NewRootCommand().Execute(); err != nil {
		os.Exit(1)
	}
}
