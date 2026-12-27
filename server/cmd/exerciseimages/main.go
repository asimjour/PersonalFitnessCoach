// Command exerciseimages is a one-off CLI tool (not part of cmd/api) that matches
// Spotter's 60 shared seed exercises against the wger v2 exercise database,
// verifies CC0 / CC BY / CC BY-SA licences, writes docs/exercise-images/mapping.csv,
// and downloads + resizes accepted images to 800px max JPEG in web/public/exercise-images/.
package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	wgerBaseURL = "https://wger.de/api/v2"
	maxSidePx   = 800
	jpegQuality = 85
)

type seedExercise struct {
	Name        string
	MuscleGroup string
	Equipment   string
	Slug        string
}

type wgerLicense struct {
	ID        int    `json:"id"`
	FullName  string `json:"full_name"`
	ShortName string `json:"short_name"`
	URL       string `json:"url"`
}

type wgerImage struct {
	ID               int      `json:"id"`
	Exercise         int      `json:"exercise"`
	Image            string   `json:"image"`
	IsMain           bool     `json:"is_main"`
	License          int      `json:"license"`
	LicenseAuthor    string   `json:"license_author"`
	LicenseObjectURL string   `json:"license_object_url"`
	AuthorHistory    []string `json:"author_history"`
	IsAIGenerated    bool     `json:"is_ai_generated"`
}

type wgerAlias struct {
	Alias string `json:"alias"`
}

type wgerTranslation struct {
	Name     string      `json:"name"`
	Language int         `json:"language"`
	Aliases  []wgerAlias `json:"aliases"`
}

type wgerEquipment struct {
	Name string `json:"name"`
}

type wgerExerciseInfo struct {
	ID            int               `json:"id"`
	License       wgerLicense       `json:"license"`
	LicenseAuthor string            `json:"license_author"`
	AuthorHistory []string          `json:"author_history"`
	Equipment     []wgerEquipment   `json:"equipment"`
	Translations  []wgerTranslation `json:"translations"`
	Images        []wgerImage       `json:"images"`
}

type pagedResp[T any] struct {
	Count   int     `json:"count"`
	Next    *string `json:"next"`
	Results []T     `json:"results"`
}

type mappingRow struct {
	OurName         string
	Slug            string
	MuscleGroup     string
	WgerID          int
	WgerName        string
	ImageURL        string
	License         string
	LicenseURL      string
	Author          string
	SourceURL       string
	MatchConfidence string // high | medium | low | none
	Score           float64
	Status          string // matched | rejected_low_confidence | no_match
	Notes           string
}

// Curated manual review overrides (verified by eye against wger v2 candidates).
// Maps our seed exercise name -> exact wger exercise ID (Reject: true leaves it without an image).
var manualOverrides = map[string]struct {
	WgerID int
	Reject bool
	Note   string
}{
	"Dumbbell Bench Press":      {WgerID: 75, Note: "manual match: wger 'Benchpress Dumbbells' (Everkinetic)"},
	"Leg Press":                 {WgerID: 373, Note: "manual match: wger 'Leg Presses (narrow)' PNG (371 webp was animated/undecodable)"},
	"Barbell Hip Thrust":        {WgerID: 294, Note: "manual match: wger 'Hip Thrust'"},
	"Overhead Tricep Extension": {WgerID: 1336, Note: "manual match: wger 'Triceps Overhead (Dumbbell)'"},
	"Treadmill Run":             {WgerID: 1615, Note: "manual match: wger 'Treadmill Cardio'"},
	"Side Plank":                {Reject: true, Note: "rejected wger 458 'Plank' (front plank, not side plank)"},
	"Face Pull":                 {Reject: true, Note: "rejected wger 2766 'TRX/Rings Face Pull' (wrong equipment; seed is cable face pull)"},
	"Assault Bike Intervals":    {Reject: true, Note: "rejected wger 1618 'Stationary bike cardio' (generic upright bike, not air/assault bike)"},
	"Pause Back Squat":          {Reject: true, Note: "rejected wger 257 'Front Squats' (wrong squat variant)"},
	"Hack Squat":                {Reject: true, Note: "rejected wger 1747 'Smith machine squat' (different machine)"},
	"Trap Bar Deadlift":         {Reject: true, Note: "rejected wger 184 'Deadlifts' (straight barbell, not trap bar)"},
}

