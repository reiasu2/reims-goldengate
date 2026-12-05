package main

import (
	"context"
	"log"
	"os"
	"os/signal"

	"github.com/reims-go/reims-goldengate/internal/sidecar"
	"github.com/reims-go/reims-goldengate/internal/workflow"
)

func main() {
	if len(os.Args) > 1 {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		exe, _ := os.Executable()
		code := runCLI(ctx, os.Args[1:], exe, os.Stdout, os.Stderr)
		stop()
		os.Exit(code)
	}
	server := sidecar.New(os.Stdin, os.Stdout)
	plugin := workflow.New(server.DataDir)
	if err := server.Serve(plugin.Invoke, plugin.Close); err != nil {
		log.Fatal(err)
	}
}
