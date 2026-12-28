package main

// Tests of the behaviour with wrong, oversized or hostile input: answers from the network, files in
// the data folder, tool arguments.

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestBaseURLMustBeHTTPS(t *testing.T) {
	good := []string{"https://personal.connectapi.garmin.com", "http://127.0.0.1:8080", "http://localhost:1", "http://[::1]:9", "https://example.com/prefix"}
	bad := []string{"http://personal.connectapi.garmin.com", "http://evil.example", "ftp://x", "personal.connectapi.garmin.com", "", "https://user:pw@host", "https://host/?x=1", "https://host/#f", "https://", "http://127.0.0.1.evil.example", "file:///etc/passwd"}
	for _, u := range good {
		if err := checkBaseURL(u); err != nil {
			t.Errorf("%s: %v", u, err)
		}
	}
	for _, u := range bad {
		if checkBaseURL(u) == nil {
			t.Errorf("%s must be refused", u)
		}
	}
	// the key never leaves for a refused base URL
	t.Setenv("HOME", t.TempDir())
	c := newGarminAPIClient(Config{BaseURL: "http://evil.example"})
	c.getenv = func(string) string { return "k" }
	if _, err := c.GetJSON(t.Context(), "/a", nil); err == nil || !strings.HasPrefix(err.Error(), "GARMIN_BASE_URL must be an https URL") {
		t.Fatalf("%v", err)
	}
}

func tokenThen(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == tokenPath {
			w.Write([]byte(`{"access_token":"t","expires_in":86400}`))
			return
		}
		h(w, r)
	}
}

func TestOversizedAnswersAreRefused(t *testing.T) {
	// an endless body: the client stops at its limit instead of filling the memory
	endless := func(w http.ResponseWriter, r *http.Request) {
		chunk := bytes.Repeat([]byte("a"), 1<<20)
		for i := 0; i < 200; i++ {
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
	}
	c, _ := testClient(t, tokenThen(endless), map[string]string{"GARMIN_PERSONAL_API_KEY": "k"})
	_, err := c.GetJSON(t.Context(), "/a", nil)
	if err == nil || err.Error() != "GET /a -> HTTP 200: the answer is larger than 64 MB and was not read" {
		t.Fatalf("%v", err)
	}
	if _, err = c.GetBytes(t.Context(), "/a", nil); err == nil || !strings.Contains(err.Error(), "larger than 128 MB") {
		t.Fatalf("%v", err)
	}
	// the token answer has a small limit
	c2, _ := testClient(t, endless, map[string]string{"GARMIN_PERSONAL_API_KEY": "k"})
	if _, err := c2.GetJSON(t.Context(), "/a", nil); err == nil || err.Error() != "Token response is larger than 1 MB (HTTP 200)" {
		t.Fatalf("%v", err)
	}
}

func TestTokenLifetimeIsCapped(t *testing.T) {
	for _, expires := range []string{"9007199254740991", "1e15", "999999999999", "86400", "-5", "0", `"abc"`} {
		var tokens int32
		c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == tokenPath {
				atomic.AddInt32(&tokens, 1)
				w.Write([]byte(`{"access_token":"t","expires_in":` + expires + `}`))
				return
			}
			w.Write([]byte(`{}`))
		}, map[string]string{"GARMIN_PERSONAL_API_KEY": "k"})
		start := time.Now()
		for i := 0; i < 3; i++ {
			if _, err := c.GetJSON(t.Context(), "/a", nil); err != nil {
				t.Fatal(err)
			}
		}
		// the token is kept (no request per call) and never for longer than 24 h
		if tokens != 1 {
			t.Errorf("expires_in %s: %d token requests", expires, tokens)
		}
		if ttl := c.expiresAt.Sub(start); ttl <= 0 || ttl > 24*time.Hour+time.Minute {
			t.Errorf("expires_in %s: kept for %v", expires, ttl)
		}
	}
}

func TestTokenRequestFollowsNoRedirect(t *testing.T) {
	var elsewhere int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&elsewhere, 1)
		w.Write([]byte(`{"access_token":"stolen"}`))
	}))
	defer other.Close()
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}, map[string]string{"GARMIN_PERSONAL_API_KEY": "k"})
	_, err := c.GetJSON(t.Context(), "/a", nil)
	if err == nil || !strings.HasPrefix(err.Error(), "Token request failed: HTTP 307") || elsewhere != 0 {
		t.Fatalf("%v (requests elsewhere: %d)", err, elsewhere)
	}
}

