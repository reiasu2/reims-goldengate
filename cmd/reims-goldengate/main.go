package main

import (
	"log"
	"os"

	"github.com/reims-go/reims-goldengate/internal/sidecar"
	"github.com/reims-go/reims-goldengate/internal/workflow"
)

func main() {
	server := sidecar.New(os.Stdin, os.Stdout)
	plugin := workflow.New(server.DataDir)
	if err := server.Serve(plugin.Invoke, plugin.Close); err != nil {
		log.Fatal(err)
	}
}