// Synonym aliases that map Spotter seed names to equivalent wger English names for matching.
var queryAliases = map[string][]string{
	"Back Squat":                     {"barbell squats", "squats", "barbell back squat", "back squat"},
	"Front Squat":                    {"front squats", "barbell front squat", "front squat"},
	"Goblet Squat":                   {"goblet squat", "goblet squats", "dumbbell goblet squat"},
	"Bulgarian Split Squat":          {"bulgarian split squat", "bulgarian split squats", "split squat"},
	"Pause Back Squat":               {"pause squat", "pause back squat"},
	"Box Squat":                      {"box squat", "box squats"},
	"Hack Squat":                     {"hack squat", "hack squats", "barbell hack squats", "machine hack squat"},
	"Leg Press":                      {"leg press", "leg presses", "seated leg press"},
	"Walking Lunge":                  {"lunges", "walking lunges", "dumbbell lunges", "forward lunges"},
	"Step-Up":                        {"step ups", "step-ups", "dumbbell step ups", "box step up"},
	"Conventional Deadlift":          {"deadlifts", "deadlift", "barbell deadlift"},
	"Sumo Deadlift":                  {"sumo deadlift", "sumo deadlifts"},
	"Trap Bar Deadlift":              {"trap bar deadlift", "hex bar deadlift"},
	"Romanian Deadlift":              {"romanian deadlift", "romanian deadlifts", "stiff-legged deadlifts", "barbell romanian deadlift"},
	"Single-Leg Romanian Deadlift":   {"single leg romanian deadlift", "single-leg deadlift", "one leg deadlift"},
	"Barbell Hip Thrust":             {"hip thrust", "barbell hip thrust", "hip thrusts", "glute bridge"},
	"Kettlebell Swing":               {"kettlebell swing", "kettlebell swings", "2 handed kettlebell swing"},
	"Good Morning":                   {"good mornings", "good morning", "barbell good morning"},
	"Back Extension":                 {"hyperextensions", "back extension", "back extensions"},
	"Leg Curl":                       {"leg curls", "lying leg curls", "seated leg curl", "hamstring curl"},
	"Barbell Bench Press":            {"bench press", "barbell bench press", "flat bench press"},
	"Incline Barbell Bench Press":    {"incline bench press", "incline barbell bench press"},
	"Dumbbell Bench Press":           {"bench press dumbbells", "dumbbell bench press", "flat dumbbell bench press"},
	"Incline Dumbbell Press":         {"incline dumbbell press", "incline bench press dumbbells", "incline dumbbell bench press"},
	"Overhead Press":                 {"overhead press", "military press", "shoulder press barbell", "barbell overhead press"},
	"Seated Dumbbell Shoulder Press": {"shoulder press dumbbells", "seated dumbbell shoulder press", "dumbbell shoulder press"},
	"Push Press":                     {"push press", "barbell push press"},
	"Push-Up":                        {"push-ups", "push ups", "pushup", "push-up"},
	"Parallel Bar Dip":               {"dips", "parallel bar dips", "chest dips", "triceps dips"},
	"Close-Grip Bench Press":         {"bench press narrow grip", "close grip bench press", "narrow grip bench press"},
	"Barbell Bent-Over Row":          {"bent over barbell row", "barbell row", "bent-over row", "bent over rowing"},
	"Pendlay Row":                    {"pendlay row", "pendlay rows"},
	"Single-Arm Dumbbell Row":        {"bent over dumbbell rows", "dumbbell row", "one arm dumbbell row", "single arm dumbbell row"},
	"Chest-Supported Row":            {"chest supported row", "incline dumbbell row"},
	"Seated Cable Row":               {"seated cable row", "rowing sitting", "cable row", "seated row"},
	"Inverted Row":                   {"inverted row", "bodyweight row", "australian pull up"},
	"Pull-Up":                        {"pull-ups", "pull ups", "pullup"},
	"Chin-Up":                        {"chin-ups", "chin ups", "chinup"},
	"Lat Pulldown":                   {"lat pulldown", "lat pull down", "wide-grip pulldown", "pulldown"},
	"Face Pull":                      {"face pull", "face pulls", "cable face pull"},
	"Lateral Raise":                  {"lateral raises", "side raises", "dumbbell lateral raise", "lateral raise"},
	"Barbell Bicep Curl":             {"biceps curls with barbell", "barbell curl", "barbell bicep curl", "bicep curls barbell"},
	"Hammer Curl":                    {"hammercurls", "hammer curls", "hammer curl", "dumbbell hammer curl"},
	"Cable Tricep Pushdown":          {"triceps extensions on cable", "triceps pushdown", "cable pushdown", "tricep pushdown"},
	"Overhead Tricep Extension":      {"triceps extensions", "overhead tricep extension", "french press", "dumbbell tricep extension"},
	"Standing Calf Raise":            {"standing calf raises", "calf raises", "standing calf raise"},
	"Farmer Carry":                   {"farmers walk", "farmer walk", "farmer carry", "farmers carry"},
	"Suitcase Carry":                 {"suitcase carry", "suitcase walk"},
	"Front Plank":                    {"plank", "planks", "front plank", "forearm plank"},
	"Side Plank":                     {"side plank", "side planks"},
	"Dead Bug":                       {"dead bug", "deadbug"},
	"Pallof Press":                   {"pallof press"},
	"Hanging Knee Raise":             {"hanging leg raises", "hanging knee raise", "hanging knee raises"},
	"Ab Wheel Rollout":               {"ab wheel rollout", "ab rollout", "ab wheel"},
	"Assault Bike Intervals":         {"assault bike", "air bike", "stationary bike"},
	"Rowing Ergometer":               {"rowing machine", "rowing ergometer", "concept2"},
	"SkiErg":                         {"skierg", "ski erg"},
	"Sled Push":                      {"sled push", "prowler push"},
	"Jump Rope":                      {"jump rope", "jumping rope", "skipping rope"},
	"Treadmill Run":                  {"treadmill", "running", "treadmill run"},
}

