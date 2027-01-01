package main

// The answers of getActivityLaps and getActivitySets, from a decoded .FIT file (the original's src/fit.ts).

import (
	"archive/zip"
	"bytes"
	"math"
	"strings"
)

const (
	setTypeRest   = 0
	setTypeActive = 1
)

// maxFitBytes: the largest .FIT file that is unpacked, saved or decoded.
const maxFitBytes = 128 << 20

// wordsOf: BENCH_PRESS -> Bench Press
func wordsOf(constant string) string {
	var out []string
	for _, w := range strings.Split(strings.ToLower(constant), "_") {
		if w == "" {
			continue
		}
		out = append(out, strings.ToUpper(w[:1])+w[1:])
	}
	return strings.Join(out, " ")
}

// fitEnum looks up the name of a raw enum value.
func fitEnum(typ string, value any) (fitEnumName, bool) {
	f, ok := value.(float64)
	if !ok || f != math.Trunc(f) || f < 0 || f > 1e9 {
		return fitEnumName{}, false
	}
	n, ok := fitTypes[typ][int(f)]
	return n, ok
}

// enumName: the constant of a raw enum value, in lower case (e.g. session_end), as the tools print it.
func enumName(typ string, value any) string {
	if n, ok := fitEnum(typ, value); ok {
		return strings.ToLower(n.Const)
	}
	return ""
}

// categoryConst: the constant of a category, e.g. BENCH_PRESS; "" for an unknown value and for a
// custom exercise, which then gets the name of its workout step.
func categoryConst(category any) string {
	n, _ := fitEnum("exerciseCategory", category)
	if n.Const == "CUSTOM" {
		return ""
	}
	return n.Const
}

// exerciseConst: the constant of an exercise; "" when the SDK has no name for it.
func exerciseConst(category, subtype any) string {
	cat, ok := fitEnum("exerciseCategory", category)
	if !ok {
		return ""
	}
	n, _ := fitEnum(cat.Raw+"ExerciseName", subtype)
	return n.Const
}

// exerciseName: Garmin's exercise name, falling back to the category, then to the workout step name
// for custom exercises, which have no known category.
func exerciseName(category, subtype any, stepName string, hasStepName bool) string {
	cat := categoryConst(category)
	if cat == "" || cat == "UNKNOWN" {
		if hasStepName && jsTrim(stepName) != "" {
			return stepName
		}
		return "Unknown exercise"
	}
	if e := exerciseConst(category, subtype); e != "" {
		return wordsOf(e)
	}
	return wordsOf(cat)
}

// isFitHeader: a .FIT file has ".FIT" at bytes 8-11 of its header.
func isFitHeader(b []byte) bool {
	return len(b) >= 12 && b[8] == 0x2e && b[9] == 0x46 && b[10] == 0x49 && b[11] == 0x54
}

// unzipFit gives the .FIT file of a download, which is sometimes a zip.
func unzipFit(data []byte, activityID string) ([]byte, error) {
	fit := data
	if len(data) > 4 && data[0] == 0x50 && data[1] == 0x4b {
		fit = nil
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return nil, apiError(200, "The download of activity %s is a zip that cannot be read", activityID)
		}
		for _, f := range zr.File {
			if !strings.HasSuffix(strings.ToLower(f.Name), ".fit") {
				continue
			}
			rc, err := f.Open()
			if err != nil {
				return nil, apiError(200, "The download of activity %s is a zip that cannot be read", activityID)
			}
			// a .FIT file of an activity is a few MB at most; the limit stops a zip bomb
			var ok bool
			fit, ok, err = readLimited(rc, maxFitBytes)
			rc.Close()
			if err != nil {
				return nil, apiError(200, "The download of activity %s is a zip that cannot be read", activityID)
			}
			if !ok {
				return nil, apiError(200, "The .fit file in the download of activity %s is larger than %d MB", activityID, maxFitBytes>>20)
			}
			break
		}
		if fit == nil {
			return nil, apiError(200, "The download of activity %s is a zip without a .fit file", activityID)
		}
	}
	if !isFitHeader(fit) {
		return nil, apiError(200, "The download of activity %s is not a .FIT file", activityID)
	}
	return fit, nil
}

