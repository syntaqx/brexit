// Command dump-openapi renders Brexit's OpenAPI 3.1 document to disk. It is
// invoked by `go generate` and CI to keep openapi/openapi.yaml in sync with
// the Go handlers. The generated SDK at sdk/ is then produced from this
// file.
package main

import (
	"flag"
	"fmt"
	"os"

	httpapi "github.com/syntaqx/brexit/internal/api"
	"github.com/syntaqx/brexit/internal/platform/adapterrouter"
	"github.com/syntaqx/brexit/internal/platform/clock"
)

func main() {
	out := flag.String("output", "openapi/openapi.yaml", "path to write the generated OpenAPI document")
	flag.Parse()

	// The router is never invoked during introspection; an empty Registries
	// is fine, since the OpenAPI walk only inspects the registered routes.
	router := adapterrouter.New(nil, nil, adapterrouter.Registries{})
	_, api := httpapi.New(httpapi.Deps{Router: router, Clock: clock.System{}})

	yaml, err := api.OpenAPI().YAML()
	if err != nil {
		fmt.Fprintf(os.Stderr, "dump-openapi: %v\n", err)
		os.Exit(1)
	}
	if err := os.WriteFile(*out, yaml, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "dump-openapi: write %s: %v\n", *out, err)
		os.Exit(1)
	}
	fmt.Fprintf(os.Stderr, "dump-openapi: wrote %s (%d bytes)\n", *out, len(yaml))
}
