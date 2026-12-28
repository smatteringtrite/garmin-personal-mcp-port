package main

// The calculations of the original's src/analytics that the data tools use: the split and the work
// laps of a run, the plan of a run against its laps, the top set and the plan of a strength session.

import (
	"math"
	"sort"
	"strconv"
	"strings"
)

// seconds reads "1:02:03", "5:07" or "5:07/km"; 0 for anything else.
func seconds(v any) float64 {
	s, ok := v.(string)
	if !ok {
		return 0
	}
	s = strings.TrimSuffix(s, "/km")
	parts := strings.Split(s, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0
	}
	total := 0.0
	for i, p := range parts {
		if p == "" || (i > 0 && len(p) > 2) {
			return 0
		}
		for _, c := range p {
			if c < '0' || c > '9' {
				return 0
			}
		}
		n, _ := strconv.ParseFloat(p, 64)
		total = total*60 + n
	}
	return total
}

func pad2(n float64) string {
	s := jsNumber(n)
	if len(s) < 2 {
		return "0" + s
	}
	return s
}

// hms prints seconds as "m:ss" or "h:mm:ss".
func hms(sec float64) string {
	s := jsRound(sec)
	h := math.Floor(s / 3600)
	m := math.Floor(math.Mod(s, 3600) / 60)
	r := math.Mod(s, 60)
	if h > 0 {
		return jsNumber(h) + ":" + pad2(m) + ":" + pad2(r)
	}
	return jsNumber(m) + ":" + pad2(r)
}

func paceText(sec float64) string     { return hms(sec) + "/km" }
func swimPaceText(sec float64) string { return hms(sec) + "/100 m" }

var otherIntensity = map[string]bool{"warmup": true, "cooldown": true, "rest": true, "recovery": true}
var workIntensity = map[string]bool{"active": true, "interval": true}

func strOf(v any) string {
	s, _ := v.(string)
	return s
}

type splitResult struct {
	first, second float64
	kind          string
	drift         *float64
}

// splitOf: the pace of the first and the second half of the distance, from the laps. "even" is within
// 1%. The warm-up, cool-down, rest and recovery laps of a structured run are left out. With HR on
// every lap, drift is the drop in % of speed per heartbeat from the first to the second half.
func splitOf(laps []*Obj) *splitResult {
	type part struct {
		km, sec float64
		hr      float64
		hasHR   bool
	}
	var parts []part
	for _, l := range laps {
		if otherIntensity[strOf(l.V("intensity"))] {
			continue
		}
		sec := seconds(l.V("time"))
		// the lap distance is rounded to 10 m: time over the watch's pace is finer
		pace := seconds(l.V("pace"))
		km := 0.0
		if pace > 0 {
			km = sec / pace
		} else if f, ok := isNumber(l.V("km")); ok {
			km = f
		}
		p := part{km: km, sec: sec}
		if hr, ok := isNumber(l.V("avgHR")); ok && hr > 0 {
			p.hr, p.hasHR = hr, true
		}
		if p.km > 0 && p.sec > 0 {
			parts = append(parts, p)
		}
	}
	if len(parts) < 2 {
		return nil
	}
	total := 0.0
	for _, l := range parts {
		total += l.km
	}
	half := total / 2
	var fKm, fSec, fBeats, sKm, sSec, sBeats, done float64
	allHR := true
	for _, l := range parts {
		// a lap across the middle counts for its share on each side
		before := math.Max(0, math.Min(l.km, half-done))
		ratio := before / l.km
		fKm += before
		fSec += l.sec * ratio
		fBeats += l.sec * ratio * l.hr
		sKm += l.km - before
		sSec += l.sec * (1 - ratio)
		sBeats += l.sec * (1 - ratio) * l.hr
		done += l.km
		if !l.hasHR {
			allHR = false
		}
	}
	first := fSec / fKm
	second := sSec / sKm
	diff := (second - first) / first
	r := &splitResult{first: first, second: second}
	switch {
	case math.Abs(diff) <= 0.01:
		r.kind = "even"
	case diff < 0:
		r.kind = "negative"
	default:
		r.kind = "positive"
	}
	if allHR {
		d := (1 - sKm/sBeats/(fKm/fBeats)) * 100
		r.drift = &d
	}
	return r
}