func main() {
	seedSQL := flag.String("seed-sql", "server/internal/db/migrations/00003_seed_exercises.sql", "Path to 00003_seed_exercises.sql")
	csvOut := flag.String("csv-out", "docs/exercise-images/mapping.csv", "Output mapping CSV path")
	imgDir := flag.String("img-dir", "web/public/exercise-images", "Output directory for resized JPEGs")
	matchOnly := flag.Bool("match-only", false, "Only write mapping.csv and inspect matches without downloading images")
	sqlOut := flag.String("sql-out", "", "Optional path to write SQL UPDATE statements for matched shared exercises")
	flag.Parse()

	seeds, err := parseSeedExercises(*seedSQL)
	if err != nil {
		fatalf("parse seed exercises: %v", err)
	}
	fmt.Printf("Loaded %d shared exercises from %s\n", len(seeds), *seedSQL)

	client := &http.Client{Timeout: 30 * time.Second}

	licenses, err := fetchLicenses(client)
	if err != nil {
		fatalf("fetch wger licenses: %v", err)
	}
	fmt.Printf("Fetched %d wger licenses\n", len(licenses))

	infos, err := fetchAll[wgerExerciseInfo](client, wgerBaseURL+"/exerciseinfo/?limit=100")
	if err != nil {
		fatalf("fetch wger exerciseinfo: %v", err)
	}
	fmt.Printf("Fetched %d wger exerciseinfo entries\n", len(infos))

	images, err := fetchAll[wgerImage](client, wgerBaseURL+"/exerciseimage/?limit=100")
	if err != nil {
		fatalf("fetch wger exerciseimage: %v", err)
	}
	fmt.Printf("Fetched %d wger exerciseimage entries\n", len(images))

	imagesByEx := make(map[int][]wgerImage)
	for _, img := range images {
		imagesByEx[img.Exercise] = append(imagesByEx[img.Exercise], img)
	}
	infoByID := make(map[int]wgerExerciseInfo, len(infos))
	for _, info := range infos {
		if len(info.Images) == 0 {
			info.Images = imagesByEx[info.ID]
		}
		infoByID[info.ID] = info
	}

	// Build candidate list of wger exercises that have at least one acceptable CC0 / CC BY / CC BY-SA raster image.
	type candidate struct {
		info       wgerExerciseInfo
		bestImg    wgerImage
		lic        wgerLicense
		names      []string
		normNames  []string
		primaryEn  string
		equipWords map[string]bool
	}
	var candidates []candidate
	for _, info := range infoByID {
		bestImg, lic, ok := pickAllowedImage(info, licenses)
		if !ok {
			continue
		}
		var names []string
		primaryEn := ""
		for _, tr := range info.Translations {
			if tr.Language != 2 {
				continue
			}
			if n := strings.TrimSpace(tr.Name); n != "" {
				if primaryEn == "" {
					primaryEn = n
				}
				names = append(names, n)
			}
			for _, al := range tr.Aliases {
				if a := strings.TrimSpace(al.Alias); a != "" {
					names = append(names, a)
				}
			}
		}
		if len(names) == 0 {
			continue
		}
		normNames := make([]string, len(names))
		for i, n := range names {
			normNames[i] = normalizeName(n)
		}
		eq := make(map[string]bool)
		for _, e := range info.Equipment {
			for _, tok := range tokenize(e.Name) {
				eq[tok] = true
			}
		}
		candidates = append(candidates, candidate{
			info:       info,
			bestImg:    bestImg,
			lic:        lic,
			names:      names,
			normNames:  normNames,
			primaryEn:  primaryEn,
			equipWords: eq,
		})
	}
	fmt.Printf("Filtered to %d wger exercises with English names and allowed CC0/CC-BY/CC-BY-SA raster images\n", len(candidates))

	var rows []mappingRow
	for _, seed := range seeds {
		// Check manual override first.
		if ov, ok := manualOverrides[seed.Name]; ok {
			if ov.Reject {
				// Still record what the top algorithmic candidate was if any, marked rejected_low_confidence.
				rows = append(rows, mappingRow{
					OurName:         seed.Name,
					Slug:            seed.Slug,
					MuscleGroup:     seed.MuscleGroup,
					MatchConfidence: "low",
					Status:          "rejected_low_confidence",
					Notes:           ov.Note,
				})
				continue
			}
			if info, found := infoByID[ov.WgerID]; found {
				if bestImg, lic, ok := pickAllowedImage(info, licenses); ok {
					primaryEn := englishName(info)
					rows = append(rows, buildMatchedRow(seed, info, primaryEn, bestImg, lic, "high", 1.0, ov.Note))
					continue
				}
			}
		}

		// Score every candidate.
		queries := append([]string{seed.Name}, queryAliases[seed.Name]...)
		bestIdx := -1
		bestScore := 0.0
		for i, c := range candidates {
			sc := scoreCandidate(seed, queries, c.normNames, c.equipWords)
			if sc > bestScore || (sc == bestScore && bestIdx >= 0 && c.info.ID < candidates[bestIdx].info.ID) {
				bestScore = sc
				bestIdx = i
			}
		}

		if bestIdx < 0 || bestScore < 0.45 {
			rows = append(rows, mappingRow{
				OurName:         seed.Name,
				Slug:            seed.Slug,
				MuscleGroup:     seed.MuscleGroup,
				MatchConfidence: "none",
				Score:           bestScore,
				Status:          "no_match",
				Notes:           "no suitable CC0/CC-BY/CC-BY-SA match on wger",
			})
			continue
		}

		c := candidates[bestIdx]
		conf := "low"
		status := "rejected_low_confidence"
		if bestScore >= 0.85 {
			conf = "high"
			status = "matched"
		} else if bestScore >= 0.65 {
			conf = "medium"
			status = "matched"
		}
		row := buildMatchedRow(seed, c.info, c.primaryEn, c.bestImg, c.lic, conf, bestScore, "")
		row.Status = status
		rows = append(rows, row)
	}

	// Print summary table for manual inspection.
	matchedCount, rejectedCount, noMatchCount := 0, 0, 0
	for _, r := range rows {
		switch r.Status {
		case "matched":
			matchedCount++
		case "rejected_low_confidence":
			rejectedCount++
		default:
			noMatchCount++
		}
		fmt.Printf("%-30s | %-23s | %-6s (%.2f) | wger=%-4d | %-32s | %-10s | %s\n",
			r.OurName, r.Status, r.MatchConfidence, r.Score, r.WgerID, trunc(r.WgerName, 32), r.License, r.Author)
	}
	fmt.Printf("\nSummary: matched=%d, rejected_low_confidence=%d, no_match=%d (total=%d)\n",
		matchedCount, rejectedCount, noMatchCount, len(rows))

	if err := writeMappingCSV(*csvOut, rows); err != nil {
		fatalf("write csv: %v", err)
	}
	fmt.Printf("Wrote %s\n", *csvOut)

	if *matchOnly {
		return
	}

	if err := os.MkdirAll(*imgDir, 0o755); err != nil {
		fatalf("mkdir %s: %v", *imgDir, err)
	}

	downloaded := 0
	for i := range rows {
		r := &rows[i]
		if r.Status != "matched" {
			continue
		}
		outPath := filepath.Join(*imgDir, r.Slug+".jpg")
		if err := downloadAndResizeJPEG(client, r.ImageURL, outPath); err != nil {
			fmt.Fprintf(os.Stderr, "WARN: download failed for %s (%s): %v — marking no_match\n", r.OurName, r.ImageURL, err)
			r.Status = "no_match"
			r.MatchConfidence = "none"
			r.Notes = "download/decode error"
			continue
		}
		downloaded++
	}
	fmt.Printf("Downloaded and resized %d images into %s\n", downloaded, *imgDir)

	// Re-write CSV in case any download failed.
	if err := writeMappingCSV(*csvOut, rows); err != nil {
		fatalf("rewrite csv: %v", err)
	}

	if *sqlOut != "" {
		if err := writeMigrationSQL(*sqlOut, rows); err != nil {
			fatalf("write sql: %v", err)
		}
		fmt.Printf("Wrote SQL migration helper to %s\n", *sqlOut)
	}
}

