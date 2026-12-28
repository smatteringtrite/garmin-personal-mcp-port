package main

import (
	"math"
	"regexp"
	"strings"
)

func putRounded(from, to *Obj, name, as string, decimals int) {
	if v, ok := isNumber(from.V(name)); ok {
		if decimals == 0 {
			to.Set(as, jsRound(v))
		} else {
			to.Set(as, round(v, decimals))
		}
	}
}

// copyField copies a value that is there (not null).
func copyField(from, to *Obj, name, as string) {
	if v := from.V(name); v != nil {
		to.Set(as, v)
	}
}

var bestEfforts = [][2]string{{"1000", "1k"}, {"1609", "mile"}, {"5000", "5k"}, {"10000", "10k"}, {"21098", "half"}, {"42195", "marathon"}}

// summarize is the compact activity summary of listActivities.
func summarize(a *Obj) *Obj {
	o := newObj()
	copyField(a, o, "activityId", "id")
	copyField(a, o, "activityName", "name")
	if typeKey, ok := asString(field(a.V("activityType"), "typeKey")); ok {
		o.Set("type", typeKey)
	}
	// Garmin's sport number is the SDK sport
	if isInteger(a.V("sportTypeId")) {
		if n, ok := fitEnum("sport", a.V("sportTypeId")); ok {
			o.Set("sport", n.Raw)
		}
	}
	copyField(a, o, "startTimeLocal", "start")
	distM := asDouble(a.V("distance"), 0)
	durS := asDouble(a.V("movingDuration"), asDouble(a.V("duration"), 0))
	if distM > 0 {
		o.Set("km", round(distM/1000, 2))
	}
	if durS > 0 {
		o.Set("duration", hms(durS))
	}
	if distM > 0 && durS > 0 {
		o.Set("pace", paceText(durS/(distM/1000)))
	}
	copyField(a, o, "averageHR", "avgHR")
	copyField(a, o, "maxHR", "maxHR")
	copyField(a, o, "averageRunningCadenceInStepsPerMinute", "cadenceSpm")
	copyField(a, o, "elevationGain", "ascentM")

	// moving time is near zero for racket sports or strength: the elapsed time is the session length
	elapsedS := asDouble(a.V("duration"), 0)
	if elapsedS-durS >= 60 {
		o.Set("elapsed", hms(elapsedS))
	}
	if s, ok := asString(field(a.V("eventType"), "typeKey")); ok && s == "race" {
		o.Set("race", true)
	}
	putRounded(a, o, "activityTrainingLoad", "trainingLoad", 1)
	putRounded(a, o, "aerobicTrainingEffect", "aerobicTE", 1)
	putRounded(a, o, "anaerobicTrainingEffect", "anaerobicTE", 1)
	if v := a.V("trainingEffectLabel"); v != nil {
		o.Set("teLabel", strings.ToLower(jsString(v)))
	}
	if a.Has("hrTimeInZone_1") {
		zones := make([]any, 5)
		for i := range zones {
			zones[i] = jsRound(asDouble(a.V("hrTimeInZone_"+string(rune('1'+i))), 0))
		}
		o.Set("hrZonesSec", zones)
	}
	putRounded(a, o, "calories", "calories", 0)
	copyField(a, o, "moderateIntensityMinutes", "moderateMinutes")
	copyField(a, o, "vigorousIntensityMinutes", "vigorousMinutes")
	putRounded(a, o, "averageSwolf", "swolf", 0)
	if pool := asDouble(a.V("poolLength"), 0); pool > 0 {
		// shortcut of the original: assumes Garmin's centimetres (2500 = 25 m)
		o.Set("poolLengthM", round(pool/100, 1))
	}
	copyField(a, o, "activeLengths", "lengths")
	putRounded(a, o, "strokes", "strokes", 0)
	copyField(a, o, "differenceBodyBattery", "bodyBatteryDelta")
	copyField(a, o, "steps", "steps")
	putRounded(a, o, "avgPower", "avgPowerW", 0)
	putRounded(a, o, "normPower", "normPowerW", 0)
	// mountain-bike dynamics
	putRounded(a, o, "grit", "grit", 1)
	putRounded(a, o, "avgFlow", "flow", 1)
	putRounded(a, o, "avgStrideLength", "strideCm", 1)
	putRounded(a, o, "avgGroundContactTime", "gctMs", 0)
	putRounded(a, o, "avgVerticalOscillation", "vertOscCm", 1)
	putRounded(a, o, "avgVerticalRatio", "vertRatioPct", 1)
	if gap := asDouble(a.V("avgGradeAdjustedSpeed"), 0); gap > 0 {
		o.Set("gap", paceText(1000/gap))
	}

	best := newObj()
	for _, e := range bestEfforts {
		if s := asDouble(a.V("fastestSplit_"+e[0]), 0); s > 0 {
			best.Set(e[1], hms(s))
		}
	}
	if best.Len() > 0 {
		o.Set("best", best)
	}

	// Run Walk Run sessions: pace of the run segments only, and the time spent walking
	splits, _ := asArray(a.V("splitSummaries"))
	for _, split := range splits {
		typ, _ := asString(field(split, "splitType"))
		speed := asDouble(field(split, "averageSpeed"), 0)
		runWalk := func() *Obj {
			// a value that is there and is not an object would be kept by the original; Garmin sends none
			rw := asObj(o.V("runWalk"))
			if rw == nil {
				rw = newObj()
				o.Set("runWalk", rw)
			}
			return rw
		}
		if typ == "RWD_RUN" && speed > 0 {
			rw := runWalk()
			rw.Set("runPace", paceText(1000/speed))
			rw.Set("runKm", round(asDouble(field(split, "distance"), 0)/1000, 2))
		} else if typ == "RWD_WALK" {
			runWalk().Set("walkTime", hms(asDouble(field(split, "duration"), 0)))
		}
	}
	return o
}

