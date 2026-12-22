package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
)

func cmdUpload(args []string, opts globalOpts, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("upload", flag.ContinueOnError)
	fs.SetOutput(stderr)
	durationMs := fs.Int("duration-ms", 10000, "Video duration in milliseconds (1..180000)")
	sessionLogID := fs.String("session-log", "", "Optional session_log_id UUID")
	exerciseID := fs.String("exercise", "", "Optional exercise_id UUID")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: spotter upload [--duration-ms MS] <file.mp4>")
	}
	data, err := os.ReadFile(fs.Arg(0))
	if err != nil {
		return fmt.Errorf("read video file: %w", err)
	}

	reqBody := map[string]any{
		"id":           newUUIDv4(),
		"content_type": "video/mp4",
		"duration_ms":  *durationMs,
		"size_bytes":   len(data),
	}
	if *sessionLogID != "" {
		reqBody["session_log_id"] = *sessionLogID
	}
	if *exerciseID != "" {
		reqBody["exercise_id"] = *exerciseID
	}

	raw, err := doAPI(opts, http.MethodPost, "/v1/videos", reqBody)
	if err != nil {
		return err
	}
	var upResp struct {
		Video struct {
			ID string `json:"id"`
		} `json:"video"`
		Upload struct {
			URL     string            `json:"url"`
			Method  string            `json:"method"`
			Headers map[string]string `json:"headers"`
		} `json:"upload"`
	}
	if err := json.Unmarshal(raw, &upResp); err != nil {
		return err
	}

	putReq, err := http.NewRequest(upResp.Upload.Method, upResp.Upload.URL, bytes.NewReader(data))
	if err != nil {
		return err
	}
	for k, v := range upResp.Upload.Headers {
		putReq.Header.Set(k, v)
	}
	putResp, err := (&http.Client{Timeout: 60 * time.Second}).Do(putReq)
	if err != nil {
		return fmt.Errorf("upload video bytes: %w", err)
	}
	putResp.Body.Close()
	if putResp.StatusCode < 200 || putResp.StatusCode >= 300 {
		return fmt.Errorf("upload URL returned HTTP %d", putResp.StatusCode)
	}

	doneRaw, err := doAPI(opts, http.MethodPost, "/v1/videos/"+url.PathEscape(upResp.Video.ID)+"/complete", nil)
	if err != nil {
		return err
	}
	if opts.jsonOutput {
		return writeRawJSON(stdout, doneRaw)
	}
	fmt.Fprintf(stdout, "Uploaded video %s (ready, %d bytes)\n", upResp.Video.ID, len(data))
	return nil
}

func cmdThread(args []string, opts globalOpts, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: spotter thread <create|list|get|close> [args]")
	}
	switch args[0] {
	case "create":
		fs := flag.NewFlagSet("thread create", flag.ContinueOnError)
		fs.SetOutput(stderr)
		linkID := fs.String("link", "", "Link UUID (required)")
		question := fs.String("question", "", "Optional question for coach")
		var vids stringSliceFlag
		fs.Var(&vids, "video", "Video UUID (repeatable, 1..5)")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *linkID == "" || len(vids) == 0 {
			return fmt.Errorf("usage: spotter thread create --link UUID --video UUID [--question TEXT]")
		}
		raw, err := doAPI(opts, http.MethodPost, "/v1/links/"+url.PathEscape(*linkID)+"/video-threads", map[string]any{
			"id":        newUUIDv4(),
			"video_ids": []string(vids),
			"question":  *question,
		})
		if err != nil {
			return err
		}
		if opts.jsonOutput {
			return writeRawJSON(stdout, raw)
		}
		var t struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		}
		_ = json.Unmarshal(raw, &t)
		fmt.Fprintf(stdout, "Thread %s created (status=%s)\n", t.ID, t.Status)
		return nil

	case "list":
		fs := flag.NewFlagSet("thread list", flag.ContinueOnError)
		fs.SetOutput(stderr)
		linkID := fs.String("link", "", "Link UUID (required)")
		status := fs.String("status", "", "Status filter: open|answered|closed")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *linkID == "" {
			return fmt.Errorf("usage: spotter thread list --link UUID [--status STATUS]")
		}
		path := "/v1/links/" + url.PathEscape(*linkID) + "/video-threads"
		if *status != "" {
			path += "?status=" + url.QueryEscape(*status)
		}
		raw, err := doAPI(opts, http.MethodGet, path, nil)
		if err != nil {
			return err
		}
		if opts.jsonOutput {
			return writeRawJSON(stdout, raw)
		}
		var page struct {
			Items []struct {
				ID       string `json:"id"`
				Status   string `json:"status"`
				Question string `json:"question"`
			} `json:"items"`
		}
		_ = json.Unmarshal(raw, &page)
		tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tSTATUS\tQUESTION")
		for _, it := range page.Items {
			fmt.Fprintf(tw, "%s\t%s\t%s\n", it.ID, it.Status, it.Question)
		}
		return tw.Flush()

	case "get":
		if len(args) != 2 {
			return fmt.Errorf("usage: spotter thread get <thread-id>")
		}
		raw, err := doAPI(opts, http.MethodGet, "/v1/video-threads/"+url.PathEscape(args[1]), nil)
		if err != nil {
			return err
		}
		if opts.jsonOutput {
			return writeRawJSON(stdout, raw)
		}
		return writeRawJSON(stdout, raw)

	case "close":
		if len(args) != 2 {
			return fmt.Errorf("usage: spotter thread close <thread-id>")
		}
		raw, err := doAPI(opts, http.MethodPost, "/v1/video-threads/"+url.PathEscape(args[1])+"/close", nil)
		if err != nil {
			return err
		}
		if opts.jsonOutput {
			return writeRawJSON(stdout, raw)
		}
		fmt.Fprintf(stdout, "Thread %s closed\n", args[1])
		return nil

	default:
		return fmt.Errorf("unknown thread subcommand %q", args[0])
	}
}

