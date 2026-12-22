package main

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
)

type stringSliceFlag []string

func (s *stringSliceFlag) String() string { return strings.Join(*s, ",") }
func (s *stringSliceFlag) Set(v string) error {
	*s = append(*s, v)
	return nil
}

func newUUIDv4() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func cmdSessions(args []string, opts globalOpts, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("sessions", flag.ContinueOnError)
	fs.SetOutput(stderr)
	linkID := fs.String("link", "", "coaching link UUID (coach side)")
	status := fs.String("status", "", "filter by status: queued, completed, skipped")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if *linkID != "" {
		path := "/v1/links/" + *linkID + "/sessions"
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
		var list struct {
			Items []struct {
				ID         string  `json:"id"`
				Position   int     `json:"position"`
				Title      string  `json:"title"`
				Status     string  `json:"status"`
				Visibility *string `json:"visibility"`
			} `json:"items"`
		}
		if err := json.Unmarshal(raw, &list); err != nil {
			return err
		}
		tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "POS\tID\tTITLE\tSTATUS\tVISIBILITY")
		for _, s := range list.Items {
			vis := "-"
			if s.Visibility != nil {
				vis = *s.Visibility
			}
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\n", s.Position, s.ID, s.Title, s.Status, vis)
		}
		return tw.Flush()
	}

	raw, err := doAPI(opts, http.MethodGet, "/v1/me/sessions", nil)
	if err != nil {
		return err
	}
	if opts.jsonOutput {
		return writeRawJSON(stdout, raw)
	}
	var res struct {
		Sessions []struct {
			ID       string `json:"id"`
			Position int    `json:"position"`
			Title    string `json:"title"`
			Status   string `json:"status"`
		} `json:"sessions"`
		NextRevealAt *string `json:"next_reveal_at"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return err
	}
	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "POS\tID\tTITLE\tSTATUS")
	for _, s := range res.Sessions {
		fmt.Fprintf(tw, "%d\t%s\t%s\t%s\n", s.Position, s.ID, s.Title, s.Status)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	if res.NextRevealAt != nil {
		fmt.Fprintf(stdout, "Next reveal at: %s\n", *res.NextRevealAt)
	}
	return nil
}

func cmdSessionCreate(args []string, opts globalOpts, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("session create", flag.ContinueOnError)
	fs.SetOutput(stderr)
	linkID := fs.String("link", "", "coaching link UUID")
	title := fs.String("title", "", "session title")
	notes := fs.String("notes", "", "session notes")
	var exFlags stringSliceFlag
	fs.Var(&exFlags, "exercise", "exercise spec <exercise-id>:<sets>x<reps>[@<kg>] (repeatable)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *linkID == "" || *title == "" {
		return errors.New("usage: spotter session-create --link <id> --title <title> [--exercise <ex-id>:<sets>x<reps>[@<kg>]]")
	}

	var exs []map[string]any
	for _, spec := range exFlags {
		ex, err := parsePlanExerciseFlag(spec)
		if err != nil {
			return err
		}
		exs = append(exs, ex)
	}
	raw, err := doAPI(opts, http.MethodPost, "/v1/links/"+*linkID+"/sessions", map[string]any{
		"title":     *title,
		"notes":     *notes,
		"exercises": exs,
	})
	if err != nil {
		return err
	}
	if opts.jsonOutput {
		return writeRawJSON(stdout, raw)
	}
	var created struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	}
	if err := json.Unmarshal(raw, &created); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Created session %q (id=%s)\n", created.Title, created.ID)
	return nil
}

func parsePlanExerciseFlag(spec string) (map[string]any, error) {
	parts := strings.SplitN(spec, ":", 2)
	if len(parts) != 2 {
		return nil, fmt.Errorf("invalid --exercise %q: expected <exercise-id>:<sets>x<reps>[@<kg>]", spec)
	}
	exID := parts[0]
	rest := parts[1]
	var weight *float64
	if atIdx := strings.Index(rest, "@"); atIdx >= 0 {
		w, err := strconv.ParseFloat(rest[atIdx+1:], 64)
		if err != nil {
			return nil, fmt.Errorf("invalid weight in %q: %w", spec, err)
		}
		weight = &w
		rest = rest[:atIdx]
	}
	sr := strings.SplitN(rest, "x", 2)
	if len(sr) != 2 {
		return nil, fmt.Errorf("invalid sets/reps in %q: expected <sets>x<reps>", spec)
	}
	sets, err := strconv.Atoi(sr[0])
	if err != nil {
		return nil, fmt.Errorf("invalid sets in %q: %w", spec, err)
	}
	m := map[string]any{
		"exercise_id": exID,
		"target_sets": sets,
		"target_reps": sr[1],
	}
	if weight != nil {
		m["target_weight_kg"] = *weight
	}
	return m, nil
}

func cmdLog(args []string, opts globalOpts, stdout, stderr io.Writer) error {
	if len(args) < 1 {
		return errors.New("usage: spotter log <session-id> [--set <exercise-id>:<reps>x<kg>] [--notes <text>]")
	}
	sessionID := args[0]
	fs := flag.NewFlagSet("log", flag.ContinueOnError)
	fs.SetOutput(stderr)
	notes := fs.String("notes", "", "session log notes")
	completedAt := fs.String("completed-at", "", "RFC3339 UTC timestamp (defaults to server /v1/time)")
	var setFlags stringSliceFlag
	fs.Var(&setFlags, "set", "set spec <exercise-id>:<reps>x<kg> (repeatable)")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}

	ts := *completedAt
	if ts == "" {
		rawTime, err := doAPI(opts, http.MethodGet, "/v1/time", nil)
		if err != nil {
			return err
		}
		var tResp struct {
			Now string `json:"now"`
		}
		if err := json.Unmarshal(rawTime, &tResp); err != nil {
			return err
		}
		ts = tResp.Now
	} else if _, err := time.Parse(time.RFC3339, ts); err != nil {
		return fmt.Errorf("invalid --completed-at: %w", err)
	}

	counts := map[string]int{}
	sets := make([]map[string]any, 0, len(setFlags))
	for _, spec := range setFlags {
		parts := strings.SplitN(spec, ":", 2)
		if len(parts) != 2 {
			return fmt.Errorf("invalid --set %q: expected <exercise-id>:<reps>x<kg>", spec)
		}
		rx := strings.SplitN(parts[1], "x", 2)
		if len(rx) != 2 {
			return fmt.Errorf("invalid --set %q: expected <reps>x<kg>", spec)
		}
		reps, err := strconv.Atoi(rx[0])
		if err != nil {
			return fmt.Errorf("invalid reps in %q: %w", spec, err)
		}
		kg, err := strconv.ParseFloat(rx[1], 64)
		if err != nil {
			return fmt.Errorf("invalid weight in %q: %w", spec, err)
		}
		counts[parts[0]]++
		sets = append(sets, map[string]any{
			"id":          newUUIDv4(),
			"exercise_id": parts[0],
			"set_number":  counts[parts[0]],
			"reps":        reps,
			"weight_kg":   kg,
		})
	}

	raw, err := doAPI(opts, http.MethodPost, "/v1/sessions/"+sessionID+"/log", map[string]any{
		"id":           newUUIDv4(),
		"completed_at": ts,
		"notes":        *notes,
		"sets":         sets,
	})
	if err != nil {
		return err
	}
	if opts.jsonOutput {
		return writeRawJSON(stdout, raw)
	}
	var logResp struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &logResp); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Logged session %s (log_id=%s)\n", sessionID, logResp.ID)
	return nil
}

func cmdSkip(args []string, opts globalOpts, stdout, stderr io.Writer) error {
	if len(args) < 1 {
		return errors.New("usage: spotter skip <session-id> [--reason <text>]")
	}
	sessionID := args[0]
	fs := flag.NewFlagSet("skip", flag.ContinueOnError)
	fs.SetOutput(stderr)
	reason := fs.String("reason", "", "skip reason")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	raw, err := doAPI(opts, http.MethodPost, "/v1/sessions/"+sessionID+"/skip", map[string]string{"reason": *reason})
	if err != nil {
		return err
	}
	if opts.jsonOutput {
		return writeRawJSON(stdout, raw)
	}
	fmt.Fprintf(stdout, "Skipped session %s\n", sessionID)
	return nil
}

func cmdCheckIn(args []string, opts globalOpts, stdout, stderr io.Writer) error {
	if len(args) < 1 {
		return errors.New("usage: spotter checkin <session-log-id> --effort <1-10> --feeling <1-5> [--pain <area1,area2>] [--note <text>]")
	}
	logID := args[0]
	fs := flag.NewFlagSet("checkin", flag.ContinueOnError)
	fs.SetOutput(stderr)
	effort := fs.Int("effort", 0, "effort 1..10")
	feeling := fs.Int("feeling", 0, "feeling 1..5")
	painCSV := fs.String("pain", "", "comma-separated pain areas (sets pain=true)")
	note := fs.String("note", "", "optional note")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}

	var areas []string
	pain := false
	if strings.TrimSpace(*painCSV) != "" {
		pain = true
		for _, p := range strings.Split(*painCSV, ",") {
			if t := strings.TrimSpace(p); t != "" {
				areas = append(areas, t)
			}
		}
	}

	raw, err := doAPI(opts, http.MethodPost, "/v1/session-logs/"+logID+"/check-in", map[string]any{
		"id":         newUUIDv4(),
		"effort":     *effort,
		"feeling":    *feeling,
		"pain":       pain,
		"pain_areas": areas,
		"note":       *note,
	})
	if err != nil {
		return err
	}
	if opts.jsonOutput {
		return writeRawJSON(stdout, raw)
	}
	fmt.Fprintf(stdout, "Submitted check-in for log %s\n", logID)
	return nil
}

func cmdProfile(args []string, opts globalOpts, stdout, stderr io.Writer) error {
	if len(args) > 0 && args[0] == "update" {
		fs := flag.NewFlagSet("profile update", flag.ContinueOnError)
		fs.SetOutput(stderr)
		linkID := fs.String("link", "", "coaching link UUID")
		baseVersion := fs.Int("base-version", -1, "expected current profile version")
		goals := fs.String("goals", "", "goals text")
		injuries := fs.String("injuries", "", "injuries text")
		equipment := fs.String("equipment", "", "equipment text")
		schedule := fs.String("schedule", "", "schedule text")
		preferences := fs.String("preferences", "", "preferences text")
		summary := fs.String("summary", "", "coach summary text")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *linkID == "" || *baseVersion < 0 {
			return errors.New("usage: spotter profile update --link <id> --base-version <n> [--goals ...] [--summary ...]")
		}
		body := map[string]any{"base_version": *baseVersion}
		fs.Visit(func(f *flag.Flag) {
			switch f.Name {
			case "goals":
				body["goals"] = *goals
			case "injuries":
				body["injuries"] = *injuries
			case "equipment":
				body["equipment"] = *equipment
			case "schedule":
				body["schedule"] = *schedule
			case "preferences":
				body["preferences"] = *preferences
			case "summary":
				body["summary"] = *summary
			}
		})
		raw, err := doAPI(opts, http.MethodPatch, "/v1/links/"+*linkID+"/profile", body)
		if err != nil {
			return err
		}
		if opts.jsonOutput {
			return writeRawJSON(stdout, raw)
		}
		var pv struct {
			Version int `json:"version"`
		}
		if err := json.Unmarshal(raw, &pv); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Updated profile to version %d\n", pv.Version)
		return nil
	}

	fs := flag.NewFlagSet("profile", flag.ContinueOnError)
	fs.SetOutput(stderr)
	linkID := fs.String("link", "", "coaching link UUID")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *linkID == "" {
		return errors.New("usage: spotter profile --link <id>")
	}
	raw, err := doAPI(opts, http.MethodGet, "/v1/links/"+*linkID+"/profile", nil)
	if err != nil {
		return err
	}
	if opts.jsonOutput {
		return writeRawJSON(stdout, raw)
	}
	var pv struct {
		Version    int    `json:"version"`
		Goals      string `json:"goals"`
		Injuries   string `json:"injuries"`
		Summary    string `json:"summary"`
		Provenance struct {
			Label string `json:"label"`
		} `json:"provenance"`
	}
	if err := json.Unmarshal(raw, &pv); err != nil {
		return err
	}
	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintf(tw, "VERSION\t%d\n", pv.Version)
	fmt.Fprintf(tw, "GOALS\t%s\n", pv.Goals)
	fmt.Fprintf(tw, "INJURIES\t%s\n", pv.Injuries)
	fmt.Fprintf(tw, "SUMMARY\t%s\n", pv.Summary)
	fmt.Fprintf(tw, "AUTHOR\t%s\n", pv.Provenance.Label)
	return tw.Flush()
}