func buildMatchedRow(seed seedExercise, info wgerExerciseInfo, primaryEn string, img wgerImage, lic wgerLicense, conf string, score float64, note string) mappingRow {
	author := strings.TrimSpace(img.LicenseAuthor)
	if author == "" && len(img.AuthorHistory) > 0 {
		author = strings.TrimSpace(img.AuthorHistory[0])
	}
	if author == "" {
		author = strings.TrimSpace(info.LicenseAuthor)
	}
	if author == "" && len(info.AuthorHistory) > 0 {
		author = strings.TrimSpace(info.AuthorHistory[0])
	}
	if author == "" {
		author = "wger contributors"
	}
	licURL := strings.TrimSpace(lic.URL)
	if strings.HasPrefix(licURL, "http://creativecommons.org/") {
		licURL = "https://" + strings.TrimPrefix(licURL, "http://")
	}
	sourceURL := fmt.Sprintf("https://wger.de/en/exercise/%d/view/", info.ID)
	return mappingRow{
		OurName:         seed.Name,
		Slug:            seed.Slug,
		MuscleGroup:     seed.MuscleGroup,
		WgerID:          info.ID,
		WgerName:        primaryEn,
		ImageURL:        img.Image,
		License:         strings.TrimSpace(lic.ShortName),
		LicenseURL:      licURL,
		Author:          author,
		SourceURL:       sourceURL,
		MatchConfidence: conf,
		Score:           score,
		Status:          "matched",
		Notes:           note,
	}
}

