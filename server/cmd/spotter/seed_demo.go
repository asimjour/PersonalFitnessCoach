package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
)

var seedNamespace = uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8")

func seedUUID(key string) string {
	return uuid.NewSHA1(seedNamespace, []byte("spotter-demo:"+key)).String()
}

// cmdSeedDemo implements `spotter seed-demo` (docs/spec/07-testing.md §7.5).
// It populates a rich, realistic demo dataset strictly through the HTTP API and is safe to run twice.
func cmdSeedDemo(args []string, opts globalOpts, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("seed-demo", flag.ContinueOnError)
	fs.SetOutput(stderr)
	apiURL := fs.String("api", "", "API base URL (defaults to active profile or http://localhost:8080)")
	adminToken := fs.String("admin-token", "", "Admin Bearer token (defaults to dev admin token)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	baseURL := strings.TrimRight(strings.TrimSpace(*apiURL), "/")
	if baseURL == "" {
		if strings.TrimSpace(opts.apiURL) != "" {
			baseURL = strings.TrimRight(strings.TrimSpace(opts.apiURL), "/")
		} else if p, err := resolveProfile(opts); err == nil && p.APIURL != "" {
			baseURL = strings.TrimRight(strings.TrimSpace(p.APIURL), "/")
		} else {
			baseURL = "http://localhost:8080"
		}
	}

	hc := &http.Client{Timeout: 30 * time.Second}
	call := func(token, method, path string, body any) (int, []byte, error) {
		var r io.Reader
		if body != nil {
			b, err := json.Marshal(body)
			if err != nil {
				return 0, nil, err
			}
			r = bytes.NewReader(b)
		}
		req, err := http.NewRequest(method, baseURL+path, r)
		if err != nil {
			return 0, nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := hc.Do(req)
		if err != nil {
			return 0, nil, err
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(resp.Body)
		return resp.StatusCode, raw, err
	}
	mustCall := func(token, method, path string, body any, out any) int {
		status, raw, err := call(token, method, path, body)
		if err != nil {
			panic(fmt.Errorf("%s %s: %w", method, path, err))
		}
		if status < 200 || status >= 300 {
			panic(fmt.Errorf("%s %s returned %d: %s", method, path, status, strings.TrimSpace(string(raw))))
		}
		if out != nil && len(raw) > 0 {
			if err := json.Unmarshal(raw, out); err != nil {
				panic(fmt.Errorf("decode %s %s: %w", method, path, err))
			}
		}
		return status
	}

	var seedErr error
	defer func() {
		if rec := recover(); rec != nil {
			if e, ok := rec.(error); ok {
				seedErr = e
			} else {
				seedErr = fmt.Errorf("seed-demo failed: %v", rec)
			}
		}
	}()

	devTok := func(uid, email, name string) string {
		return fmt.Sprintf("dev:%s:%s:%s", uid, email, name)
	}

	adminTok := strings.TrimSpace(*adminToken)
	if adminTok == "" {
		adminTok = devTok("admin-amir", "admin@example.com", "Amir")
	}
	saraTok := devTok("coach-sara", "sara@example.com", "Sara")
	omidTok := devTok("coach-omid", "omid@example.com", "Omid")

	// 1. Ensure admin Amir, coaches Sara and Omid exist.
	type meResp struct {
		Actor struct {
			ID          string `json:"id"`
			Role        string `json:"role"`
			DisplayName string `json:"display_name"`
		} `json:"actor"`
	}
	var amirMe, saraMe, omidMe meResp
	mustCall(adminTok, http.MethodGet, "/v1/me", nil, &amirMe)
	mustCall(saraTok, http.MethodGet, "/v1/me", nil, &saraMe)
	mustCall(omidTok, http.MethodGet, "/v1/me", nil, &omidMe)

	if saraMe.Actor.Role != "coach" {
		mustCall(adminTok, http.MethodPost, "/v1/admin/actors/"+saraMe.Actor.ID+"/role", map[string]string{"role": "coach"}, nil)
	}
	if omidMe.Actor.Role != "coach" {
		mustCall(adminTok, http.MethodPost, "/v1/admin/actors/"+omidMe.Actor.ID+"/role", map[string]string{"role": "coach"}, nil)
	}
	mustCall(saraTok, http.MethodPatch, "/v1/coach/profile", map[string]any{
		"bio":               "Strength and movement coach",
		"specialties":       []string{"strength", "mobility"},
		"accepting_clients": true,
		"max_clients":       30,
	}, nil)
	mustCall(omidTok, http.MethodPatch, "/v1/coach/profile", map[string]any{
		"bio":               "Hypertrophy and powerlifting coach",
		"specialties":       []string{"hypertrophy", "powerlifting"},
		"accepting_clients": true,
		"max_clients":       30,
	}, nil)

	// 2. Check existing agents to stay idempotent when run twice.
	var agentList struct {
		Items []struct {
			ID          string `json:"id"`
			DisplayName string `json:"display_name"`
			Role        string `json:"role"`
		} `json:"items"`
	}
	mustCall(adminTok, http.MethodGet, "/v1/admin/actors?kind=agent&limit=200", nil, &agentList)

	var maxID, asstID string
	for _, a := range agentList.Items {
		if a.DisplayName == "Max" && a.Role == "coach" {
			maxID = a.ID
		}
		if a.DisplayName == "Omid Assistant" && a.Role == "none" {
			asstID = a.ID
		}
	}

	var printedKeys []string
	if maxID == "" {
		var created struct {
			Actor  struct{ ID string } `json:"actor"`
			APIKey struct {
				Prefix string `json:"prefix"`
				Key    string `json:"key"`
			} `json:"api_key"`
		}
		mustCall(adminTok, http.MethodPost, "/v1/admin/agents", map[string]any{
			"display_name": "Max",
			"role":         "coach",
			"bio":          "24/7 AI strength coach (supervised by Sara)",
			"specialties":  []string{"strength", "conditioning"},
		}, &created)
		maxID = created.Actor.ID
		printedKeys = append(printedKeys, fmt.Sprintf("Max (AI coach): %s", created.APIKey.Key))
	}
	mustCall(adminTok, http.MethodPut, "/v1/admin/coaches/"+maxID+"/supervisor", map[string]string{
		"supervisor_id": saraMe.Actor.ID,
	}, nil)

	if asstID == "" {
		var created struct {
			Actor  struct{ ID string } `json:"actor"`
			APIKey struct {
				Prefix string `json:"prefix"`
				Key    string `json:"key"`
			} `json:"api_key"`
		}
		mustCall(adminTok, http.MethodPost, "/v1/admin/agents", map[string]any{
			"display_name": "Omid Assistant",
			"role":         "none",
		}, &created)
		asstID = created.Actor.ID
		printedKeys = append(printedKeys, fmt.Sprintf("Omid Assistant: %s", created.APIKey.Key))
	}
	// Link assistant to Omid (idempotent ON CONFLICT DO NOTHING).
	_, _, _ = call(adminTok, http.MethodPost, "/v1/admin/assistants", map[string]string{
		"assistant_id": asstID,
		"coach_id":     omidMe.Actor.ID,
	})

	// 3. Load server time and shared exercises.
	var timeResp struct {
		Now time.Time `json:"now"`
	}
	mustCall(adminTok, http.MethodGet, "/v1/time", nil, &timeResp)
	now := timeResp.Now.UTC()

	var exResp struct {
		Items []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"items"`
	}
	mustCall(saraTok, http.MethodGet, "/v1/exercises?limit=10", nil, &exResp)
	if len(exResp.Items) < 3 {
		return fmt.Errorf("expected at least 3 seeded exercises, found %d", len(exResp.Items))
	}
	ex1, ex2, ex3 := exResp.Items[0].ID, exResp.Items[1].ID, exResp.Items[2].ID

	// 4. Five demo clients linked across Sara, Omid, and Max (supervised by Sara).
	demoClients := []struct {
		uid          string
		email        string
		name         string
		coachID      string
		coachTok     string
		painCheckIn  bool
		includeVideo bool
	}{
		{"demo-maya", "maya@example.com", "Maya", saraMe.Actor.ID, saraTok, true, true},
		{"demo-liam", "liam@example.com", "Liam", saraMe.Actor.ID, saraTok, false, false},
		{"demo-zara", "zara@example.com", "Zara", omidMe.Actor.ID, omidTok, false, false},
		{"demo-noah", "noah@example.com", "Noah", omidMe.Actor.ID, omidTok, false, false},
		{"demo-elena", "elena@example.com", "Elena", maxID, saraTok, false, false}, // Sara is supervisor of Max
	}

	for idx, dc := range demoClients {
		cTok := devTok(dc.uid, dc.email, dc.name)
		mustCall(cTok, http.MethodGet, "/v1/me", nil, nil)

		var link struct {
			ID string `json:"id"`
		}
		mustCall(cTok, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": dc.coachID}, &link)

		// Ensure at least 6 sessions exist on the link (idempotent check).
		var existingSess struct {
			Items []struct {
				ID     string `json:"id"`
				Status string `json:"status"`
			} `json:"items"`
		}
		mustCall(dc.coachTok, http.MethodGet, "/v1/links/"+link.ID+"/sessions", nil, &existingSess)

		if len(existingSess.Items) == 0 {
			for s := 1; s <= 7; s++ {
				w1 := 60.0 + float64(idx*5) + float64(s)*2.5
				w2 := 40.0 + float64(s)*2.0
				mustCall(dc.coachTok, http.MethodPost, "/v1/links/"+link.ID+"/sessions", map[string]any{
					"title": fmt.Sprintf("Demo Week %d — Session %d", (s+1)/2, s),
					"notes": "Focus on controlled tempo and full range of motion",
					"exercises": []map[string]any{
						{"exercise_id": ex1, "target_sets": 3, "target_reps": "5", "target_weight_kg": w1},
						{"exercise_id": ex2, "target_sets": 3, "target_reps": "8", "target_weight_kg": w2},
						{"exercise_id": ex3, "target_sets": 3, "target_reps": "10", "target_weight_kg": 25.0},
					},
				}, nil)
			}
			mustCall(dc.coachTok, http.MethodGet, "/v1/links/"+link.ID+"/sessions", nil, &existingSess)
		}

		// Complete up to 2 sessions with historical completed_at dates (idempotent by deterministic UUIDs).
		completedCount := 0
		for _, s := range existingSess.Items {
			if s.Status == "completed" {
				completedCount++
			}
		}
		if completedCount == 0 && len(existingSess.Items) >= 2 {
			for k := range 2 {
				sessID := existingSess.Items[k].ID
				logID := seedUUID(fmt.Sprintf("%s-log-%d", dc.uid, k+1))
				compAt := now.Add(-time.Duration((2-k)*72) * time.Hour)
				st, _, err := call(cTok, http.MethodPost, "/v1/sessions/"+sessID+"/log", map[string]any{
					"id":           logID,
					"completed_at": compAt.Format(time.RFC3339),
					"notes":        "Completed demo workout",
					"sets": []map[string]any{
						{
							"id":          seedUUID(fmt.Sprintf("%s-set-%d-1", dc.uid, k+1)),
							"exercise_id": ex1,
							"set_number":  1,
							"reps":        5,
							"weight_kg":   60.0 + float64(idx*5+k*5),
							"rpe":         8.0,
						},
						{
							"id":          seedUUID(fmt.Sprintf("%s-set-%d-2", dc.uid, k+1)),
							"exercise_id": ex2,
							"set_number":  1,
							"reps":        8,
							"weight_kg":   42.5 + float64(k*2),
							"rpe":         7.5,
						},
					},
				})
				if err != nil || (st != http.StatusCreated && st != http.StatusOK) {
					return fmt.Errorf("seed log for %s: status=%d err=%v", dc.name, st, err)
				}

				ciBody := map[string]any{
					"id":      seedUUID(fmt.Sprintf("%s-ci-%d", dc.uid, k+1)),
					"effort":  7 + k,
					"feeling": 4,
					"pain":    false,
					"note":    "Felt strong",
				}
				if dc.painCheckIn && k == 1 {
					ciBody["effort"] = 8
					ciBody["feeling"] = 2
					ciBody["pain"] = true
					ciBody["pain_areas"] = []string{"knee_left"}
					ciBody["note"] = "Mild left knee discomfort at the bottom of squats"
				}
				st, _, err = call(cTok, http.MethodPost, "/v1/session-logs/"+logID+"/check-in", ciBody)
				if err != nil || (st != http.StatusCreated && st != http.StatusOK) {
					return fmt.Errorf("seed check-in for %s: status=%d err=%v", dc.name, st, err)
				}
			}
		}

		// Idempotent chat messages (using deterministic UUIDs).
		_, _, _ = call(cTok, http.MethodPost, "/v1/links/"+link.ID+"/messages", map[string]any{
			"id":   seedUUID(dc.uid + "-msg-1"),
			"body": fmt.Sprintf("Hi coach! Excited to start training (%s).", dc.name),
		})
		_, _, _ = call(dc.coachTok, http.MethodPost, "/v1/links/"+link.ID+"/messages", map[string]any{
			"id":   seedUUID(dc.uid + "-msg-2"),
			"body": fmt.Sprintf("Welcome %s! Let's focus on consistency this month.", dc.name),
		})

		// Seed one video thread with a timestamped comment for Maya.
		if dc.includeVideo {
			vidID := seedUUID(dc.uid + "-vid-1")
			clip := []byte("spotter-demo-mp4-clip-bytes")
			st, raw, err := call(cTok, http.MethodPost, "/v1/videos", map[string]any{
				"id":           vidID,
				"content_type": "video/mp4",
				"duration_ms":  15000,
				"size_bytes":   len(clip),
			})
			if err != nil || (st != http.StatusCreated && st != http.StatusOK) {
				return fmt.Errorf("seed video upload: status=%d err=%v", st, err)
			}
			if st == http.StatusCreated {
				var up struct {
					Upload struct {
						URL     string            `json:"url"`
						Method  string            `json:"method"`
						Headers map[string]string `json:"headers"`
					} `json:"upload"`
				}
				_ = json.Unmarshal(raw, &up)
				putReq, _ := http.NewRequest(up.Upload.Method, up.Upload.URL, bytes.NewReader(clip))
				for k, v := range up.Upload.Headers {
					putReq.Header.Set(k, v)
				}
				if putResp, putErr := hc.Do(putReq); putErr == nil {
					putResp.Body.Close()
					if putResp.StatusCode >= 200 && putResp.StatusCode < 300 {
						_, _, _ = call(cTok, http.MethodPost, "/v1/videos/"+url.PathEscape(vidID)+"/complete", nil)
					}
				}
			}

			thID := seedUUID(dc.uid + "-thread-1")
			_, _, _ = call(cTok, http.MethodPost, "/v1/links/"+link.ID+"/video-threads", map[string]any{
				"id":        thID,
				"video_ids": []string{vidID},
				"question":  "How is my squat depth?",
			})
			_, _, _ = call(dc.coachTok, http.MethodPost, "/v1/video-threads/"+thID+"/comments", map[string]any{
				"id":           seedUUID(dc.uid + "-comment-1"),
				"video_id":     vidID,
				"timestamp_ms": 3500,
				"body":         "Great depth! Keep bracing through the sticking point.",
			})
		}
	}

	if seedErr != nil {
		return seedErr
	}

	fmt.Fprintf(stdout, "Demo data seeded against %s\n", baseURL)
	fmt.Fprintln(stdout, "Actors: admin Amir (admin@example.com), coaches Sara & Omid, AI coach Max (supervised by Sara), Omid Assistant, 5 demo clients (Maya, Liam, Zara, Noah, Elena)")
	for _, k := range printedKeys {
		fmt.Fprintf(stdout, "API Key — %s\n", k)
	}
	if len(printedKeys) == 0 {
		fmt.Fprintln(stdout, "(Agents already existed; no duplicate keys created)")
	}
	return nil
}
