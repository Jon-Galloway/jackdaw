package main

import (
	"flag"
	"fmt"
	"net/http"
	"os"

	"jackdaw/internal/agent"
	"jackdaw/internal/api"
	"jackdaw/internal/eventlog"
	"jackdaw/internal/interact"
	"jackdaw/internal/interact/web"
)

// cmdServe starts the HTTP API jackdaw-nest (spec 005) talks to, over
// the same tool registry and event log the CLI uses, with a "web"
// interact channel in place of "cli". If --static is set, its contents
// (jackdaw-nest's `npm run build` output) are served at "/", so a single
// `jackdaw serve --static jackdaw-nest/dist` runs the whole harness.
func cmdServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", "localhost:8080", "address to listen on")
	dataDir := fs.String("data", defaultDataDir(), "agent data directory")
	static := fs.String("static", "", "optional directory of static files (jackdaw-nest's build output) to serve at /")
	fs.Parse(args)

	events, err := eventlog.NewFileStore(eventsDir(*dataDir))
	if err != nil {
		return err
	}
	exchanges, err := interact.NewFileExchangeStore(*dataDir + "/exchanges")
	if err != nil {
		return err
	}
	tools := registerExampleTools()
	channel := web.New(exchanges, nil)
	a := agent.New(events, tools, map[string]interact.Channel{"web": channel})
	srv := api.New(a, tools, channel)

	mux := http.NewServeMux()
	mux.Handle("/api/", srv.Handler())
	if *static != "" {
		mux.Handle("/", http.FileServer(http.Dir(*static)))
	}

	fmt.Fprintf(os.Stderr, "jackdaw: serving on http://%s (data=%s", *addr, *dataDir)
	if *static != "" {
		fmt.Fprintf(os.Stderr, ", static=%s", *static)
	}
	fmt.Fprintln(os.Stderr, ")")
	return http.ListenAndServe(*addr, mux)
}