// decodeFitFile decodes with the error text of the original.
func decodeFitFile(data []byte, activityID string) (fitFile, error) {
	f, err := decodeFIT(data)
	if err != nil {
		return nil, apiError(200, "Cannot decode the .FIT file of %s: %s", activityID, err.Error())
	}
	return f, nil
}

func fnum(m fitMesg, name string) (float64, bool) {
	f, ok := m[name].(float64)
	return f, ok
}

// fptr: a finite number of a decoded message; nil for any other value.
func fptr(m fitMesg, name string) *float64 {
	f, ok := finiteNumber(m[name])
	if !ok {
		return nil
	}
	return &f
}

// putIfSet drops the decimals.
func putIfSet(o *Obj, name string, m fitMesg, key string) {
	if f, ok := fnum(m, key); ok {
		o.Set(name, math.Trunc(f))
	}
}

func lapSpeed(lap fitMesg) (float64, bool) {
	if f, ok := fnum(lap, "enhancedAvgSpeed"); ok {
		return f, true
	}
	return fnum(lap, "avgSpeed")
}

// lapsOf is the getActivityLaps answer.
func lapsOf(fit fitFile, activityID float64) *Obj {
	sport := ""
	if s := fit["sessionMesgs"]; len(s) > 0 {
		sport = enumName("sport", s[0]["sport"])
	}
	foot := sport == "running" || sport == "walking" || sport == "hiking"
	swim := sport == "swimming"
	laps := []*Obj{}
	for i, lap := range fit["lapMesgs"] {
		o := newObj().Set("lap", float64(i+1))
		speed, hasSpeed := lapSpeed(lap)
		dist, _ := fnum(lap, "totalDistance")
		o.Set("km", round(dist/1000, 2))
		timer, _ := fnum(lap, "totalTimerTime")
		o.Set("time", hms(timer))
		if hasSpeed && speed > 0 {
			if foot {
				o.Set("pace", paceText(1000/speed))
			} else {
				o.Set("kmh", round(speed*3.6, 1))
			}
		}
		putIfSet(o, "avgHR", lap, "avgHeartRate")
		putIfSet(o, "maxHR", lap, "maxHeartRate")
		if c, ok := fnum(lap, "avgCadence"); ok {
			frac, _ := fnum(lap, "avgFractionalCadence")
			cadence := c + frac
			// FIT stores running cadence as strides per minute; Garmin Connect shows steps per minute
			if foot {
				o.Set("cadenceSpm", jsRound(cadence*2))
			} else {
				o.Set("cadence", jsRound(cadence))
			}
		}
		putIfSet(o, "ascentM", lap, "totalAscent")
		putIfSet(o, "descentM", lap, "totalDescent")
		putIfSet(o, "avgPowerW", lap, "avgPower")
		// running form, in the names and units of the activity summary (FIT gives mm)
		if v, ok := fnum(lap, "avgStanceTime"); ok {
			o.Set("gctMs", jsRound(v))
		}
		if v, ok := fnum(lap, "avgVerticalRatio"); ok {
			o.Set("vertRatioPct", round(v, 1))
		}
		if v, ok := fnum(lap, "avgVerticalOscillation"); ok {
			o.Set("vertOscCm", round(v/10, 1))
		}
		if v, ok := fnum(lap, "avgStepLength"); ok {
			o.Set("strideCm", round(v/10, 1))
		}
		if s := enumName("intensity", lap["intensity"]); s != "" {
			o.Set("intensity", s)
		}
		if s := enumName("lapTrigger", lap["lapTrigger"]); s != "" {
			o.Set("trigger", s)
		}
		// the step of the planned workout: the reps of one drill share it
		putIfSet(o, "step", lap, "wktStepIndex")
		if swim {
			putSwimNumbers(lap, o, speed, hasSpeed)
		}
		laps = append(laps, o)
	}
	out := newObj().Set("activityId", activityID)
	if sport != "" {
		out.Set("sport", sport)
	}
	rows := make([]any, len(laps))
	for i, l := range laps {
		rows[i] = l
	}
	out.Set("laps", rows)
	if sport == "running" {
		runNumbers(out, laps)
		out.Set("plan", runPlan(fit))
	}
	if swim {
		out.Set("sets", swimSets(fit["lapMesgs"]))
	}
	return out
}