// Shorter work laps are not reps: an open step of the workout gives a lap of a few metres and seconds.
const (
	minRepKm  = 0.02
	minRepSec = 8
)

// alike: reps are alike when their distances, or their times, differ by at most 15%.
func alike(v []float64) bool {
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, x := range v {
		lo = math.Min(lo, x)
		hi = math.Max(hi, x)
	}
	return hi <= lo*1.15
}

type fade struct {
	step  *float64
	reps  int
	first float64
	last  float64
	pct   *float64
}

type workResult struct {
	reps  int
	pace  float64
	hr    *float64
	fades []fade
}

// workOf: the work part of a structured workout: its active and interval laps of 20 m and 8 s or
// more, when the laps also mark another part (warm-up, rest, recovery, cool-down).
func workOf(laps []*Obj) *workResult {
	other := false
	for _, l := range laps {
		if otherIntensity[strOf(l.V("intensity"))] {
			other = true
		}
	}
	if !other {
		return nil
	}
	type rep struct {
		l       *Obj
		km, sec float64
	}
	var work []rep
	for _, l := range laps {
		if !workIntensity[strOf(l.V("intensity"))] {
			continue
		}
		km, _ := isNumber(l.V("km"))
		x := rep{l: l, km: km, sec: seconds(l.V("time"))}
		if x.km >= minRepKm && x.sec >= minRepSec {
			// the lap distance is rounded to 10 m: the pace that the watch gives is finer for a short rep
			if p := seconds(l.V("pace")); p > 0 {
				x.km = x.sec / p
			}
			work = append(work, x)
		}
	}
	if len(work) == 0 {
		return nil
	}
	var sec, km float64
	for _, x := range work {
		sec += x.sec
		km += x.km
	}
	res := &workResult{reps: len(work), pace: sec / km}
	allHR := true
	hrSum := 0.0
	for _, x := range work {
		f, ok := isNumber(x.l.V("avgHR"))
		if !ok {
			allHR = false
			break
		}
		hrSum += f * x.sec
	}
	if allHR {
		v := hrSum / sec
		res.hr = &v
	}
	// one fade per step with more than one rep; without steps on every work lap, one for all of them
	allSteps := true
	for _, x := range work {
		if _, ok := isNumber(x.l.V("step")); !ok {
			allSteps = false
		}
	}
	type group struct {
		step *float64
		reps []rep
	}
	var groups []*group
	if allSteps {
		byStep := map[float64]*group{}
		for _, x := range work {
			s, _ := isNumber(x.l.V("step"))
			g := byStep[s]
			if g == nil {
				step := s
				g = &group{step: &step}
				byStep[s] = g
				groups = append(groups, g)
			}
			g.reps = append(g.reps, x)
		}
	} else {
		groups = []*group{{reps: work}}
	}
	res.fades = []fade{}
	for _, g := range groups {
		if len(g.reps) <= 1 {
			continue
		}
		a := g.reps[0].sec / g.reps[0].km
		lastRep := g.reps[len(g.reps)-1]
		b := lastRep.sec / lastRep.km
		var kms, secs []float64
		for _, x := range g.reps {
			kms = append(kms, x.km)
			secs = append(secs, x.sec)
		}
		f := fade{step: g.step, reps: len(g.reps), first: a, last: b}
		if alike(kms) || alike(secs) {
			p := (b - a) / a * 100
			f.pct = &p
		}
		res.fades = append(res.fades, f)
	}
	return res
}

// ---- the plan of a run against its laps

// planStep is a step of the plan the watch ran, in FIT units, with FIT enum names in lower case.
type planStep struct {
	index         float64
	intensity     string // "" when the file has none
	durationType  string
	durationValue *float64
	targetType    string
	targetValue   *float64
	targetLow     *float64
	targetHigh    *float64
	exercise      string
	hasExercise   bool
}

// planLap is a lap of a run, in FIT units, for the plan step it was run for.
type planLap struct {
	lap       int
	step      *float64
	intensity string
	metres    *float64
	seconds   *float64
	speed     *float64
	cadence   *float64
	hr        *float64
	power     *float64
}

const (
	minPlanMetres = 15
	minPlanSec    = 8
)

var targetNames = map[string]string{"speed": "pace", "heart_rate": "heart_rate", "cadence": "cadence", "power": "power"}

