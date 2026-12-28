package main

// The data tools over the Garmin Connect Personal API (read-only towards Garmin). Every tool returns a
// JSON string. A port of the original's src/tools.ts; endpoints from the official Swagger:
// https://developer.garmin.com/gc-developer-program/personal/swagger-docs/

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const dayMs = 24 * 3600_000

// searchPage: the activities of one search page. Garmin answers HTTP 500 to a page of about 190 or more.
const searchPage = 100

type GarminTools struct {
	api     *GarminAPIClient
	dataDir string
	now     func() time.Time

	// mu guards downloads; catMu the catalogue, whose download can take a minute and must not hold
	// up the other tools
	mu        sync.Mutex
	downloads map[string]*sync.Mutex

	catMu            sync.Mutex
	catalogue        *Obj
	catalogueRetryAt time.Time
}

func newGarminTools(api *GarminAPIClient, dataDir string) *GarminTools {
	return &GarminTools{api: api, dataDir: dataDir, now: time.Now, downloads: map[string]*sync.Mutex{}}
}

// optional string and bool arguments: nil is "not given"
func optKV(k string, v *string) kv {
	if v == nil {
		return kv{k, ""}
	}
	return kv{k, *v}
}

var http400 = regexp.MustCompile(`-> HTTP 400\b`)

// ------------------------------------------------------------------ activities

func (t *GarminTools) listActivities(ctx context.Context, startDate, endDate, activityType *string, limit *float64, raw bool, names []string) (string, error) {
	var wanted []string
	for _, n := range names {
		if l := strings.ToLower(n); l != "" {
			wanted = append(wanted, l)
		}
	}
	asked := 20.0
	if limit != nil && *limit > 0 {
		asked = math.Min(*limit, 200)
	}
	// search gives the list, or Garmin's answer as it is when it holds no list
	search := func(max float64, typ, subType *string) (any, error) {
		all := []any{}
		for start := 0.0; start < max; start += searchPage {
			size := math.Min(searchPage, max-start)
			json, err := t.api.GetJSON(ctx, "/activitylist-service/activities/search/activities", []kv{
				{"start", jsNumber(start)}, {"limit", jsNumber(size)},
				optKV("startDate", startDate), optKV("endDate", endDate),
				optKV("activityType", typ), optKV("activitySubType", subType),
			})
			if err != nil {
				return nil, err
			}
			page, ok := asArray(json)
			if !ok {
				page, ok = firstArray(json)
			}
			if !ok {
				if start == 0 {
					return json, nil
				}
				return all, nil
			}
			all = append(all, page...)
			if float64(len(page)) < size {
				break
			}
		}
		return all, nil
	}
	refused := func(err error) bool {
		var ae *GarminAPIError
		return activityType != nil && errors.As(err, &ae) && http400.MatchString(ae.Message)
	}
	// shortcut: names are filtered in the last 200 activities of the window
	max := asked
	if len(wanted) > 0 {
		max = 200
	}
	local := false
	json, err := search(max, activityType, nil)
	if err != nil {
		if !refused(err) {
			return "", err
		}
		// activityType takes parent types only; Garmin answers 400 to a subtype such as trail_running
		json, err = search(max, nil, activityType)
		if err == nil {
			logLine("INFO", fmt.Sprintf("activityType %s refused, asked as activitySubType", *activityType))
		} else {
			if !refused(err) {
				return "", err
			}
			logLine("INFO", fmt.Sprintf("activityType %s refused as type and subtype, filtering locally", *activityType))
			if json, err = search(200, nil, nil); err != nil {
				return "", err
			}
			local = true
		}
	}
	list, ok := asArray(json)
	if !ok {
		list, ok = firstArray(json)
	}
	if !ok {
		return toJSON(json, nil), nil
	}
	named := func(a any) bool {
		name, ok := field(a, "activityName").(string)
		if !ok {
			return false
		}
		lower := strings.ToLower(name)
		for _, n := range wanted {
			if strings.Contains(lower, n) {
				return true
			}
		}
		return false
	}
	filtered := local || len(wanted) > 0
	rows := list
	if filtered {
		rows = []any{}
		for _, a := range list {
			if local {
				if s, ok := field(field(a, "activityType"), "typeKey").(string); !ok || s != *activityType {
					continue
				}
			}
			if len(wanted) > 0 && !named(a) {
				continue
			}
			if float64(len(rows)) >= asked {
				break
			}
			rows = append(rows, a)
		}
	}
	if raw {
		if filtered {
			return toJSON(rows, nil), nil
		}
		return toJSON(json, nil), nil
	}
	out := make([]any, len(rows))
	for i, a := range rows {
		o := asObj(a)
		if o == nil {
			o = newObj()
		}
		out[i] = withRideNumbers(summarize(o))
	}
	return toJSON(out, nil), nil
}