func isAllowedLicense(lic wgerLicense) bool {
	short := strings.ToUpper(strings.TrimSpace(lic.ShortName))
	if short == "CC0" || strings.HasPrefix(short, "CC0 ") {
		return true
	}
	if strings.HasPrefix(short, "CC-BY") || strings.HasPrefix(short, "CC BY") {
		// Reject NC or ND if any ever appear.
		if strings.Contains(short, "NC") || strings.Contains(short, "ND") {
			return false
		}
		return true
	}
	return false
}

func isRasterImageURL(u string) bool {
	lower := strings.ToLower(strings.TrimSpace(u))
	if lower == "" || strings.HasSuffix(lower, ".svg") {
		return false
	}
	return strings.HasSuffix(lower, ".jpg") ||
		strings.HasSuffix(lower, ".jpeg") ||
		strings.HasSuffix(lower, ".png") ||
		strings.HasSuffix(lower, ".webp")
}

func pickAllowedImage(info wgerExerciseInfo, licenses map[int]wgerLicense) (wgerImage, wgerLicense, bool) {
	var allowed []struct {
		img wgerImage
		lic wgerLicense
	}
	for _, img := range info.Images {
		if !isRasterImageURL(img.Image) {
			continue
		}
		lic, ok := licenses[img.License]
		if !ok || !isAllowedLicense(lic) {
			continue
		}
		allowed = append(allowed, struct {
			img wgerImage
			lic wgerLicense
		}{img: img, lic: lic})
	}
	if len(allowed) == 0 {
		return wgerImage{}, wgerLicense{}, false
	}
	sort.Slice(allowed, func(i, j int) bool {
		// Prefer main image, non-AI-generated, explicit author, then lowest ID for determinism.
		a, b := allowed[i].img, allowed[j].img
		if a.IsMain != b.IsMain {
			return a.IsMain
		}
		if a.IsAIGenerated != b.IsAIGenerated {
			return !a.IsAIGenerated
		}
		aHasAuth := strings.TrimSpace(a.LicenseAuthor) != ""
		bHasAuth := strings.TrimSpace(b.LicenseAuthor) != ""
		if aHasAuth != bHasAuth {
			return aHasAuth
		}
		return a.ID < b.ID
	})
	return allowed[0].img, allowed[0].lic, true
}