func TestRefusedKeyIsNotSentAgainAtOnce(t *testing.T) {
	var tokens int32
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&tokens, 1)
		w.WriteHeader(401)
	}, map[string]string{"GARMIN_PERSONAL_API_KEY": "revoked"})
	now := time.Now()
	c.now = func() time.Time { return now }
	var first string
	for i := 0; i < 5; i++ {
		_, err := c.GetJSON(t.Context(), "/a", nil)
		if err == nil || !strings.HasPrefix(err.Error(), "Token request failed: HTTP 401") {
			t.Fatalf("%v", err)
		}
		if i == 0 {
			first = err.Error()
		} else if err.Error() != first {
			t.Errorf("the answer changed: %v", err)
		}
	}
	if tokens != 1 {
		t.Errorf("token requests: %d", tokens)
	}
	// after the pause, and at once for another key, Garmin is asked again
	now = now.Add(refusedKeyBackoff + time.Second)
	c.GetJSON(t.Context(), "/a", nil)
	c.getenv = func(string) string { return "another" }
	c.GetJSON(t.Context(), "/a", nil)
	if tokens != 3 {
		t.Errorf("token requests: %d", tokens)
	}
}

func TestManyIntegerKeysAreFast(t *testing.T) {
	var b strings.Builder
	b.WriteString("{")
	for i := 300000; i > 0; i-- {
		fmt.Fprintf(&b, `"%d":1,`, i)
	}
	b.WriteString(`"x":1}`)
	start := time.Now()
	v, err := parseJSON([]byte(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	if keys := asObj(v).Keys(); keys[0] != "1" || keys[299999] != "300000" || keys[300000] != "x" {
		t.Error("order")
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("took %v", d)
	}
}

func TestDeepJSONFailsCleanly(t *testing.T) {
	if _, err := parseJSON([]byte(strings.Repeat("[", 5_000_000))); err == nil {
		t.Error("must fail")
	}
	deep := strings.Repeat(`{"a":`, 5000) + "1" + strings.Repeat("}", 5000)
	v, err := parseJSON([]byte(deep))
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if out := toJSON(v, nil); len(out) != len(deep) {
		t.Error("deep answer changed")
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("took %v", d)
	}
}

// fitWith builds a FIT file of n messages of one kind with a 2-byte message index each.
func fitWith(n int, global uint16) []byte {
	var body bytes.Buffer
	body.Write([]byte{0x40, 0, 0})
	binary.Write(&body, binary.LittleEndian, global)
	body.Write([]byte{1, 254, 2, 0x84})
	for i := 0; i < n; i++ {
		body.Write([]byte{0x00, byte(i), byte(i >> 8)})
	}
	hdr := []byte{12, 0x20, 0, 0, 0, 0, 0, 0, '.', 'F', 'I', 'T'}
	binary.LittleEndian.PutUint32(hdr[4:], uint32(body.Len()))
	all := append(hdr, body.Bytes()...)
	crc := fitCRC(0, all)
	return append(all, byte(crc), byte(crc>>8))
}

func TestFitMessageLimits(t *testing.T) {
	if f, err := decodeFIT(fitWith(20000, 19)); err != nil || len(f["lapMesgs"]) != 20000 {
		t.Fatalf("%v", err)
	}
	// millions of tiny messages: refused, not gigabytes of memory
	if _, err := decodeFIT(fitWith(3_000_000, 19)); err == nil || err.Error() != "the file has more than 20000 lapMesgs" {
		t.Fatalf("%v", err)
	}
	if _, err := decodeFIT(fitWith(2001, 27)); err == nil || err.Error() != "the file has more than 2000 workoutStepMesgs" {
		t.Fatalf("%v", err)
	}
	// the largest plan that is accepted is still judged quickly
	f, _ := decodeFIT(append(fitWith(2000, 27), fitWith(1, 26)...))
	for _, m := range f["workoutStepMesgs"] {
		m["durationType"], m["durationValue"], m["targetValue"] = 6.0, 0.0, 2.0
	}
	start := time.Now()
	setsOf(f, 1, nil)
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("took %v", d)
	}
}

func TestCorruptFitFilesFailCleanly(t *testing.T) {
	raw, _ := os.ReadFile("testdata/download.fit")
	for cut := 0; cut < len(raw); cut += 7 {
		decodeFIT(raw[:cut]) // must return, never crash
	}
	for i := 0; i < len(raw); i += 3 {
		b := append([]byte{}, raw...)
		b[i] ^= 0xff
		if f, err := decodeFIT(b); err == nil {
			lapsOf(f, 1)
			setsOf(f, 1, nil)
		}
	}
}

func TestSavedFitFileOverLimitIsRefused(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "fit"), 0o700)
	f, _ := os.Create(filepath.Join(dir, "fit", "7.fit"))
	f.Truncate(maxFitBytes + 1) // a sparse file
	f.Close()
	tools := newGarminTools(newGarminAPIClient(Config{BaseURL: "http://127.0.0.1:1", DataDir: dir}), dir)
	if _, err := tools.getActivityLaps(t.Context(), 7); err == nil || err.Error() != "The saved .FIT file of 7 is larger than 128 MB" {
		t.Fatalf("%v", err)
	}
}