// runPlan: the plan of a run against its laps, with a pace as "m:ss"; nil without a plan.
func runPlan(fit fitFile) any {
	name, steps, ok := planSteps(fit, nil)
	if !ok {
		return nil
	}
	var laps []planLap
	for i, l := range fit["lapMesgs"] {
		pl := planLap{lap: i + 1, intensity: enumName("intensity", l["intensity"])}
		if isInteger(l["wktStepIndex"]) {
			pl.step = fptr(l, "wktStepIndex")
		}
		pl.metres = fptr(l, "totalDistance")
		pl.seconds = fptr(l, "totalTimerTime")
		if _, ok := fnum(l, "enhancedAvgSpeed"); ok {
			pl.speed = fptr(l, "enhancedAvgSpeed")
		} else {
			pl.speed = fptr(l, "avgSpeed")
		}
		if c := fptr(l, "avgCadence"); c != nil {
			v := *c
			if f := fptr(l, "avgFractionalCadence"); f != nil {
				v += *f
			}
			pl.cadence = &v
		}
		pl.hr = fptr(l, "avgHeartRate")
		pl.power = fptr(l, "avgPower")
		laps = append(laps, pl)
	}
	rows := []any{}
	for _, r := range planOfLaps(steps, laps) {
		o := newObj().Set("lap", float64(r.lap)).Set("step", r.step)
		if r.intensity != "" {
			o.Set("intensity", r.intensity)
		}
		isPace := r.target != nil && r.target.zone == nil && r.target.typ == "pace"
		switch {
		case r.target == nil:
			o.Set("target", nil)
		case r.target.zone != nil:
			o.Set("target", newObj().Set("type", r.target.typ).Set("zone", *r.target.zone))
		case isPace:
			o.Set("target", newObj().Set("type", r.target.typ).Set("low", hms(r.target.low)).Set("high", hms(r.target.high)).Set("unit", r.target.unit))
		default:
			o.Set("target", newObj().Set("type", r.target.typ).Set("low", r.target.low).Set("high", r.target.high).Set("unit", r.target.unit))
		}
		switch {
		case r.done == nil:
			o.Set("done", nil)
		case isPace:
			o.Set("done", hms(*r.done))
		default:
			o.Set("done", *r.done)
		}
		if r.verdict == "" {
			o.Set("verdict", nil)
		} else {
			o.Set("verdict", r.verdict)
		}
		o.Set("off", ptrOrNull(r.off))
		rows = append(rows, o)
	}
	return newObj().Set("name", name).Set("laps", rows)
}

// putSwimNumbers: what only a swim lap has. A rest lap has no pace, and its 0 strokes and lengths are not a count.
func putSwimNumbers(lap fitMesg, o *Obj, speed float64, hasSpeed bool) {
	// km is rounded to 10 m, too coarse for one length of 25 m
	if d, ok := fnum(lap, "totalDistance"); ok {
		o.Set("metres", round(d, 1))
	}
	if hasSpeed && speed > 0 {
		o.Set("swimPace", swimPaceText(100/speed))
	}
	if s := enumName("swimStroke", lap["swimStroke"]); s != "" {
		o.Set("stroke", s)
	}
	if v, ok := fnum(lap, "numActiveLengths"); ok && v > 0 {
		o.Set("lengths", v)
	}
	if v, ok := fnum(lap, "avgSwolf"); ok && v > 0 {
		o.Set("swolf", v)
	}
	strokes, ok := fnum(lap, "totalStrokes")
	if !ok {
		strokes, ok = fnum(lap, "totalCycles")
	}
	if ok && strokes > 0 {
		o.Set("strokes", strokes)
	}
}