// The plausible range of a target in the unit shown; outside it the conversion is likely wrong.
var plausible = map[string][2]float64{"/km": {120, 900}, "bpm": {30, 230}, "W": {1, 2000}, "spm": {60, 250}}

func positive(v *float64) *float64 {
	if v != nil && *v > 0 {
		return v
	}
	return nil
}

func paceOf(speed float64) float64 { return jsRound(1000 / speed) }

type lapTarget struct {
	typ       string
	zone      *float64
	low, high float64
	unit      string
}

type lapTargetResult struct {
	target lapTarget
	done   *float64
	value  *float64
}

func targetOf(s *planStep, l planLap) *lapTargetResult {
	typ, ok := targetNames[s.targetType]
	if !ok {
		return nil
	}
	if s.targetValue != nil && *s.targetValue != 0 && !math.IsNaN(*s.targetValue) {
		return &lapTargetResult{target: lapTarget{typ: typ, zone: s.targetValue}}
	}
	if s.targetLow == nil || s.targetHigh == nil {
		return nil
	}
	lo, hi := *s.targetLow, *s.targetHigh
	if typ == "pace" {
		// a speed of 0 has no pace
		if lo <= 0 || hi <= 0 {
			return nil
		}
		r := &lapTargetResult{target: lapTarget{typ: typ, low: paceOf(lo / 1000), high: paceOf(hi / 1000), unit: "/km"}}
		if sp := positive(l.speed); sp != nil {
			d := paceOf(*sp)
			r.done = &d
		}
		return r
	}
	if typ == "cadence" {
		r := &lapTargetResult{target: lapTarget{typ: typ, low: lo * 2, high: hi * 2, unit: "spm"}}
		if raw := positive(l.cadence); raw != nil {
			spm := *raw * 2
			d := jsRound(spm)
			// judged on the value before rounding: the shown spm is rounded
			r.done, r.value = &d, &spm
		}
		return r
	}
	offset, pct, unit, lapValue := 1000.0, "%ftp", "W", l.power
	if typ == "heart_rate" {
		offset, pct, unit, lapValue = 100, "%max", "bpm", l.hr
	}
	if lo <= offset || hi <= offset {
		return &lapTargetResult{target: lapTarget{typ: typ, low: lo, high: hi, unit: pct}}
	}
	return &lapTargetResult{target: lapTarget{typ: typ, low: lo - offset, high: hi - offset, unit: unit}, done: positive(lapValue)}
}

type lapPlanRow struct {
	lap       int
	step      float64
	intensity string
	target    *lapTarget
	done      *float64
	verdict   string // "" is null
	off       *float64
}

// planOfLaps: one row per lap that has a plan step, in lap order.
func planOfLaps(steps []planStep, laps []planLap) []lapPlanRow {
	byIndex := map[float64]*planStep{}
	for i := range steps {
		byIndex[steps[i].index] = &steps[i]
	}
	rows := []lapPlanRow{}
	for _, l := range laps {
		if l.step == nil {
			continue
		}
		row := lapPlanRow{lap: l.lap, step: *l.step, intensity: l.intensity}
		s := byIndex[*l.step]
		var t *lapTargetResult
		if s != nil {
			t = targetOf(s, l)
		}
		if t == nil {
			rows = append(rows, row)
			continue
		}
		target := t.target
		row.target = &target
		row.done = t.done
		if target.zone != nil || t.done == nil {
			rows = append(rows, row)
			continue
		}
		limits := plausible[target.unit]
		metres, secs := 0.0, 0.0
		if l.metres != nil {
			metres = *l.metres
		}
		if l.seconds != nil {
			secs = *l.seconds
		}
		short := metres < minPlanMetres || secs < minPlanSec
		out := func(v float64) bool { return v < limits[0] || v > limits[1] }
		if short || out(target.low) || out(target.high) {
			rows = append(rows, row)
			continue
		}
		// a pace range runs from slow (low) to fast (high)
		a, b := math.Min(target.low, target.high), math.Max(target.low, target.high)
		v := *t.done
		if t.value != nil {
			v = *t.value
		}
		off := 0.0
		if v < a {
			off = v - a
		} else if v > b {
			off = v - b
		}
		if off == 0 {
			row.verdict = "hit"
		} else {
			row.verdict = "miss"
		}
		// a miss by less than 0.05 keeps its side, so off is never 0 on a miss
		r := jsRound(off*10) / 10
		if r == 0 {
			switch {
			case off > 0:
				r = 0.1
			case off < 0:
				r = -0.1
			default:
				r = 0
			}
		}
		row.off = &r
		rows = append(rows, row)
	}
	return rows
}