func TestLogLinesCannotBeForged(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	logLine("INFO", "activityType x\n2026-01-01T00:00:00.000Z INFO forged \x1b[31m  end "+strings.Repeat("y", 5000))
	data, _ := os.ReadFile(filepath.Join(home, logDir, "garmin-personal-mcp.log"))
	if n := bytes.Count(data, []byte("\n")); n != 1 || bytes.ContainsAny(data[:len(data)-1], "\x1b\r\n") || len(data) > logMaxLine+100 {
		t.Errorf("%d lines, %d bytes: %q", n, len(data), data[:120])
	}
	// an open log and folder of an older version become private
	folder := filepath.Join(home, logDir)
	os.Chmod(folder, 0o755)
	os.Chmod(filepath.Join(folder, "garmin-personal-mcp.log"), 0o644)
	logLine("INFO", "x")
	for name, want := range map[string]os.FileMode{folder: 0o700, filepath.Join(folder, "garmin-personal-mcp.log"): 0o600} {
		if st, err := os.Stat(name); err != nil || st.Mode().Perm() != want {
			t.Errorf("%s: %v %v", name, st.Mode(), err)
		}
	}
	// a link in place of the log is not written through
	target := filepath.Join(home, "other.txt")
	os.WriteFile(target, []byte("keep"), 0o600)
	logFile := filepath.Join(home, logDir, "garmin-personal-mcp.log")
	os.Remove(logFile)
	os.Symlink(target, logFile)
	logLine("INFO", "x")
	if b, _ := os.ReadFile(target); string(b) != "keep" {
		t.Errorf("wrote through a link: %q", b)
	}
}

