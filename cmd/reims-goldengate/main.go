package main

import (
	"log"
	"os"

	"github.com/reims-go/reims-goldengate/internal/sidecar"
	"github.com/reims-go/reims-goldengate/internal/workflow"
)

func main() {
	server := sidecar.New(os.Stdin, os.Stdout)
	if err := server.Serve(workflow.New(server).Invoke); err != nil {
		log.Fatal(err)
	}
}