func (t *GarminTools) getActivity(ctx context.Context, activityID float64) (string, error) {
	return t.getJSON(ctx, "/activity-service/activity/"+jsNumber(activityID), nil, nil)
}

func (t *GarminTools) getActivityWorkouts(ctx context.Context, activityID float64) (string, error) {
	// many fields of each step are null (equipment, weight, name): leaving them out keeps the answer short
	return t.getJSON(ctx, "/activity-service/activity/"+jsNumber(activityID)+"/workouts", nil, func(_ string, v any) bool { return v == nil })
}

func (t *GarminTools) downloadActivityFit(ctx context.Context, activityID float64) (string, error) {
	fit, err := t.fetchFit(ctx, activityID)
	if err != nil {
		return "", err
	}
	st, err := os.Stat(fit)
	if err != nil {
		return "", err
	}
	abs, err := filepath.Abs(fit)
	if err != nil {
		return "", err
	}
	return toJSON(newObj().Set("path", abs).Set("bytes", float64(st.Size())), nil), nil
}

func (t *GarminTools) getActivityLaps(ctx context.Context, activityID float64) (string, error) {
	fit, err := t.decodeFit(ctx, activityID)
	if err != nil {
		return "", err
	}
	return toJSON(lapsOf(fit, activityID), nil), nil
}

func (t *GarminTools) getActivitySets(ctx context.Context, activityID float64) (string, error) {
	fit, err := t.decodeFit(ctx, activityID)
	if err != nil {
		return "", err
	}
	catalogue, err := t.exerciseCatalogue(ctx)
	if err != nil {
		return "", err
	}
	return toJSON(setsOf(fit, activityID, catalogue), nil), nil
}

// ------------------------------------------------------------------ health

func (t *GarminTools) getJSON(ctx context.Context, path string, query []kv, drop func(string, any) bool) (string, error) {
	v, err := t.api.GetJSON(ctx, path, query)
	if err != nil {
		return "", err
	}
	return toJSON(v, drop), nil
}

func (t *GarminTools) getHrvRange(ctx context.Context, from, to string) (string, error) {
	// no day cap: one small row per day, as getWeight
	if err := checkRange(from, to, math.Inf(1)); err != nil {
		return "", err
	}
	return t.getJSON(ctx, "/hrv-service/hrv/daily/"+from+"/"+to, nil, nil)
}

func (t *GarminTools) getDailyHeartRate(ctx context.Context, date string) (string, error) {
	return t.getJSON(ctx, "/wellness-service/wellness/dailyHeartRate", []kv{{"date", date}}, nil)
}

func (t *GarminTools) getSleep(ctx context.Context, date string, raw bool) (string, error) {
	night, err := t.api.GetJSON(ctx, "/sleep-service/sleep/dailySleep", []kv{{"date", date}})
	if err != nil {
		return "", err
	}
	if raw {
		return toJSON(night, isRecordID), nil
	}
	return toJSON(nightRow(date, sleepSummary(night)), nil), nil
}

