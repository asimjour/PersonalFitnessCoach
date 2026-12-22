package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
)

type cliConfig struct {
	ActiveProfile string             `json:"active_profile"`
	Profiles      map[string]profile `json:"profiles"`
}

type profile struct {
	APIURL string `json:"api_url"`
	Token  string `json:"token"`
}

type globalOpts struct {
	profile    string
	apiURL     string
	jsonOutput bool
}

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("spotter", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var opts globalOpts
	fs.StringVar(&opts.profile, "profile", "", "profile name from config")
	fs.StringVar(&opts.apiURL, "api", "", "override API base URL")
	fs.BoolVar(&opts.jsonOutput, "json", false, "print raw JSON response")

	if err := fs.Parse(args); err != nil {
		return err
	}
	rest := fs.Args()
	if len(rest) == 0 {
		printUsage(stderr)
		return errors.New("missing command")
	}

	switch rest[0] {
	case "login":
		return cmdLogin(rest[1:], opts, stdout, stderr)
	case "me":
		return cmdMe(opts, stdout)
	case "coaches":
		return cmdCoaches(opts, stdout)
	case "pick-coach":
		return cmdPickCoach(rest[1:], opts, stdout, stderr)
	case "clients":
		return cmdClients(opts, stdout)
	case "exercises":
		return cmdExercises(rest[1:], opts, stdout, stderr)
	case "clock":
		return cmdClock(rest[1:], opts, stdout, stderr)
	case "events":
		return cmdEvents(rest[1:], opts, stdout, stderr)
	case "sessions":
		return cmdSessions(rest[1:], opts, stdout, stderr)
	case "session-create":
		return cmdSessionCreate(rest[1:], opts, stdout, stderr)
	case "log":
		return cmdLog(rest[1:], opts, stdout, stderr)
	case "skip":
		return cmdSkip(rest[1:], opts, stdout, stderr)
	case "checkin":
		return cmdCheckIn(rest[1:], opts, stdout, stderr)
	case "profile":
		return cmdProfile(rest[1:], opts, stdout, stderr)
	case "drafts":
		return cmdDrafts(rest[1:], opts, stdout, stderr)
	case "approve":
		return cmdApprove(rest[1:], opts, stdout, stderr)
	case "reject":
		return cmdReject(rest[1:], opts, stdout, stderr)
	case "escalations":
		return cmdEscalations(rest[1:], opts, stdout, stderr)
	case "upload":
		return cmdUpload(rest[1:], opts, stdout, stderr)
	case "thread":
		return cmdThread(rest[1:], opts, stdout, stderr)
	case "comment":
		return cmdComment(rest[1:], opts, stdout, stderr)
	case "messages":
		return cmdMessages(rest[1:], opts, stdout, stderr)
	case "say":
		return cmdSay(rest[1:], opts, stdout, stderr)
	case "meeting":
		return cmdMeeting(rest[1:], opts, stdout, stderr)
	case "briefing":
		return cmdBriefing(rest[1:], opts, stdout, stderr)
	case "seed-demo":
		return cmdSeedDemo(rest[1:], opts, stdout, stderr)
	case "admin":
		return cmdAdmin(rest[1:], opts, stdout, stderr)
	default:
		printUsage(stderr)
		return fmt.Errorf("unknown command %q", rest[0])
	}
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage: spotter [--profile NAME] [--api URL] [--json] <command> [args]")
	fmt.Fprintln(w, "Commands: login, me, coaches, pick-coach, clients, exercises, sessions, session-create, log, skip, checkin, profile, drafts, approve, reject, escalations, upload, thread, comment, messages, say, meeting, briefing, seed-demo, events, clock, admin")
}

func configPath() (string, error) {
	if override := strings.TrimSpace(os.Getenv("SPOTTER_CONFIG")); override != "" {
		return override, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home dir: %w", err)
	}
	return filepath.Join(home, ".spotter", "config.json"), nil
}

func loadConfig() (cliConfig, error) {
	p, err := configPath()
	if err != nil {
		return cliConfig{}, err
	}
	data, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cliConfig{Profiles: map[string]profile{}}, nil
		}
		return cliConfig{}, fmt.Errorf("read config %s: %w", p, err)
	}
	var cfg cliConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return cliConfig{}, fmt.Errorf("parse config %s: %w", p, err)
	}
	if cfg.Profiles == nil {
		cfg.Profiles = map[string]profile{}
	}
	return cfg, nil
}

