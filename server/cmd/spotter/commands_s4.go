package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"text/tabwriter"
)

func cmdDrafts(args []string, opts globalOpts, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("drafts", flag.ContinueOnError)
	fs.SetOutput(stderr)
	status := fs.String("status", "", "Filter by status: pending|approved|rejected|superseded")
	linkID := fs.String("link", "", "Filter by link UUID")
	limit := fs.Int("limit", 0, "Page size")
	if err := fs.Parse(args); err != nil {
		return err
	}

	q := url.Values{}
	if *status != "" {
		q.Set("status", *status)
	}
	if *linkID != "" {
		q.Set("link_id", *linkID)
	}
	if *limit > 0 {
		q.Set("limit", fmt.Sprintf("%d", *limit))
	}
	path := "/v1/drafts"
	if encoded := q.Encode(); encoded != "" {
		path += "?" + encoded
	}
	raw, err := doAPI(opts, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	if opts.jsonOutput {
		return writeRawJSON(stdout, raw)
	}
	var resp struct {
		Items []struct {
			ID        string `json:"id"`
			LinkID    string `json:"link_id"`
			Kind      string `json:"kind"`
			Status    string `json:"status"`
			Rationale string `json:"rationale"`
			CreatedAt string `json:"created_at"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return err
	}
	tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tKIND\tSTATUS\tLINK\tRATIONALE")
	for _, d := range resp.Items {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", d.ID, d.Kind, d.Status, d.LinkID, d.Rationale)
	}
	return tw.Flush()
}

func cmdApprove(args []string, opts globalOpts, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("approve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	payloadFile := fs.String("payload-file", "", "Optional JSON file containing edited payload")
	payloadInline := fs.String("payload", "", "Optional inline JSON edited payload")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: spotter approve [--payload JSON | --payload-file FILE] <draft-id>")
	}
	draftID := fs.Arg(0)

	var body any
	if strings.TrimSpace(*payloadFile) != "" {
		data, err := os.ReadFile(*payloadFile)
		if err != nil {
			return fmt.Errorf("read payload file: %w", err)
		}
		if !json.Valid(data) {
			return fmt.Errorf("payload file does not contain valid JSON")
		}
		body = map[string]any{"payload": json.RawMessage(data)}
	} else if strings.TrimSpace(*payloadInline) != "" {
		if !json.Valid([]byte(*payloadInline)) {
			return fmt.Errorf("--payload must be valid JSON")
		}
		body = map[string]any{"payload": json.RawMessage(*payloadInline)}
	}

	raw, err := doAPI(opts, http.MethodPost, "/v1/drafts/"+url.PathEscape(draftID)+"/approve", body)
	if err != nil {
		return err
	}
	if opts.jsonOutput {
		return writeRawJSON(stdout, raw)
	}
	var resp struct {
		Draft struct {
			ID          string  `json:"id"`
			Status      string  `json:"status"`
			PublishedID *string `json:"published_id"`
		} `json:"draft"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return err
	}
	pub := ""
	if resp.Draft.PublishedID != nil {
		pub = *resp.Draft.PublishedID
	}
	fmt.Fprintf(stdout, "Draft %s %s (published_id=%s)\n", resp.Draft.ID, resp.Draft.Status, pub)
	return nil
}

func cmdReject(args []string, opts globalOpts, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("reject", flag.ContinueOnError)
	fs.SetOutput(stderr)
	reason := fs.String("reason", "", "Optional rejection reason")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: spotter reject [--reason TEXT] <draft-id>")
	}
	draftID := fs.Arg(0)
	var body any
	if strings.TrimSpace(*reason) != "" {
		body = map[string]any{"reason": *reason}
	}

	raw, err := doAPI(opts, http.MethodPost, "/v1/drafts/"+url.PathEscape(draftID)+"/reject", body)
	if err != nil {
		return err
	}
	if opts.jsonOutput {
		return writeRawJSON(stdout, raw)
	}
	var resp struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Draft %s %s\n", resp.ID, resp.Status)
	return nil
}

func cmdEscalations(args []string, opts globalOpts, stdout, stderr io.Writer) error {
	if len(args) > 0 && args[0] == "create" {
		return cmdEscalationCreate(args[1:], opts, stdout, stderr)
	}
	if len(args) > 0 && (args[0] == "ack" || args[0] == "resolve" || args[0] == "update") {
		return cmdEscalationUpdate(args, opts, stdout, stderr)
	}

	fs := flag.NewFlagSet("escalations", flag.ContinueOnError)
	fs.SetOutput(stderr)
	status := fs.String("status", "", "Filter by status: open|acknowledged|resolved")
	linkID := fs.String("link", "", "Filter by link UUID")
	limit := fs.Int("limit", 0, "Page size")
	if err := fs.Parse(args); err != nil {
		return err
	}

	q := url.Values{}
	if *status != "" {
		q.Set("status", *status)
	}
	if *linkID != "" {
		q.Set("link_id", *linkID)
	}
	if *limit > 0 {
		q.Set("limit", fmt.Sprintf("%d", *limit))
	}
	path := "/v1/escalations"
	if encoded := q.Encode(); encoded != "" {
		path += "?" + encoded
	}
	raw, err := doAPI(opts, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	if opts.jsonOutput {
		return writeRawJSON(stdout, raw)
	}
	var resp struct {
		Items []struct {
			ID         string `json:"id"`
			LinkID     string `json:"link_id"`
			Reason     string `json:"reason"`
			Status     string `json:"status"`
			AssigneeID string `json:"assignee_id"`
			Note       string `json:"note"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return err
	}
	tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tREASON\tSTATUS\tASSIGNEE\tNOTE")
	for _, e := range resp.Items {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", e.ID, e.Reason, e.Status, e.AssigneeID, e.Note)
	}
	return tw.Flush()
}

func cmdEscalationCreate(args []string, opts globalOpts, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("escalations create", flag.ContinueOnError)
	fs.SetOutput(stderr)
	reason := fs.String("reason", "agent_request", "Reason: health|agent_request")
	note := fs.String("note", "", "Escalation note (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 || strings.TrimSpace(*note) == "" {
		return fmt.Errorf("usage: spotter escalations create --reason health|agent_request --note TEXT <link-id>")
	}
	linkID := fs.Arg(0)

	raw, err := doAPI(opts, http.MethodPost, "/v1/links/"+url.PathEscape(linkID)+"/escalations", map[string]any{
		"reason": *reason,
		"note":   *note,
	})
	if err != nil {
		return err
	}
	if opts.jsonOutput {
		return writeRawJSON(stdout, raw)
	}
	var resp struct {
		ID         string `json:"id"`
		Reason     string `json:"reason"`
		Status     string `json:"status"`
		AssigneeID string `json:"assignee_id"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Escalation %s opened (reason=%s, assignee=%s)\n", resp.ID, resp.Reason, resp.AssigneeID)
	return nil
}

func cmdEscalationUpdate(args []string, opts globalOpts, stdout, stderr io.Writer) error {
	sub := args[0]
	fs := flag.NewFlagSet("escalations "+sub, flag.ContinueOnError)
	fs.SetOutput(stderr)
	status := fs.String("status", "", "New status: acknowledged|resolved")
	note := fs.String("note", "", "Resolution note (required for resolve)")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: spotter escalations %s [--note TEXT] <escalation-id>", sub)
	}
	targetStatus := *status
	switch sub {
	case "ack":
		targetStatus = "acknowledged"
	case "resolve":
		targetStatus = "resolved"
	}
	escID := fs.Arg(0)

	body := map[string]any{"status": targetStatus}
	if strings.TrimSpace(*note) != "" {
		body["resolution_note"] = *note
	}
	raw, err := doAPI(opts, http.MethodPatch, "/v1/escalations/"+url.PathEscape(escID), body)
	if err != nil {
		return err
	}
	if opts.jsonOutput {
		return writeRawJSON(stdout, raw)
	}
	var resp struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Escalation %s updated to %s\n", resp.ID, resp.Status)
	return nil
}