func (t *GarminTools) getSleepRange(ctx context.Context, from, to string, raw bool) (string, error) {
	if err := checkRange(from, to, rangeDays); err != nil {
		return "", err
	}
	nights, err := t.api.GetJSON(ctx, "/sleep-service/sleep/dailySleepSummariesByDate", []kv{{"startDate", from}, {"endDate", to}})
	if err != nil {
		return "", err
	}
	list, ok := asArray(nights)
	if raw || !ok {
		return toJSON(nights, isRecordID), nil
	}
	// Garmin leaves out some nights: answer each night asked, so a missing one is not skipped unseen
	byDate := map[string]*Obj{}
	for _, n := range list {
		s := sleepSummary(n)
		if d, ok := s.V("date").(string); ok {
			byDate[d] = s
		}
	}
	rows := []any{}
	for day := from; day <= to; day = addDays(day, 1) {
		rows = append(rows, nightRow(day, byDate[day]))
	}
	return toJSON(rows, nil), nil
}

func (t *GarminTools) getWeight(ctx context.Context, from, to string, includeAll bool) (string, error) {
	// no day cap: one small row per day, and a weight trend needs months
	// the spec says kilograms, but Garmin answers grams (72500 for 72.5 kg)
	if err := checkRange(from, to, math.Inf(1)); err != nil {
		return "", err
	}
	var q []kv
	if includeAll {
		q = []kv{{"includeAll", "true"}}
	}
	return t.getJSON(ctx, "/weight-service/weight/range/"+from+"/"+to, q, nil)
}

func (t *GarminTools) getBodyBattery(ctx context.Context, from, to string) (string, error) {
	if err := checkRange(from, to, rangeDays); err != nil {
		return "", err
	}
	return t.getJSON(ctx, "/wellness-service/wellness/bodyBattery/reports/daily", []kv{{"startDate", from}, {"endDate", to}}, nil)
}

func (t *GarminTools) getHeartRateZones(ctx context.Context) (string, error) {
	return t.getJSON(ctx, "/biometric-service/heartRateZones/v2", nil, nil)
}

func (t *GarminTools) getFitnessAge(ctx context.Context, date string) (string, error) {
	if !isDate(date) {
		return "", errors.New("date must be a real date yyyy-MM-dd")
	}
	return t.getJSON(ctx, "/fitnessage-service/fitnessage/v2/"+date, nil, nil)
}

func (t *GarminTools) getDailySummary(ctx context.Context, date string) (string, error) {
	return t.getJSON(ctx, "/usersummary-service/usersummary/daily", []kv{{"calendarDate", date}}, nil)
}

func (t *GarminTools) getDailySummaryRange(ctx context.Context, from, to string) (string, error) {
	if err := checkRange(from, to, rangeDays); err != nil {
		return "", err
	}
	return t.getJSON(ctx, "/usersummary-service/v2/dailysummaries", []kv{{"startDate", from}, {"endDate", to}}, nil)
}

// ------------------------------------------------------------------ generic

func (t *GarminTools) garminGet(ctx context.Context, path string, query *string) (string, error) {
	// decoded here, so each value is encoded once; a repeated name keeps its last value
	q := newObj()
	if query != nil {
		for _, p := range parseForm(*query) {
			if p.k != "" {
				q.Set(p.k, p.v)
			}
		}
	}
	var pairs []kv
	for _, k := range jsKeyOrder(q.Keys()) {
		pairs = append(pairs, kv{k, q.V(k).(string)})
	}
	// only a night's `id` is a record id: elsewhere `id` can be an activity a tool takes back
	var drop func(string, any) bool
	if strings.HasPrefix(path, "/sleep-service/") {
		drop = isRecordID
	}
	return t.getJSON(ctx, path, pairs, drop)
}

// parseForm reads a query string as URLSearchParams does.
func parseForm(s string) []kv {
	s = strings.TrimPrefix(s, "?")
	var out []kv
	for _, part := range strings.Split(s, "&") {
		if part == "" {
			continue
		}
		name, value, _ := strings.Cut(part, "=")
		out = append(out, kv{formDecode(name), formDecode(value)})
	}
	return out
}