func saveConfig(cfg cliConfig) error {
	p, err := configPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	if err := os.WriteFile(p, data, 0o600); err != nil {
		return fmt.Errorf("write config %s: %w", p, err)
	}
	return nil
}

func resolveProfile(opts globalOpts) (profile, error) {
	cfg, err := loadConfig()
	if err != nil {
		return profile{}, err
	}
	name := opts.profile
	if name == "" {
		name = cfg.ActiveProfile
	}
	prof, ok := cfg.Profiles[name]
	if !ok {
		return profile{}, fmt.Errorf("profile %q not found; run 'spotter login'", name)
	}
	if opts.apiURL != "" {
		prof.APIURL = strings.TrimRight(opts.apiURL, "/")
	}
	if prof.APIURL == "" {
		prof.APIURL = "http://localhost:8080"
	}
	return prof, nil
}

func doAPI(opts globalOpts, method, path string, body any) ([]byte, error) {
	prof, err := resolveProfile(opts)
	if err != nil {
		return nil, err
	}
	var reqBody io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("marshal request: %w", err)
		}
		reqBody = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, strings.TrimRight(prof.APIURL, "/")+path, reqBody)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if prof.Token != "" {
		req.Header.Set("Authorization", "Bearer "+prof.Token)
	}

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode >= 400 {
		var errResp struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(respBytes, &errResp) == nil && errResp.Error.Code != "" {
			return nil, fmt.Errorf("HTTP %d (%s): %s", resp.StatusCode, errResp.Error.Code, errResp.Error.Message)
		}
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}
	return respBytes, nil
}

func writeRawJSON(w io.Writer, raw []byte) error {
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, raw, "", "  "); err != nil {
		_, err = fmt.Fprintln(w, string(raw))
		return err
	}
	_, err := fmt.Fprintln(w, pretty.String())
	return err
}

func cmdLogin(args []string, opts globalOpts, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("login", flag.ContinueOnError)
	fs.SetOutput(stderr)
	profName := fs.String("profile", "default", "profile name")
	apiURL := fs.String("api", "http://localhost:8080", "API base URL")
	devUID := fs.String("dev-uid", "", "dev auth firebase UID")
	email := fs.String("email", "", "dev auth email")
	name := fs.String("name", "", "optional dev auth display name")
	apiKey := fs.String("api-key", "", "agent API key (spk_...)")
	fbToken := fs.String("firebase-token", "", "Firebase ID token")
	if err := fs.Parse(args); err != nil {
		return err
	}

	var token string
	switch {
	case *apiKey != "":
		token = *apiKey
	case *fbToken != "":
		token = *fbToken
	case *devUID != "" && *email != "":
		token = fmt.Sprintf("dev:%s:%s", *devUID, *email)
		if *name != "" {
			token += ":" + *name
		}
	default:
		return errors.New("specify (--dev-uid and --email), --api-key, or --firebase-token")
	}

	baseURL := strings.TrimRight(*apiURL, "/")
	if opts.apiURL != "" {
		baseURL = strings.TrimRight(opts.apiURL, "/")
	}

	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	cfg.ActiveProfile = *profName
	cfg.Profiles[*profName] = profile{APIURL: baseURL, Token: token}
	if err := saveConfig(cfg); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Saved profile %q (%s)\n", *profName, baseURL)
	return nil
}

func cmdMe(opts globalOpts, stdout io.Writer) error {
	raw, err := doAPI(opts, http.MethodGet, "/v1/me", nil)
	if err != nil {
		return err
	}
	if opts.jsonOutput {
		return writeRawJSON(stdout, raw)
	}
	var me struct {
		Actor struct {
			ID          string `json:"id"`
			Kind        string `json:"kind"`
			Role        string `json:"role"`
			DisplayName string `json:"display_name"`
			Email       string `json:"email"`
		} `json:"actor"`
		Link *struct {
			ID    string `json:"id"`
			Coach struct {
				DisplayName string `json:"display_name"`
				Kind        string `json:"kind"`
			} `json:"coach"`
		} `json:"link"`
	}
	if err := json.Unmarshal(raw, &me); err != nil {
		return err
	}
	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintf(tw, "ID\t%s\n", me.Actor.ID)
	fmt.Fprintf(tw, "NAME\t%s\n", me.Actor.DisplayName)
	fmt.Fprintf(tw, "KIND\t%s\n", me.Actor.Kind)
	fmt.Fprintf(tw, "ROLE\t%s\n", me.Actor.Role)
	if me.Actor.Email != "" {
		fmt.Fprintf(tw, "EMAIL\t%s\n", me.Actor.Email)
	}
	if me.Link != nil {
		fmt.Fprintf(tw, "COACH\t%s (%s) [link %s]\n", me.Link.Coach.DisplayName, me.Link.Coach.Kind, me.Link.ID)
	}
	return tw.Flush()
}