// ---- strength

// epley: the estimated 1RM, only for sets of 1 to 12 reps.
func epley(kg, reps float64) (float64, bool) {
	if reps >= 1 && reps <= 12 && kg > 0 {
		return kg * (1 + reps/30), true
	}
	return 0, false
}

func numOr0(o *Obj, k string) float64 {
	f, _ := isNumber(o.V(k))
	return f
}

// topSet: the heaviest done set of 1 to 12 reps, then the most reps; without one, the heaviest done set.
func topSet(sets []*Obj) (kg, reps float64, ok bool) {
	var weighted []*Obj
	for _, s := range sets {
		if numOr0(s, "kg") > 0 && numOr0(s, "reps") > 0 {
			weighted = append(weighted, s)
		}
	}
	heaviest := func(list []*Obj) *Obj {
		if len(list) == 0 {
			return nil
		}
		c := append([]*Obj{}, list...)
		sort.SliceStable(c, func(i, j int) bool {
			if numOr0(c[i], "kg") != numOr0(c[j], "kg") {
				return numOr0(c[i], "kg") > numOr0(c[j], "kg")
			}
			return numOr0(c[i], "reps") > numOr0(c[j], "reps")
		})
		return c[0]
	}
	var upTo12 []*Obj
	for _, s := range weighted {
		if numOr0(s, "reps") <= 12 {
			upTo12 = append(upTo12, s)
		}
	}
	top := heaviest(upTo12)
	if top == nil {
		top = heaviest(weighted)
	}
	if top == nil {
		return 0, 0, false
	}
	return numOr0(top, "kg"), numOr0(top, "reps"), true
}

// bestE1rm: the best Epley e1RM of the done sets of 1 to 12 reps with weight.
func bestE1rm(sets []*Obj) (float64, bool) {
	best, found := math.Inf(-1), false
	for _, s := range sets {
		if v, ok := epley(numOr0(s, "kg"), numOr0(s, "reps")); ok {
			best = math.Max(best, v)
			found = true
		}
	}
	return best, found
}

// planSet is an active set and the index of the plan step it was done for.
type planSet struct {
	step     *float64
	exercise string
	reps     *float64
	seconds  *float64
}

// completed: a set is done when it has reps, or a time and no reps. 0 reps was not done.
func (s planSet) completed() bool {
	if s.reps != nil {
		return *s.reps > 0
	}
	return s.seconds != nil && *s.seconds > 0
}

type plannedRepsT struct {
	low  float64
	high *float64
}

type planRow struct {
	exercise       string
	steps          []float64
	plannedSets    *float64
	plannedReps    *plannedRepsT
	plannedRestSec []*float64
	hasRest        bool
	doneSets       int
	reps           []*float64
	repsNull       bool
	verdict        string
	why            []string
	over           int
	extra          float64
	part           string
	notInPlan      bool
	restPause      bool
	judged         []float64
}

const repeatSteps = "repeat_until_steps_cmplt"

func plannedRepsOf(s *planStep) *plannedRepsT {
	if s.durationType == "reps" && s.durationValue != nil {
		v := *s.durationValue
		return &plannedRepsT{low: v, high: &v}
	}
	if s.targetType != "reps" || s.targetLow == nil {
		return nil
	}
	top := 0.0
	if s.targetValue != nil {
		top = *s.targetValue
	}
	r := &plannedRepsT{low: *s.targetLow}
	if top > 0 && top >= *s.targetLow {
		r.high = &top
	}
	return r
}

// The longest rest inside a rest-pause group, in ms: a longer one makes straight sets.
const pauseMs = 20_000

func orElse(v *float64, d float64) float64 {
	if v != nil {
		return *v
	}
	return d
}