func unhex(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

func formDecode(s string) string {
	b := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '+' {
			b = append(b, ' ')
			continue
		}
		if c == '%' && i+2 < len(s) {
			hi, ok1 := unhex(s[i+1])
			lo, ok2 := unhex(s[i+2])
			if ok1 && ok2 {
				b = append(b, hi<<4|lo)
				i += 2
				continue
			}
		}
		b = append(b, c)
	}
	return strings.ToValidUTF8(string(b), "�")
}

// ------------------------------------------------------------------ FIT

func (t *GarminTools) fitPath(activityID float64) string {
	return filepath.Join(t.dataDir, "fit", jsNumber(activityID)+".fit")
}

// hasFit: the .FIT file of the activity is saved in <data-dir>/fit, so reading it needs no download.
func (t *GarminTools) hasFit(activityID float64) bool {
	st, err := os.Stat(t.fitPath(activityID))
	return err == nil && st.Mode().IsRegular() && st.Size() > 0
}

// fetchFit downloads the original .FIT file once and keeps it in <data-dir>/fit; calls at the same
// time for one activity share the download.
func (t *GarminTools) fetchFit(ctx context.Context, activityID float64) (string, error) {
	id := jsNumber(activityID)
	t.mu.Lock()
	lock := t.downloads[id]
	if lock == nil {
		lock = &sync.Mutex{}
		t.downloads[id] = lock
	}
	t.mu.Unlock()
	lock.Lock()
	defer lock.Unlock()
	target := t.fitPath(activityID)
	if t.hasFit(activityID) {
		return target, nil
	}
	data, err := t.api.GetBytes(ctx, "/download-service/files/activity/"+id, nil)
	if err != nil {
		return "", err
	}
	fit, err := unzipFit(data, id)
	if err != nil {
		return "", err
	}
	if len(fit) > maxFitBytes {
		return "", apiError(200, "The .FIT file of activity %s is larger than %d MB", id, maxFitBytes>>20)
	}
	if err := writeAtomically(target, fit); err != nil {
		return "", err
	}
	return target, nil
}

func (t *GarminTools) decodeFit(ctx context.Context, activityID float64) (fitFile, error) {
	path, err := t.fetchFit(ctx, activityID)
	if err != nil {
		return nil, err
	}
	// a saved file is not trusted more than a download: it has the same size limit
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	data, ok, err := readLimited(f, maxFitBytes)
	f.Close()
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, apiError(200, "The saved .FIT file of %s is larger than %d MB", jsNumber(activityID), maxFitBytes>>20)
	}
	return decodeFitFile(data, jsNumber(activityID))
}

func isRegularFile(path string) (os.FileInfo, bool) {
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		return nil, false
	}
	return st, true
}

// exerciseCatalogue: Garmin's exercise catalogue, cached in <data-dir>/exercises.json and refreshed
// after 30 days. nil when there is no copy at all: sets still work, without muscles.
func (t *GarminTools) exerciseCatalogue(ctx context.Context) (*Obj, error) {
	t.catMu.Lock()
	defer t.catMu.Unlock()
	if t.catalogue != nil {
		return t.catalogue, nil
	}
	file := filepath.Join(t.dataDir, "exercises.json")
	// load reads the cached copy; nil when it is missing, too large or not a catalogue
	load := func() *Obj {
		st, ok := isRegularFile(file)
		if !ok || st.Size() > maxCatalogueBytes {
			return nil
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return nil
		}
		parsed, err := parseJSON(data)
		if err != nil {
			return nil
		}
		return asObj(field(parsed, "categories"))
	}
	err := func() error {
		cached, isFile := isRegularFile(file)
		// a cached copy that cannot be read is not fresh: it is downloaded again
		fresh := isFile && cached.ModTime().After(t.now().Add(-30*24*time.Hour)) && load() != nil
		if !fresh && t.now().After(t.catalogueRetryAt) {
			refresh := func() error {
				data, err := t.api.GetExerciseCatalogue(ctx)
				if err != nil {
					return err
				}
				parsed, perr := parseJSON(data)
				if perr != nil {
					return apiError(0, "the exercise catalogue is not JSON")
				}
				if !isObject(field(parsed, "categories")) {
					return apiError(0, "the exercise catalogue has no categories")
				}
				return writeAtomically(file, data)
			}
			if err := refresh(); err != nil {
				var ae *GarminAPIError
				if !errors.As(err, &ae) {
					return err
				}
				if ctx.Err() != nil {
					return err // cancelled by the client: no reason to pause
				}
				// a failed download is tried again only after a pause, not on every strength session
				t.catalogueRetryAt = t.now().Add(10 * time.Minute)
				state := "sets will have no muscles"
				if isFile {
					state = "using the cached copy"
				}
				logLine("WARN", fmt.Sprintf("Exercise catalogue not refreshed (%s); %s", ae.Message, state))
			}
		}
		if _, ok := isRegularFile(file); ok {
			if t.catalogue = load(); t.catalogue == nil {
				return errors.New("the cached copy is not a catalogue")
			}
		}
		return nil
	}()
	if err != nil {
		logLine("WARN", "Cannot read the exercise catalogue: "+err.Error())
	}
	return t.catalogue, nil
}