func cmdCoaches(opts globalOpts, stdout io.Writer) error {
	raw, err := doAPI(opts, http.MethodGet, "/v1/coaches", nil)
	if err != nil {
		return err
	}
	if opts.jsonOutput {
		return writeRawJSON(stdout, raw)
	}
	var page struct {
		Items []struct {
			ID            string `json:"id"`
			Kind          string `json:"kind"`
			DisplayName   string `json:"display_name"`
			ActiveClients int    `json:"active_clients"`
			MaxClients    int    `json:"max_clients"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &page); err != nil {
		return err
	}
	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tNAME\tKIND\tCLIENTS")
	for _, c := range page.Items {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%d/%d\n", c.ID, c.DisplayName, c.Kind, c.ActiveClients, c.MaxClients)
	}
	return tw.Flush()
}

func cmdPickCoach(args []string, opts globalOpts, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("pick-coach", flag.ContinueOnError)
	fs.SetOutput(stderr)
	auto := fs.Bool("auto", false, "auto-assign an eligible coach")
	if err := fs.Parse(args); err != nil {
		return err
	}
	body := map[string]any{}
	if *auto {
		body["auto"] = true
	} else if fs.NArg() == 1 {
		body["coach_id"] = fs.Arg(0)
	} else {
		return errors.New("usage: spotter pick-coach <coach-id> | --auto")
	}

	raw, err := doAPI(opts, http.MethodPost, "/v1/me/coach", body)
	if err != nil {
		return err
	}
	if opts.jsonOutput {
		return writeRawJSON(stdout, raw)
	}
	var link struct {
		ID    string `json:"id"`
		Coach struct {
			DisplayName string `json:"display_name"`
			Kind        string `json:"kind"`
		} `json:"coach"`
	}
	if err := json.Unmarshal(raw, &link); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Linked to coach %s (%s), link_id=%s\n", link.Coach.DisplayName, link.Coach.Kind, link.ID)
	return nil
}

func cmdClients(opts globalOpts, stdout io.Writer) error {
	raw, err := doAPI(opts, http.MethodGet, "/v1/clients", nil)
	if err != nil {
		return err
	}
	if opts.jsonOutput {
		return writeRawJSON(stdout, raw)
	}
	var page struct {
		Items []struct {
			LinkID string `json:"link_id"`
			Client struct {
				DisplayName string `json:"display_name"`
				Email       string `json:"email"`
			} `json:"client"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &page); err != nil {
		return err
	}
	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "LINK_ID\tCLIENT\tEMAIL")
	for _, item := range page.Items {
		fmt.Fprintf(tw, "%s\t%s\t%s\n", item.LinkID, item.Client.DisplayName, item.Client.Email)
	}
	return tw.Flush()
}