func cmdComment(args []string, opts globalOpts, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("comment", flag.ContinueOnError)
	fs.SetOutput(stderr)
	videoID := fs.String("video", "", "Optional video UUID for timestamped comment")
	atStr := fs.String("at", "", "Optional timestamp (e.g. 12.5s or 1500ms)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() < 2 {
		return fmt.Errorf("usage: spotter comment [--video UUID] [--at 12.5s] <thread-id> <body...>")
	}
	threadID := fs.Arg(0)
	bodyText := strings.Join(fs.Args()[1:], " ")

	req := map[string]any{"body": bodyText}
	if *videoID != "" {
		req["video_id"] = *videoID
	}
	if *atStr != "" {
		ms, err := parseTimestampMs(*atStr)
		if err != nil {
			return err
		}
		req["timestamp_ms"] = ms
	}
	raw, err := doAPI(opts, http.MethodPost, "/v1/video-threads/"+url.PathEscape(threadID)+"/comments", req)
	if err != nil {
		return err
	}
	if opts.jsonOutput {
		return writeRawJSON(stdout, raw)
	}
	fmt.Fprintf(stdout, "Comment posted on thread %s\n", threadID)
	return nil
}

func parseTimestampMs(raw string) (int, error) {
	s := strings.TrimSpace(raw)
	if strings.HasSuffix(s, "ms") {
		v, err := strconv.Atoi(strings.TrimSuffix(s, "ms"))
		return v, err
	}
	if strings.HasSuffix(s, "s") {
		f, err := strconv.ParseFloat(strings.TrimSuffix(s, "s"), 64)
		return int(f * 1000), err
	}
	return strconv.Atoi(s)
}

func cmdMessages(args []string, opts globalOpts, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("messages", flag.ContinueOnError)
	fs.SetOutput(stderr)
	linkID := fs.String("link", "", "Link UUID (required)")
	limit := fs.Int("limit", 0, "Page size")
	if err := fs.Parse(args); err != nil {
		return err
	}
	id := *linkID
	if id == "" && fs.NArg() == 1 {
		id = fs.Arg(0)
	}
	if id == "" {
		return fmt.Errorf("usage: spotter messages --link UUID")
	}
	path := "/v1/links/" + url.PathEscape(id) + "/messages"
	if *limit > 0 {
		path += fmt.Sprintf("?limit=%d", *limit)
	}
	raw, err := doAPI(opts, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	if opts.jsonOutput {
		return writeRawJSON(stdout, raw)
	}
	var page struct {
		Items []struct {
			Kind       string `json:"kind"`
			Body       string `json:"body"`
			CreatedAt  string `json:"created_at"`
			Provenance struct {
				Label string `json:"label"`
			} `json:"provenance"`
		} `json:"items"`
	}
	_ = json.Unmarshal(raw, &page)
	tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "TIME\tKIND\tAUTHOR\tBODY")
	for _, m := range page.Items {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", m.CreatedAt, m.Kind, m.Provenance.Label, m.Body)
	}
	return tw.Flush()
}

func cmdSay(args []string, opts globalOpts, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("say", flag.ContinueOnError)
	fs.SetOutput(stderr)
	linkID := fs.String("link", "", "Link UUID (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *linkID == "" || fs.NArg() < 1 {
		return fmt.Errorf("usage: spotter say --link UUID <message...>")
	}
	body := strings.Join(fs.Args(), " ")
	raw, err := doAPI(opts, http.MethodPost, "/v1/links/"+url.PathEscape(*linkID)+"/messages", map[string]any{
		"id":   newUUIDv4(),
		"body": body,
	})
	if err != nil {
		return err
	}
	if opts.jsonOutput {
		return writeRawJSON(stdout, raw)
	}
	fmt.Fprintf(stdout, "Message sent to link %s\n", *linkID)
	return nil
}