// swimSets: the repeats of a swim: laps in a row of one distance, stroke and intensity. pct is the
// last repeat's pace against the first, in %: above 0 is slower.
func swimSets(raw []fitMesg) []any {
	type rep struct {
		metres    float64
		stroke    string
		intensity any
		speed     float64
		swolf     any
	}
	var reps []rep
	for _, lap := range raw {
		d, _ := fnum(lap, "totalDistance")
		speed, _ := lapSpeed(lap)
		r := rep{metres: round(d, 1), stroke: enumName("swimStroke", lap["swimStroke"]), intensity: lap["intensity"], speed: speed}
		if v, ok := fnum(lap, "avgSwolf"); ok && v > 0 {
			r.swolf = v
		}
		if r.metres > 0 && r.speed > 0 {
			reps = append(reps, r)
		}
	}
	var groups [][]rep
	for _, r := range reps {
		if n := len(groups); n > 0 {
			first := groups[n-1][0]
			if first.metres == r.metres && first.stroke == r.stroke && first.intensity == r.intensity {
				groups[n-1] = append(groups[n-1], r)
				continue
			}
		}
		groups = append(groups, []rep{r})
	}
	out := []any{}
	for _, g := range groups {
		if len(g) <= 1 {
			continue
		}
		first := 100 / g[0].speed
		last := g[len(g)-1]
		end := 100 / last.speed
		o := newObj().Set("reps", float64(len(g))).Set("metres", g[0].metres)
		if g[0].stroke != "" {
			o.Set("stroke", g[0].stroke)
		}
		o.Set("firstPace", swimPaceText(first)).Set("lastPace", swimPaceText(end))
		o.Set("pct", round((end-first)/first*100, 1))
		o.Set("firstSwolf", g[0].swolf).Set("lastSwolf", last.swolf)
		out = append(out, o)
	}
	return out
}

// pctOrNull: a percentage with 1 decimal; null when it applies but the data cannot give it.
func pctOrNull(v *float64) any {
	if v == nil {
		return nil
	}
	return round(*v, 1)
}

// runNumbers adds the numbers of a run that the coach prompts quote: half split and HR drift; reps
// and fades of a workout.
func runNumbers(out *Obj, laps []*Obj) {
	if s := splitOf(laps); s != nil {
		out.Set("split", newObj().Set("firstPace", paceText(s.first)).Set("secondPace", paceText(s.second)).
			Set("kind", s.kind).Set("hrDriftPct", pctOrNull(s.drift)))
	} else {
		out.Set("split", nil)
	}
	w := workOf(laps)
	if w == nil {
		return
	}
	fades := []any{}
	for _, f := range w.fades {
		o := newObj()
		if f.step != nil {
			o.Set("step", *f.step)
		}
		o.Set("reps", float64(f.reps)).Set("firstPace", paceText(f.first)).Set("lastPace", paceText(f.last)).Set("pct", pctOrNull(f.pct))
		fades = append(fades, o)
	}
	work := newObj().Set("reps", float64(w.reps)).Set("pace", paceText(w.pace))
	if w.hr == nil {
		work.Set("avgHR", nil)
	} else {
		work.Set("avgHR", jsRound(*w.hr))
	}
	work.Set("fade", fades)
	out.Set("work", work)
}

// The FIT wkt_step_target value of a rep range: the SDK's enum does not have it.
const targetReps = 23

var stepNumbers = []string{"intensity", "durationType", "durationValue", "targetType", "targetValue",
	"customTargetValueLow", "customTargetValueHigh", "exerciseCategory", "exerciseName"}

// keyPart prints a value as a JavaScript template string does.
func keyPart(v any, present bool) string {
	if !present {
		return "undefined"
	}
	return jsString(v)
}