func scoreCandidate(seed seedExercise, queries []string, candNormNames []string, candEquip map[string]bool) float64 {
	best := 0.0
	for qi, q := range queries {
		qn := normalizeName(q)
		qToks := tokenize(qn)
		if len(qToks) == 0 {
			continue
		}
		for _, cn := range candNormNames {
			if cn == qn {
				// Exact match on primary name = 1.0, on synonym = 0.95.
				if qi == 0 {
					return 1.0
				}
				if 0.95 > best {
					best = 0.95
				}
				continue
			}
			cToks := tokenize(cn)
			if len(cToks) == 0 {
				continue
			}
			// Jaccard + recall blend.
			qSet := toSet(qToks)
			cSet := toSet(cToks)
			inter := 0
			for t := range qSet {
				if cSet[t] {
					inter++
				}
			}
			if inter == 0 {
				continue
			}
			union := len(qSet) + len(cSet) - inter
			jaccard := float64(inter) / float64(union)
			recall := float64(inter) / float64(len(qSet))
			prec := float64(inter) / float64(len(cSet))
			sc := 0.5*jaccard + 0.3*recall + 0.2*prec
			if seed.Equipment != "" && candEquip[strings.ToLower(seed.Equipment)] {
				sc += 0.05
			}
			if sc > 0.94 {
				sc = 0.94
			}
			if sc > best {
				best = sc
			}
		}
	}
	return best
}

func parseSeedExercises(path string) ([]seedExercise, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	re := regexp.MustCompile(`\(\s*'([^']+)'\s*,\s*'([^']+)'\s*,\s*'([^']+)'\s*,\s*'[^']*'\s*,\s*NULL\s*\)`)
	matches := re.FindAllStringSubmatch(string(data), -1)
	out := make([]seedExercise, 0, len(matches))
	for _, m := range matches {
		name := m[1]
		out = append(out, seedExercise{
			Name:        name,
			MuscleGroup: m[2],
			Equipment:   m[3],
			Slug:        slugify(name),
		})
	}
	return out, nil
}

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	prevDash := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
	}
	return strings.TrimRight(b.String(), "-")
}

func normalizeName(s string) string {
	toks := tokenize(s)
	return strings.Join(toks, " ")
}

var nonAlnumRe = regexp.MustCompile(`[^a-z0-9]+`)

func tokenize(s string) []string {
	cleaned := nonAlnumRe.ReplaceAllString(strings.ToLower(s), " ")
	raw := strings.Fields(cleaned)
	var out []string
	for _, w := range raw {
		if w == "with" || w == "on" || w == "the" || w == "a" || w == "and" || w == "in" || w == "of" {
			continue
		}
		// Simple singularization for plural exercise names.
		if len(w) > 3 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") {
			w = strings.TrimSuffix(w, "s")
		}
		out = append(out, w)
	}
	return out
}

func toSet(items []string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, s := range items {
		m[s] = true
	}
	return m
}