// writeAtomically writes a temp file and moves it into place, so a stopped process never leaves a
// half-written file. A link stays a link and an existing file keeps its mode. A new file is private
// (0600), and a folder it makes is private (0700): the data folder holds health data and GPS tracks.
func writeAtomically(target string, data []byte) error {
	realPath, err := filepath.EvalSymlinks(target)
	if err != nil {
		realPath = target
	}
	mode := os.FileMode(0o600)
	if st, err := os.Stat(realPath); err == nil {
		mode = st.Mode().Perm()
	}
	abs, err := filepath.Abs(realPath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o700); err != nil {
		return err
	}
	// a unique name: two writers of one file never share a temp file
	var r [4]byte
	if _, err := rand.Read(r[:]); err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.%d.%s.tmp", realPath, os.Getpid(), hex.EncodeToString(r[:]))
	err = func() error {
		// the mode from the start: a private file is never readable by others, also not for a moment
		f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if err != nil {
			return err
		}
		if _, err := f.Write(data); err != nil {
			f.Close()
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
		// the mode of OpenFile goes through the umask
		if err := os.Chmod(tmp, mode); err != nil {
			return err
		}
		return os.Rename(tmp, realPath)
	}()
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// ------------------------------------------------------------------ dates

func parseDay(d string) (time.Time, bool) {
	if len(d) != 10 {
		return time.Time{}, false
	}
	for i := 0; i < 10; i++ {
		if i == 4 || i == 7 {
			if d[i] != '-' {
				return time.Time{}, false
			}
		} else if d[i] < '0' || d[i] > '9' {
			return time.Time{}, false
		}
	}
	t, err := time.Parse("2006-01-02", d)
	return t, err == nil
}

// isDate: a real calendar date in the form yyyy-MM-dd: 2026-02-31 is not one.
func isDate(d string) bool {
	_, ok := parseDay(d)
	return ok
}

// addDays: a yyyy-MM-dd date plus n days.
func addDays(day string, n int) string {
	t, ok := parseDay(day)
	if !ok {
		return day
	}
	return t.AddDate(0, 0, n).Format("2006-01-02")
}

// rangeDays: the most days a range tool answers.
const rangeDays = 14

// checkRange fails unless from and to are real yyyy-MM-dd dates, from <= to, and the range has at most maxDays days.
func checkRange(from, to string, maxDays float64) error {
	f, ok1 := parseDay(from)
	t, ok2 := parseDay(to)
	if !ok1 || !ok2 || from > to {
		return errors.New("fromDate and toDate must be real dates yyyy-MM-dd with fromDate <= toDate")
	}
	days := float64((t.Unix()-f.Unix())/86400) + 1
	if days > maxDays {
		return fmt.Errorf("A range has at most %s days; this one has %s. Ask for it in parts.", jsNumber(maxDays), jsNumber(days))
	}
	return nil
}