// restPauseSteps: the exercise steps done as rest-pause, with the sets of one group.
func restPauseSteps(steps []planStep, byIndex map[float64]*planStep) map[float64]float64 {
	out := map[float64]float64{}
	for i := range steps {
		r := &steps[i]
		n := orElse(r.targetValue, 0)
		if r.durationType != repeatSteps || n != math.Trunc(n) || math.IsInf(n, 0) || n < 2 {
			continue
		}
		from := orElse(r.durationValue, r.index)
		var inner []*planStep
		for j := range steps {
			if steps[j].index >= from && steps[j].index < r.index {
				inner = append(inner, &steps[j])
			}
		}
		var work, pause *planStep
		for _, s := range inner {
			if work == nil && s.intensity == "active" && s.hasExercise && s.exercise != "" {
				work = s
			}
			if pause == nil && s.intensity == "rest" {
				pause = s
			}
		}
		after := byIndex[r.index+1]
		short := pause != nil && (pause.durationType == "open" ||
			(pause.durationType == "time" && orElse(pause.durationValue, math.Inf(1)) <= pauseMs))
		long := after != nil && after.intensity == "rest" && after.durationType == "time" && orElse(after.durationValue, 0) > pauseMs
		if len(inner) == 2 && work != nil && short && long {
			out[work.index] = n
		}
	}
	return out
}

// restSecOf: the value of a rest step in seconds, nil when open; nothing for a step that is not a rest.
func restSecOf(r *planStep) []*float64 {
	if r == nil || r.intensity != "rest" {
		return nil
	}
	if r.durationType == "time" && r.durationValue != nil {
		v := *r.durationValue / 1000
		return []*float64{&v}
	}
	return []*float64{nil}
}

func restsAfter(s *planStep, steps []planStep, byIndex map[float64]*planStep) []*float64 {
	out := restSecOf(byIndex[s.index+1])
	var closest *planStep
	for i := range steps {
		r := &steps[i]
		if r.durationType == repeatSteps && r.index > s.index && orElse(r.durationValue, r.index) <= s.index {
			if closest == nil || r.index < closest.index {
				closest = r
			}
		}
	}
	if closest == nil {
		return out
	}
	for i := range steps {
		x := &steps[i]
		if x.index > s.index && x.index < closest.index && x.intensity != "rest" {
			return out
		}
	}
	return append(out, restSecOf(byIndex[closest.index+1])...)
}

func sameRest(a, b *float64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b || (math.IsNaN(*a) && math.IsNaN(*b))
}

type stepKey struct {
	has bool
	v   float64
}

func keyOfStep(p *float64) stepKey {
	if p == nil {
		return stepKey{}
	}
	return stepKey{true, *p}
}