var indoorTypes = map[string]bool{"indoor_cycling": true, "virtual_ride": true, "treadmill_running": true, "indoor_rowing": true}

// withRideNumbers adds a ride's km/h, ascent per hour and easy (Z1-2) and hard (Z4-5) zone share.
func withRideNumbers(row *Obj) *Obj {
	if s, ok := row.V("sport").(string); !ok || s != "cycling" {
		return row
	}
	hours := seconds(row.V("duration")) / 3600
	if km, ok := isNumber(row.V("km")); ok && hours > 0 {
		row.Set("kmh", round(km/hours, 1))
	}
	typ := ""
	if v := row.V("type"); v != nil {
		typ = jsString(v)
	}
	if !indoorTypes[typ] {
		if ascent, ok := isNumber(row.V("ascentM")); ok && hours > 0 {
			row.Set("ascentMPerHour", round(ascent/hours, 0))
		}
	}
	if zones, ok := asArray(row.V("hrZonesSec")); ok {
		total := 0.0
		sec := make([]float64, len(zones))
		for i, z := range zones {
			sec[i], _ = isNumber(z)
			total += sec[i]
		}
		share := func(a, b int) (float64, bool) {
			if !(total > 0) {
				return 0, false
			}
			return (sec[a] + sec[b]) / total * 100, true
		}
		if len(sec) >= 5 {
			if v, ok := share(0, 1); ok {
				row.Set("easyZonePct", round(v, 0))
			}
			if v, ok := share(3, 4); ok {
				row.Set("hardZonePct", round(v, 0))
			}
		}
	}
	return row
}

var sleepHours = [][2]string{{"sleepTimeSeconds", "sleepH"}, {"deepSleepSeconds", "deepH"}, {"lightSleepSeconds", "lightH"}, {"remSleepSeconds", "remH"}, {"awakeSleepSeconds", "awakeH"}}

// sleepSummary is the compact sleep row of getSleep; Garmin's night is about 3,000 characters.
func sleepSummary(night any) *Obj {
	n := asObj(night)
	if n == nil {
		n = newObj()
	}
	o := newObj()
	copyField(n, o, "calendarDate", "date")
	// a night without sleep has no calendarDate, but its sleep need names the night
	if !o.Has("date") {
		if need := asObj(n.V("sleepNeed")); need != nil {
			copyField(need, o, "calendarDate", "date")
		}
	}
	putLocalTime(n, o, "sleepStartTimestampLocal", "bedtime")
	putLocalTime(n, o, "sleepEndTimestampLocal", "wake")
	for _, h := range sleepHours {
		if s, ok := isNumber(n.V(h[0])); ok {
			o.Set(h[1], round(s/3600, 2))
		}
	}
	if overall := asObj(field(n.V("sleepScores"), "overall")); overall != nil {
		copyField(overall, o, "value", "sleepScore")
		copyField(overall, o, "qualifierKey", "sleepQuality")
	}
	if need, ok := isNumber(field(n.V("sleepNeed"), "actual")); ok {
		o.Set("needH", round(need/60, 2))
	}
	putRounded(n, o, "avgHeartRate", "avgHR", 0)
	putRounded(n, o, "averageSpO2Value", "avgSpO2", 0)
	putRounded(n, o, "lowestSpO2Value", "lowestSpO2", 0)
	putRounded(n, o, "averageRespirationValue", "avgRespiration", 1)
	putRounded(n, o, "awakeCount", "awakeCount", 0)
	putRounded(n, o, "avgSleepStress", "avgSleepStress", 1)
	copyField(n, o, "sleepScoreFeedback", "feedback")
	return o
}

// nightRow: the night's summary, or only its date when Garmin has no sleep for it.
func nightRow(date string, s *Obj) *Obj {
	row := newObj().Set("date", date)
	if s != nil && s.Has("sleepH") {
		for _, k := range s.Keys() {
			row.Set(k, s.V(k))
		}
	}
	return row
}

