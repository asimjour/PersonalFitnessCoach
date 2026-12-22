package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"text/tabwriter"
)

func cmdBriefing(args []string, opts globalOpts, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("briefing", flag.ContinueOnError)
	fs.SetOutput(stderr)
	since := fs.String("since", "", "Optional RFC 3339 UTC timestamp for event counts")
	if err := fs.Parse(args); err != nil {
		return err
	}

	path := "/v1/coach/briefing"
	if *since != "" {
		path += "?since=" + url.QueryEscape(*since)
	}
	raw, err := doAPI(opts, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	if opts.jsonOutput {
		return writeRawJSON(stdout, raw)
	}

	var b struct {
		GeneratedAt string `json:"generated_at"`
		Items       []struct {
			Kind       string `json:"kind"`
			ClientName string `json:"client_name"`
			Summary    string `json:"summary"`
			OccurredAt string `json:"occurred_at"`
		} `json:"items"`
		EventCounts map[string]int `json:"event_counts"`
	}
	if err := json.Unmarshal(raw, &b); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Briefing (%s) — %d items\n", b.GeneratedAt, len(b.Items))
	tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "KIND\tCLIENT\tSUMMARY\tTIME")
	for _, it := range b.Items {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", it.Kind, it.ClientName, it.Summary, it.OccurredAt)
	}
	return tw.Flush()
}