// planOfSets: one row per planned exercise, in plan order, with the planned and done sets and reps,
// then one row per done exercise whose sets point at no exercise step.
func planOfSets(steps []planStep, sets []planSet) []*planRow {
	byIndex := map[float64]*planStep{}
	for i := range steps {
		byIndex[steps[i].index] = &steps[i]
	}
	// the times each step runs: the repeats of every block around it
	times := map[float64]float64{}
	for _, s := range steps {
		times[s.index] = 1
	}
	for _, r := range steps {
		if r.durationType != repeatSteps {
			continue
		}
		from := orElse(r.durationValue, r.index)
		n := orElse(r.targetValue, 0)
		count := 1.0
		if n == math.Trunc(n) && !math.IsInf(n, 0) && n > 0 {
			count = n
		}
		for _, s := range steps {
			if s.index >= from && s.index < r.index {
				times[s.index] *= count
			}
		}
	}
	planned := map[string]*planRow{}
	var plannedOrder []*planRow
	rowOf := map[stepKey]*planRow{}
	groups := restPauseSteps(steps, byIndex)
	for i := range steps {
		s := &steps[i]
		part := ""
		if s.intensity == "warmup" || s.intensity == "cooldown" {
			part = s.intensity
		}
		if !s.hasExercise || s.exercise == "" || !(part != "" || s.intensity == "active") {
			continue
		}
		reps := plannedRepsOf(s)
		isTimed := s.durationType == "time"
		var partKey, repsKey any
		if part != "" {
			partKey = part
		}
		if reps != nil {
			o := newObj().Set("low", reps.low)
			if reps.high != nil {
				o.Set("high", *reps.high)
			} else {
				o.Set("high", nil)
			}
			repsKey = o
		}
		key := stringify([]any{s.exercise, partKey, repsKey, isTimed})
		row := planned[key]
		if row == nil {
			zero := 0.0
			row = &planRow{exercise: s.exercise, plannedSets: &zero, plannedReps: reps, hasRest: true,
				plannedRestSec: []*float64{}, repsNull: isTimed, why: []string{}, part: part}
			planned[key] = row
			plannedOrder = append(plannedOrder, row)
		}
		row.steps = append(row.steps, s.index)
		if _, ok := groups[s.index]; ok {
			row.restPause = true
		}
		for _, sec := range restsAfter(s, steps, byIndex) {
			found := false
			for _, have := range row.plannedRestSec {
				if sameRest(have, sec) {
					found = true
				}
			}
			if !found {
				row.plannedRestSec = append(row.plannedRestSec, sec)
			}
		}
		*row.plannedSets += times[s.index]
		rowOf[stepKey{true, s.index}] = row
	}
	notInPlan := map[string]*planRow{}
	var notInPlanOrder []*planRow
	position := map[stepKey]int{}
	for _, set := range sets {
		k := keyOfStep(set.step)
		at := position[k]
		position[k] = at + 1
		if !set.completed() {
			continue
		}
		var row *planRow
		if set.step != nil {
			row = rowOf[k]
		}
		if row == nil {
			row = notInPlan[set.exercise]
			if row == nil {
				row = &planRow{exercise: set.exercise, why: []string{}, notInPlan: true}
				notInPlan[set.exercise] = row
				notInPlanOrder = append(notInPlanOrder, row)
			}
		}
		row.doneSets++
		if !row.repsNull {
			row.reps = append(row.reps, set.reps)
		}
		// a rest-pause mini set is short on purpose: only the first set of each group is judged on reps
		n, grouped := 0.0, false
		if set.step != nil {
			n, grouped = groups[*set.step]
		}
		if set.reps != nil && (!grouped || math.Mod(float64(at), n) == 0) {
			row.judged = append(row.judged, *set.reps)
		}
	}
	for _, row := range plannedOrder {
		if row.part != "" {
			continue
		}
		done := row.judged
		if row.repsNull {
			done = nil
		}
		if float64(row.doneSets) < *row.plannedSets {
			row.why = append(row.why, "sets")
		}
		if row.plannedReps != nil {
			for _, r := range done {
				if r < row.plannedReps.low {
					row.why = append(row.why, "reps")
					break
				}
			}
		}
		if len(row.why) > 0 {
			row.verdict = "miss"
		} else {
			row.verdict = "hit"
		}
		row.extra = math.Max(0, float64(row.doneSets)-*row.plannedSets)
		if row.plannedReps != nil && row.plannedReps.high != nil {
			for _, r := range done {
				if r > *row.plannedReps.high {
					row.over++
				}
			}
		}
	}
	return append(plannedOrder, notInPlanOrder...)
}

func ptrOrNull(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}

// toObj prints a row with the keys in the order of the original.
func (r *planRow) toObj() *Obj {
	o := newObj().Set("exercise", r.exercise)
	steps := []any{}
	for _, s := range r.steps {
		steps = append(steps, s)
	}
	o.Set("steps", steps)
	o.Set("plannedSets", ptrOrNull(r.plannedSets))
	if r.plannedReps != nil {
		o.Set("plannedReps", newObj().Set("low", r.plannedReps.low).Set("high", ptrOrNull(r.plannedReps.high)))
	} else {
		o.Set("plannedReps", nil)
	}
	if r.hasRest {
		rests := []any{}
		for _, s := range r.plannedRestSec {
			rests = append(rests, ptrOrNull(s))
		}
		o.Set("plannedRestSec", rests)
	}
	o.Set("doneSets", float64(r.doneSets))
	if r.repsNull {
		o.Set("reps", nil)
	} else {
		reps := []any{}
		for _, x := range r.reps {
			reps = append(reps, ptrOrNull(x))
		}
		o.Set("reps", reps)
	}
	if r.verdict == "" {
		o.Set("verdict", nil)
	} else {
		o.Set("verdict", r.verdict)
	}
	why := []any{}
	for _, w := range r.why {
		why = append(why, w)
	}
	o.Set("why", why)
	o.Set("over", float64(r.over))
	o.Set("extra", r.extra)
	if r.part != "" {
		o.Set("part", r.part)
	}
	if r.notInPlan {
		o.Set("notInPlan", true)
	}
	if r.restPause {
		o.Set("restPause", true)
	}
	return o
}