// putLocalTime: a *Local timestamp is local wall time encoded as epoch ms: read as UTC, it gives the local HH:mm.
func putLocalTime(from, to *Obj, name, as string) {
	f, ok := finiteNumber(from.V(name))
	if !ok {
		return
	}
	ms := math.Trunc(f)
	if math.Abs(ms) > 8.64e15 {
		return
	}
	minutes := int(math.Floor(math.Mod(math.Mod(ms, dayMs)+dayMs, dayMs) / 60000))
	h, m := minutes/60, minutes%60
	to.Set(as, string([]byte{byte('0' + h/10), byte('0' + h%10), ':', byte('0' + m/10), byte('0' + m%10)}))
}

// isRecordID: the `id` of a daily record (a night of sleep): a Garmin key that helps no answer.
func isRecordID(key string, _ any) bool { return key == "id" }

// The private keys are those of the original's 0.20.0 (its src/private-fields.ts), which hides more than 0.13.0.

// profileNames: the details of a person that Garmin gives in a profile.
const profileNames = `garminGUID|userName|fullName|firstName|lastName|emailAddress|email|phoneNumber|birthDate|profileIm(age|g)\w*`

// profileKeys: an object that has one of these is a profile.
var profileKeys = regexp.MustCompile(`(?i)^(` + profileNames + `)$`)

// privateKeys: the details of a person, and ids of the user, their devices and daily records, at any
// depth: they help no answer and identify the user.
var privateKeys = regexp.MustCompile(`(?i)^(` + profileNames + `|userProfile(Pk|Id)|userId|profileId|owner\w*|userInfoDto|displayName|deviceId|unitId|serialNumber|userDailySummaryId|uuid|samplePk)$`)

// keysOfProfile are private only in a profile or beside its `userData`: elsewhere they can be an activity or a place.
var keysOfProfile = regexp.MustCompile(`(?i)^(id|location)$`)

// isProfile: the object has the details of a person, or holds them in its `userData`.
func isProfile(o *Obj) bool {
	for _, k := range o.Keys() {
		if k == "userData" || profileKeys.MatchString(k) {
			return true
		}
	}
	return false
}

// byDevice: each key of the object is the id of the device in its value. The answer gets a list in
// its place, because such a key is a device id too.
func byDevice(o *Obj) bool {
	for _, k := range o.Keys() {
		switch id := field(o.V(k), "deviceId").(type) {
		case float64:
			if jsNumber(id) != k {
				return false
			}
		case string:
			if id != k {
				return false
			}
		default:
			return false
		}
	}
	return o.Len() > 0
}

// toJSON is a tool result: the JSON without the private keys and without the keys `drop` names.
func toJSON(value any, drop func(key string, v any) bool) string {
	dropped := func(holder *Obj, k string, v any) bool {
		return privateKeys.MatchString(k) || (drop != nil && drop(k, v)) || (keysOfProfile.MatchString(k) && isProfile(holder))
	}
	// an object of dropped keys only, at any depth, goes too; not an empty {} itself
	// each object is judged once: a deep answer is not walked again at every level
	known := map[*Obj]bool{}
	var emptied func(v any) bool
	emptied = func(v any) bool {
		o := asObj(v)
		if o == nil || o.Len() == 0 {
			return false
		}
		if e, ok := known[o]; ok {
			return e
		}
		e := true
		for _, k := range o.Keys() {
			x := o.V(k)
			if !(dropped(o, k, x) || emptied(x)) {
				e = false
				break
			}
		}
		known[o] = e
		return e
	}
	var filter func(v any) any
	filter = func(v any) any {
		switch x := v.(type) {
		case *Obj:
			if byDevice(x) {
				devices := make([]any, 0, x.Len())
				for _, k := range x.Keys() {
					devices = append(devices, x.V(k))
				}
				return filter(devices)
			}
			out := newObj()
			for _, k := range x.Keys() {
				e := x.V(k)
				if dropped(x, k, e) || emptied(e) {
					continue
				}
				out.Set(k, filter(e))
			}
			return out
		case []any:
			// an item of ids only leaves its array (a null would count as an entry)
			out := []any{}
			for _, e := range x {
				if !emptied(e) {
					out = append(out, filter(e))
				}
			}
			return out
		}
		return v
	}
	// the root always stays, so the answer is JSON
	return stringify(filter(value))
}

// firstArray: the activity list inside Garmin's answer when it is not a bare array.
func firstArray(json any) ([]any, bool) {
	o := asObj(json)
	if o == nil {
		return nil, false
	}
	for _, k := range []string{"activityList", "activities", "items", "data"} {
		if a, ok := asArray(o.V(k)); ok {
			return a, true
		}
	}
	return nil, false
}