func englishName(info wgerExerciseInfo) string {
	for _, tr := range info.Translations {
		if tr.Language == 2 && strings.TrimSpace(tr.Name) != "" {
			return strings.TrimSpace(tr.Name)
		}
	}
	return ""
}

func fetchLicenses(client *http.Client) (map[int]wgerLicense, error) {
	items, err := fetchAll[wgerLicense](client, wgerBaseURL+"/license/?limit=100")
	if err != nil {
		return nil, err
	}
	m := make(map[int]wgerLicense, len(items))
	for _, l := range items {
		m[l.ID] = l
	}
	return m, nil
}

func fetchAll[T any](client *http.Client, startURL string) ([]T, error) {
	var all []T
	next := startURL
	for next != "" {
		req, err := http.NewRequest(http.MethodGet, next, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "Spotter-ExerciseImageImporter/1.0")
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		body, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("GET %s returned %d: %s", next, resp.StatusCode, trunc(string(body), 200))
		}
		var page pagedResp[T]
		if err := json.Unmarshal(body, &page); err != nil {
			return nil, fmt.Errorf("decode %s: %w", next, err)
		}
		all = append(all, page.Results...)
		if page.Next != nil && *page.Next != "" {
			next = *page.Next
		} else {
			next = ""
		}
	}
	return all, nil
}

func downloadAndResizeJPEG(client *http.Client, url, outPath string) error {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Spotter-ExerciseImageImporter/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	raw, readErr := io.ReadAll(resp.Body)
	resp.Body.Close()
	if readErr != nil {
		return readErr
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("decode image: %w", err)
	}

	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return fmt.Errorf("empty dimensions %dx%d", sw, sh)
	}
	dw, dh := sw, sh
	if sw > maxSidePx || sh > maxSidePx {
		if sw >= sh {
			dw = maxSidePx
			dh = int(float64(sh) * float64(maxSidePx) / float64(sw))
		} else {
			dh = maxSidePx
			dw = int(float64(sw) * float64(maxSidePx) / float64(sh))
		}
		if dw < 1 {
			dw = 1
		}
		if dh < 1 {
			dh = 1
		}
	}

	// Composite onto opaque white background so transparent PNGs never turn black in JPEG.
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	draw.Draw(dst, dst.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Over, nil)

	var outBuf bytes.Buffer
	if err := jpeg.Encode(&outBuf, dst, &jpeg.Options{Quality: jpegQuality}); err != nil {
		return fmt.Errorf("encode jpeg: %w", err)
	}
	return os.WriteFile(outPath, outBuf.Bytes(), 0o644)
}

func writeMappingCSV(path string, rows []mappingRow) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	header := []string{
		"our_name", "slug", "muscle_group", "wger_id", "wger_name",
		"image_url", "license", "license_url", "author", "source_url",
		"match_confidence", "status", "notes",
	}
	if err := w.Write(header); err != nil {
		return err
	}
	for _, r := range rows {
		wgerIDStr := ""
		if r.WgerID > 0 {
			wgerIDStr = strconv.Itoa(r.WgerID)
		}
		rec := []string{
			r.OurName, r.Slug, r.MuscleGroup, wgerIDStr, r.WgerName,
			r.ImageURL, r.License, r.LicenseURL, r.Author, r.SourceURL,
			r.MatchConfidence, r.Status, r.Notes,
		}
		if err := w.Write(rec); err != nil {
			return err
		}
	}
	w.Flush()
	return w.Error()
}

func writeMigrationSQL(path string, rows []mappingRow) error {
	var b strings.Builder
	for _, r := range rows {
		if r.Status != "matched" {
			continue
		}
		fmt.Fprintf(&b, "UPDATE exercises SET image_path = '/exercise-images/%s.jpg', image_author = '%s', image_license = '%s', image_license_url = '%s', image_source_url = '%s' WHERE owner_coach_id IS NULL AND name = '%s';\n",
			sqlEsc(r.Slug), sqlEsc(r.Author), sqlEsc(r.License), sqlEsc(r.LicenseURL), sqlEsc(r.SourceURL), sqlEsc(r.OurName))
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func sqlEsc(s string) string {
	return strings.ReplaceAll(s, "'", "''")
}

func trunc(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "…"
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