// planSteps: the plan the watch ran, from the workout messages: its name (nil without one) and its
// steps, in FIT units; not ok without a workout or a step. A step with a field of the wrong type is
// left out.
func planSteps(fit fitFile, stepNames map[string]string) (name any, steps []planStep, ok bool) {
	for _, m := range fit["workoutStepMesgs"] {
		bad := false
		for _, f := range stepNumbers {
			if v, present := m[f]; present {
				if _, isNum := v.(float64); !isNum {
					bad = true
				}
			}
		}
		if bad || !isInteger(m["messageIndex"]) {
			continue
		}
		s := planStep{index: m["messageIndex"].(float64)}
		s.intensity = enumName("intensity", m["intensity"])
		s.durationType = enumName("wktStepDuration", m["durationType"])
		s.durationValue = rawPtr(m, "durationValue")
		if t, isNum := m["targetType"].(float64); isNum && t == targetReps {
			s.targetType = "reps"
		} else {
			s.targetType = enumName("wktStepTarget", m["targetType"])
		}
		s.targetValue = rawPtr(m, "targetValue")
		s.targetLow = rawPtr(m, "customTargetValueLow")
		s.targetHigh = rawPtr(m, "customTargetValueHigh")
		if category, present := m["exerciseCategory"]; present {
			sub, subPresent := m["exerciseName"]
			stepName, has := stepNames[keyPart(category, true)+"/"+keyPart(sub, subPresent)]
			s.exercise = exerciseName(category, sub, stepName, has)
			s.hasExercise = true
		}
		steps = append(steps, s)
	}
	w := fit["workoutMesgs"]
	if len(w) == 0 || len(steps) == 0 {
		return nil, nil, false
	}
	if n, isText := w[0]["wktName"].(string); isText {
		name = n
	}
	return name, steps, true
}

// rawPtr: a number of a message as it is (also NaN or an infinite value of a float field).
func rawPtr(m fitMesg, name string) *float64 {
	f, ok := m[name].(float64)
	if !ok {
		return nil
	}
	return &f
}

// first is the first value of an array field; present is false when the message has no such field.
func first(m fitMesg, name string) (v any, present bool) {
	a, ok := m[name].([]any)
	if !ok || len(a) == 0 {
		return nil, false
	}
	// a null inside an array prints as "null" in a key and reads as no value elsewhere
	return a[0], true
}

func setKey(s fitMesg) string {
	c, cp := first(s, "category")
	sub, sp := first(s, "categorySubtype")
	return keyPart(c, cp) + "/" + keyPart(sub, sp)
}

func setName(s fitMesg, stepNames map[string]string) string {
	c, _ := first(s, "category")
	sub, _ := first(s, "categorySubtype")
	stepName, has := stepNames[setKey(s)]
	return exerciseName(c, sub, stepName, has)
}

func setTypeIs(s fitMesg, t float64) bool {
	f, ok := s["setType"].(float64)
	return ok && f == t
}

// realSets: the sets of the workout. The watch opens one more set when the workout ends (no exercise,
// no reps, no weight, nothing after it): that set and what follows it are not part of the workout.
func realSets(sets []fitMesg, stepNames map[string]string) []fitMesg {
	isEmpty := func(s fitMesg) bool {
		reps, _ := fnum(s, "repetitions")
		weight, _ := fnum(s, "weight")
		return setTypeIs(s, setTypeActive) && setName(s, stepNames) == "Unknown exercise" && !(reps > 0) && !(weight > 0)
	}
	lastReal := -1
	for i, s := range sets {
		if setTypeIs(s, setTypeActive) && !isEmpty(s) {
			lastReal = i
		}
	}
	for i, s := range sets {
		if i > lastReal && setTypeIs(s, setTypeActive) {
			return sets[:i]
		}
	}
	return sets
}

func musclesOf(list any) []any {
	out := []any{}
	a, _ := list.([]any)
	for _, m := range a {
		if s, ok := m.(string); ok && jsTrim(s) != "" {
			out = append(out, wordsOf(s))
		}
	}
	return out
}