func cmdMeeting(args []string, opts globalOpts, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: spotter meeting <request|list|schedule|decline|cancel> [args]")
	}
	switch args[0] {
	case "request":
		fs := flag.NewFlagSet("meeting request", flag.ContinueOnError)
		fs.SetOutput(stderr)
		linkID := fs.String("link", "", "Link UUID (required)")
		note := fs.String("note", "", "Optional note")
		times := fs.String("times", "", "Preferred times")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *linkID == "" {
			return fmt.Errorf("usage: spotter meeting request --link UUID [--note TEXT] [--times TEXT]")
		}
		raw, err := doAPI(opts, http.MethodPost, "/v1/links/"+url.PathEscape(*linkID)+"/meetings", map[string]any{
			"note":            *note,
			"preferred_times": *times,
		})
		if err != nil {
			return err
		}
		if opts.jsonOutput {
			return writeRawJSON(stdout, raw)
		}
		var m struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		}
		_ = json.Unmarshal(raw, &m)
		fmt.Fprintf(stdout, "Meeting %s requested (status=%s)\n", m.ID, m.Status)
		return nil

	case "list":
		fs := flag.NewFlagSet("meeting list", flag.ContinueOnError)
		fs.SetOutput(stderr)
		linkID := fs.String("link", "", "Link UUID (required)")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *linkID == "" {
			return fmt.Errorf("usage: spotter meeting list --link UUID")
		}
		raw, err := doAPI(opts, http.MethodGet, "/v1/links/"+url.PathEscape(*linkID)+"/meetings", nil)
		if err != nil {
			return err
		}
		if opts.jsonOutput {
			return writeRawJSON(stdout, raw)
		}
		var page struct {
			Items []struct {
				ID          string  `json:"id"`
				Status      string  `json:"status"`
				ScheduledAt *string `json:"scheduled_at"`
				MeetURL     *string `json:"meet_url"`
			} `json:"items"`
		}
		_ = json.Unmarshal(raw, &page)
		tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tSTATUS\tSCHEDULED_AT\tMEET_URL")
		for _, m := range page.Items {
			at, u := "-", "-"
			if m.ScheduledAt != nil {
				at = *m.ScheduledAt
			}
			if m.MeetURL != nil {
				u = *m.MeetURL
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", m.ID, m.Status, at, u)
		}
		return tw.Flush()

	case "schedule":
		fs := flag.NewFlagSet("meeting schedule", flag.ContinueOnError)
		fs.SetOutput(stderr)
		at := fs.String("at", "", "Scheduled time in RFC3339 UTC")
		meetURL := fs.String("url", "", "Google Meet URL (https://meet.google.com/...)")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 || *at == "" || *meetURL == "" {
			return fmt.Errorf("usage: spotter meeting schedule --at RFC3339 --url https://meet.google.com/... <meeting-id>")
		}
		raw, err := doAPI(opts, http.MethodPatch, "/v1/meetings/"+url.PathEscape(fs.Arg(0)), map[string]any{
			"action":       "schedule",
			"scheduled_at": *at,
			"meet_url":     *meetURL,
		})
		if err != nil {
			return err
		}
		if opts.jsonOutput {
			return writeRawJSON(stdout, raw)
		}
		fmt.Fprintf(stdout, "Meeting %s scheduled\n", fs.Arg(0))
		return nil

	case "decline":
		fs := flag.NewFlagSet("meeting decline", flag.ContinueOnError)
		fs.SetOutput(stderr)
		note := fs.String("note", "", "Decline reason (required)")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 || *note == "" {
			return fmt.Errorf("usage: spotter meeting decline --note TEXT <meeting-id>")
		}
		raw, err := doAPI(opts, http.MethodPatch, "/v1/meetings/"+url.PathEscape(fs.Arg(0)), map[string]any{
			"action": "decline",
			"note":   *note,
		})
		if err != nil {
			return err
		}
		if opts.jsonOutput {
			return writeRawJSON(stdout, raw)
		}
		fmt.Fprintf(stdout, "Meeting %s declined\n", fs.Arg(0))
		return nil

	case "cancel":
		if len(args) != 2 {
			return fmt.Errorf("usage: spotter meeting cancel <meeting-id>")
		}
		raw, err := doAPI(opts, http.MethodPatch, "/v1/meetings/"+url.PathEscape(args[1]), map[string]any{
			"action": "cancel",
		})
		if err != nil {
			return err
		}
		if opts.jsonOutput {
			return writeRawJSON(stdout, raw)
		}
		fmt.Fprintf(stdout, "Meeting %s cancelled\n", args[1])
		return nil

	default:
		return fmt.Errorf("unknown meeting subcommand %q", args[0])
	}
}