func TestCorruptCatalogueCacheIsReplaced(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "exercises.json"), []byte("{not json"), 0o600)
	tools := newGarminTools(newGarminAPIClient(Config{BaseURL: "http://127.0.0.1:1", DataDir: dir}), dir)
	good, _ := os.ReadFile("testdata/exercises.json")
	tools.api.http = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(good)), Header: http.Header{}}, nil
	})}
	cat, err := tools.exerciseCatalogue(t.Context())
	if err != nil || cat == nil || !cat.Has("BENCH_PRESS") {
		t.Fatalf("%v %v", cat != nil, err)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestZipBombIsRefused(t *testing.T) {
	// maxFitBytes+1 zeros compress to a few hundred KB
	var buf bytes.Buffer
	zw := newZip(&buf)
	w, _ := zw.Create("a.fit")
	zeros := make([]byte, 1<<20)
	for i := 0; i <= maxFitBytes>>20; i++ {
		w.Write(zeros)
	}
	zw.Close()
	if buf.Len() > 2<<20 {
		t.Fatalf("zip is %d bytes", buf.Len())
	}
	if _, err := unzipFit(buf.Bytes(), "9"); err == nil || err.Error() != "The .fit file in the download of activity 9 is larger than 128 MB" {
		t.Fatalf("%v", err)
	}
}

// ---- fuzzing: go test -fuzz=FuzzFit -fuzztime=60s

func FuzzFit(f *testing.F) {
	files, _ := filepath.Glob("testdata/fit/*.fit")
	for i, name := range files {
		if i%4 == 0 {
			b, _ := os.ReadFile(name)
			f.Add(b)
		}
	}
	cat, _ := os.ReadFile("testdata/exercises.json")
	parsed, _ := parseJSON(cat)
	catalogue := asObj(field(parsed, "categories"))
	f.Fuzz(func(t *testing.T, data []byte) {
		fit, err := decodeFIT(data)
		if err != nil {
			return
		}
		toJSON(lapsOf(fit, 1), nil)
		toJSON(setsOf(fit, 1, catalogue), nil)
	})
}

// privateKeyIn gives the first private key at any depth of a tool result, or "".
func privateKeyIn(v any) string {
	if list, ok := asArray(v); ok {
		for _, x := range list {
			if k := privateKeyIn(x); k != "" {
				return k
			}
		}
	}
	o := asObj(v)
	for _, k := range o.Keys() {
		if privateKeys.MatchString(k) {
			return k
		}
		if found := privateKeyIn(o.V(k)); found != "" {
			return found
		}
	}
	return ""
}

func FuzzJSON(f *testing.F) {
	for _, s := range []string{`{"a":[1,2,{"userId":1}],"10":null,"s":"x\u0000"}`, `[1e400,-0,"\ud800"]`, `{"activityId":1,"distance":"5","splitSummaries":[{"splitType":"RWD_RUN","averageSpeed":2}]}`, `{"sleepNeed":{"actual":1},"sleepScores":{"overall":{"value":1}}}`, `{"id":1,"userData":{"birthDate":"x"},"d":{"5":{"deviceId":5,"unitId":2,"x":1}}}`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		v, err := parseJSON(data)
		if err != nil {
			return
		}
		out := toJSON(v, isRecordID)
		// the answer is JSON again, without private keys
		again, err := parseJSON([]byte(out))
		if err != nil {
			t.Fatalf("output is not JSON: %v\n%s", err, out)
		}
		if k := privateKeyIn(again); k != "" {
			t.Fatalf("output has the private key %q\n%s", k, out)
		}
		if o := asObj(v); o != nil {
			toJSON(withRideNumbers(summarize(o)), nil)
			toJSON(nightRow("2026-01-01", sleepSummary(o)), nil)
		}
	})
}

func FuzzArguments(f *testing.F) {
	schema, _ := parseJSON([]byte(`{"type":"object","properties":{"activityId":{"type":"integer"},"raw":{"type":"boolean"},"names":{"type":"array","items":{"type":"string"}},"path":{"type":"string"}},"required":["activityId"]}`))
	f.Add([]byte(`{"activityId":5,"names":["a"],"path":"/x?y=%zz&a=1"}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		a, err := validateArgs("tool", asObj(schema), data)
		if err != nil {
			return
		}
		toQueryString(parseForm(a.str("path")))
		isDate(a.str("path"))
		jsNumber(a.num("activityId"))
	})
}

func FuzzZip(f *testing.F) {
	z, _ := os.ReadFile("testdata/download.zip")
	f.Add(z)
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 1<<20 {
			return
		}
		unzipFit(data, "1")
	})
}

func newZip(w io.Writer) *zip.Writer { return zip.NewWriter(w) }

// FuzzFitBody fuzzes the records of a file inside a correct header and CRC, which FuzzFit rarely passes.
func FuzzFitBody(f *testing.F) {
	files, _ := filepath.Glob("testdata/fit/*.fit")
	for i, name := range files {
		if i%3 == 0 {
			b, _ := os.ReadFile(name)
			if len(b) > 16 {
				f.Add(b[int(b[0]) : len(b)-2])
			}
		}
	}
	cat, _ := os.ReadFile("testdata/exercises.json")
	parsed, _ := parseJSON(cat)
	catalogue := asObj(field(parsed, "categories"))
	f.Fuzz(func(t *testing.T, body []byte) {
		hdr := []byte{12, 0x20, 0, 0, 0, 0, 0, 0, '.', 'F', 'I', 'T'}
		binary.LittleEndian.PutUint32(hdr[4:], uint32(len(body)))
		all := append(hdr, body...)
		crc := fitCRC(0, all)
		fit, err := decodeFIT(append(all, byte(crc), byte(crc>>8)))
		if err != nil {
			return
		}
		laps := toJSON(lapsOf(fit, 1), nil)
		sets := toJSON(setsOf(fit, 1, catalogue), nil)
		for _, out := range []string{laps, sets} {
			if _, err := parseJSON([]byte(out)); err != nil {
				t.Fatalf("output is not JSON: %v", err)
			}
		}
	})
}