func cmdExercises(args []string, opts globalOpts, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("exercises", flag.ContinueOnError)
	fs.SetOutput(stderr)
	q := fs.String("q", "", "search query")
	if err := fs.Parse(args); err != nil {
		return err
	}
	path := "/v1/exercises"
	if *q != "" {
		path += "?q=" + url.QueryEscape(*q)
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
			ID          string `json:"id"`
			Name        string `json:"name"`
			MuscleGroup string `json:"muscle_group"`
			Equipment   string `json:"equipment"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &page); err != nil {
		return err
	}
	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tNAME\tMUSCLE\tEQUIPMENT")
	for _, ex := range page.Items {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", ex.ID, ex.Name, ex.MuscleGroup, ex.Equipment)
	}
	return tw.Flush()
}

func cmdClock(args []string, opts globalOpts, stdout, stderr io.Writer) error {
	if len(args) != 2 || args[0] != "advance" {
		return errors.New("usage: spotter clock advance <duration|seconds>")
	}
	var secs int64
	if n, err := strconv.ParseInt(args[1], 10, 64); err == nil {
		secs = n
	} else {
		d, err := time.ParseDuration(args[1])
		if err != nil {
			return fmt.Errorf("invalid duration %q: %w", args[1], err)
		}
		secs = int64(d.Seconds())
	}
	raw, err := doAPI(opts, http.MethodPost, "/v1/admin/clock/advance", map[string]int64{"seconds": secs})
	if err != nil {
		return err
	}
	if opts.jsonOutput {
		return writeRawJSON(stdout, raw)
	}
	var resp struct {
		Now string `json:"now"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Server clock is now %s\n", resp.Now)
	return nil
}

func cmdEvents(args []string, opts globalOpts, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("events", flag.ContinueOnError)
	fs.SetOutput(stderr)
	follow := fs.Bool("follow", false, "poll continuously for new events")
	after := fs.String("after", "", "cursor to resume from")
	types := fs.String("types", "", "comma-separated event types filter")
	linkID := fs.String("link", "", "filter by coaching link UUID")
	limit := fs.Int("limit", 100, "page size (max 500)")
	interval := fs.Duration("interval", 2*time.Second, "poll interval for --follow")
	if err := fs.Parse(args); err != nil {
		return err
	}

	cursor := *after
	for {
		q := url.Values{}
		if cursor != "" {
			q.Set("after", cursor)
		}
		if *types != "" {
			q.Set("types", *types)
		}
		if *linkID != "" {
			q.Set("link_id", *linkID)
		}
		if *limit > 0 {
			q.Set("limit", strconv.Itoa(*limit))
		}
		path := "/v1/events"
		if enc := q.Encode(); enc != "" {
			path += "?" + enc
		}

		raw, err := doAPI(opts, http.MethodGet, path, nil)
		if err != nil {
			return err
		}

		var page struct {
			Events []struct {
				ID         int64           `json:"id"`
				Type       string          `json:"type"`
				OccurredAt string          `json:"occurred_at"`
				LinkID     *string         `json:"link_id"`
				Payload    json.RawMessage `json:"payload"`
			} `json:"events"`
			NextCursor string `json:"next_cursor"`
		}
		if err := json.Unmarshal(raw, &page); err != nil {
			return err
		}

		if opts.jsonOutput {
			if !*follow || len(page.Events) > 0 {
				if err := writeRawJSON(stdout, raw); err != nil {
					return err
				}
			}
		} else if len(page.Events) > 0 {
			tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
			if !*follow {
				fmt.Fprintln(tw, "ID\tTIME\tTYPE\tLINK\tPAYLOAD")
			}
			for _, ev := range page.Events {
				linkStr := "-"
				if ev.LinkID != nil {
					linkStr = *ev.LinkID
				}
				fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\n", ev.ID, ev.OccurredAt, ev.Type, linkStr, string(ev.Payload))
			}
			if err := tw.Flush(); err != nil {
				return err
			}
		}

		cursor = page.NextCursor
		if !*follow {
			return nil
		}
		time.Sleep(*interval)
	}
}

func cmdAdmin(args []string, opts globalOpts, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: spotter admin <actors|make-coach|create-agent|set-supervisor|link-assistant>")
	}
	switch args[0] {
	case "actors":
		fs := flag.NewFlagSet("admin actors", flag.ContinueOnError)
		fs.SetOutput(stderr)
		role := fs.String("role", "", "filter by role")
		kind := fs.String("kind", "", "filter by kind")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		q := url.Values{}
		if *role != "" {
			q.Set("role", *role)
		}
		if *kind != "" {
			q.Set("kind", *kind)
		}
		path := "/v1/admin/actors"
		if enc := q.Encode(); enc != "" {
			path += "?" + enc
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
				ID          string `json:"id"`
				Kind        string `json:"kind"`
				Role        string `json:"role"`
				DisplayName string `json:"display_name"`
				Email       string `json:"email"`
			} `json:"items"`
		}
		if err := json.Unmarshal(raw, &page); err != nil {
			return err
		}
		tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tNAME\tKIND\tROLE\tEMAIL")
		for _, a := range page.Items {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", a.ID, a.DisplayName, a.Kind, a.Role, a.Email)
		}
		return tw.Flush()

	case "make-coach":
		if len(args) != 2 {
			return errors.New("usage: spotter admin make-coach <actor-id-or-email>")
		}
		targetID := args[1]
		if strings.Contains(targetID, "@") {
			found, err := findActorIDByEmail(opts, targetID)
			if err != nil {
				return err
			}
			targetID = found
		}
		raw, err := doAPI(opts, http.MethodPost, "/v1/admin/actors/"+targetID+"/role", map[string]string{"role": "coach"})
		if err != nil {
			return err
		}
		if opts.jsonOutput {
			return writeRawJSON(stdout, raw)
		}
		fmt.Fprintf(stdout, "Promoted actor %s to coach\n", targetID)
		return nil

	case "create-agent":
		fs := flag.NewFlagSet("admin create-agent", flag.ContinueOnError)
		fs.SetOutput(stderr)
		name := fs.String("name", "", "agent display name")
		role := fs.String("role", "coach", "agent role: coach or none")
		bio := fs.String("bio", "", "coach bio")
		specs := fs.String("specialties", "", "comma-separated specialties")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *name == "" {
			return errors.New("--name is required")
		}
		body := map[string]any{
			"display_name": *name,
			"role":         *role,
		}
		if *bio != "" {
			body["bio"] = *bio
		}
		if *specs != "" {
			var list []string
			for _, s := range strings.Split(*specs, ",") {
				if trimmed := strings.TrimSpace(s); trimmed != "" {
					list = append(list, trimmed)
				}
			}
			body["specialties"] = list
		}
		raw, err := doAPI(opts, http.MethodPost, "/v1/admin/agents", body)
		if err != nil {
			return err
		}
		if opts.jsonOutput {
			return writeRawJSON(stdout, raw)
		}
		var created struct {
			Actor struct {
				ID          string `json:"id"`
				DisplayName string `json:"display_name"`
				Role        string `json:"role"`
			} `json:"actor"`
			APIKey struct {
				ID     string `json:"id"`
				Prefix string `json:"prefix"`
				Key    string `json:"key"`
			} `json:"api_key"`
		}
		if err := json.Unmarshal(raw, &created); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Created agent %s (id=%s, role=%s)\nAPI Key (shown once): %s\n",
			created.Actor.DisplayName, created.Actor.ID, created.Actor.Role, created.APIKey.Key)
		return nil

	case "set-supervisor":
		if len(args) != 3 {
			return errors.New("usage: spotter admin set-supervisor <ai-coach-id> <supervisor-id>")
		}
		raw, err := doAPI(opts, http.MethodPut, "/v1/admin/coaches/"+args[1]+"/supervisor", map[string]string{
			"supervisor_id": args[2],
		})
		if err != nil {
			return err
		}
		if opts.jsonOutput {
			return writeRawJSON(stdout, raw)
		}
		fmt.Fprintf(stdout, "Assigned supervisor %s to AI coach %s\n", args[2], args[1])
		return nil

	case "link-assistant":
		if len(args) != 3 {
			return errors.New("usage: spotter admin link-assistant <assistant-id> <coach-id>")
		}
		raw, err := doAPI(opts, http.MethodPost, "/v1/admin/assistants", map[string]string{
			"assistant_id": args[1],
			"coach_id":     args[2],
		})
		if err != nil {
			return err
		}
		if opts.jsonOutput {
			return writeRawJSON(stdout, raw)
		}
		fmt.Fprintf(stdout, "Linked assistant %s to coach %s\n", args[1], args[2])
		return nil

	default:
		return fmt.Errorf("unknown admin subcommand %q", args[0])
	}
}

func findActorIDByEmail(opts globalOpts, email string) (string, error) {
	cursor := ""
	for {
		path := "/v1/admin/actors?limit=200"
		if cursor != "" {
			path += "&cursor=" + url.QueryEscape(cursor)
		}
		raw, err := doAPI(opts, http.MethodGet, path, nil)
		if err != nil {
			return "", err
		}
		var page struct {
			Items []struct {
				ID    string `json:"id"`
				Email string `json:"email"`
			} `json:"items"`
			NextCursor *string `json:"next_cursor"`
		}
		if err := json.Unmarshal(raw, &page); err != nil {
			return "", err
		}
		for _, a := range page.Items {
			if strings.EqualFold(a.Email, email) {
				return a.ID, nil
			}
		}
		if page.NextCursor == nil || *page.NextCursor == "" {
			break
		}
		cursor = *page.NextCursor
	}
	return "", fmt.Errorf("no actor found with email %q", email)
}