type exerciseGroup struct {
	o    *Obj
	sets []*Obj
}

// groupSets: one entry per exercise, in the order first done; a rest period becomes restSec on the set
// before it. Muscles come from Garmin's exercise catalogue, when there is one.
func groupSets(sets []fitMesg, stepNames map[string]string, catalogue *Obj) []*exerciseGroup {
	byKey := map[string]*exerciseGroup{}
	var order []*exerciseGroup
	var previous *Obj
	for _, s := range realSets(sets, stepNames) {
		if !setTypeIs(s, setTypeActive) {
			if d, ok := fnum(s, "duration"); previous != nil && setTypeIs(s, setTypeRest) && ok {
				previous.Set("restSec", jsRound(d))
			}
			continue
		}
		category, _ := first(s, "category")
		subtype, _ := first(s, "categorySubtype")
		key := setKey(s)
		ex := byKey[key]
		if ex == nil {
			cat := categoryConst(category)
			o := newObj().Set("exercise", setName(s, stepNames))
			if cat != "" {
				o.Set("category", wordsOf(cat))
			} else {
				o.Set("category", "Unknown")
			}
			// exercises without a subtype are listed under the category's own name, e.g. PLANK/PLANK
			if cat != "" && catalogue != nil {
				name := exerciseConst(category, subtype)
				if name == "" {
					name = cat
				}
				if entry := asObj(field(field(catalogue.V(cat), "exercises"), name)); entry != nil {
					o.Set("primaryMuscles", musclesOf(entry.V("primaryMuscles")))
					o.Set("secondaryMuscles", musclesOf(entry.V("secondaryMuscles")))
				}
			}
			ex = &exerciseGroup{o: o}
			byKey[key] = ex
			order = append(order, ex)
		}
		set := newObj()
		putIfSet(set, "reps", s, "repetitions")
		if w, ok := fnum(s, "weight"); ok && w > 0 {
			set.Set("kg", round(w, 1))
		}
		if d, ok := fnum(s, "duration"); ok {
			set.Set("seconds", jsRound(d))
		}
		ex.sets = append(ex.sets, set)
		previous = set
	}
	return order
}

// setsOf is the getActivitySets answer.
func setsOf(fit fitFile, activityID float64, catalogue *Obj) *Obj {
	stepNames := map[string]string{}
	for _, t := range fit["exerciseTitleMesgs"] {
		if step, ok := t["wktStepName"].(string); ok {
			c, cp := t["exerciseCategory"]
			n, np := t["exerciseName"]
			stepNames[keyPart(c, cp)+"/"+keyPart(n, np)] = step
		}
	}
	sets := fit["setMesgs"]
	exercises := []any{}
	for _, e := range groupSets(sets, stepNames, catalogue) {
		list := make([]any, len(e.sets))
		for i, s := range e.sets {
			list[i] = s
		}
		e.o.Set("sets", list)
		if kg, reps, ok := topSet(e.sets); ok {
			e.o.Set("top", newObj().Set("kg", kg).Set("reps", reps))
			if best, ok := bestE1rm(e.sets); ok {
				e.o.Set("e1rmKg", round(best, 1))
			} else {
				e.o.Set("e1rmKg", nil)
			}
		}
		exercises = append(exercises, e.o)
	}
	out := newObj().Set("activityId", activityID).Set("exercises", exercises)
	name, steps, ok := planSteps(fit, stepNames)
	if !ok {
		return out.Set("plan", nil)
	}
	var done []planSet
	for _, s := range realSets(sets, stepNames) {
		if !setTypeIs(s, setTypeActive) {
			continue
		}
		done = append(done, planSet{step: rawPtr(s, "wktStepIndex"), exercise: setName(s, stepNames),
			reps: rawPtr(s, "repetitions"), seconds: rawPtr(s, "duration")})
	}
	rows := []any{}
	for _, r := range planOfSets(steps, done) {
		rows = append(rows, r.toObj())
	}
	return out.Set("plan", newObj().Set("name", name).Set("exercises", rows))
}
