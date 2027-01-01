package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestJSNumber(t *testing.T) {
	cases := map[float64]string{
		0: "0", 1: "1", -1.5: "-1.5", 0.1: "0.1", 1e21: "1e+21", 1e20: "100000000000000000000", 1e-7: "1e-7",
		0.000001: "0.000001", 123456789012345680000: "123456789012345680000", 1.5e300: "1.5e+300",
		0.30000000000000004: "0.30000000000000004", 72500: "72500", 9007199254740992: "9007199254740992", 2.5e-10: "2.5e-10",
	}
	for f, want := range cases {
		if got := jsNumber(f); got != want {
			t.Errorf("jsNumber(%v) = %s, want %s", f, got, want)
		}
	}
	if jsNumber(math.Copysign(0, -1)) != "0" {
		t.Error("-0 must print as 0")
	}
}

func TestRounding(t *testing.T) {
	if jsRound(2.5) != 3 || jsRound(-2.5) != -2 || jsRound(0.49999999999999994) != 0 || jsRound(-0.4) != 0 {
		t.Error("jsRound differs from Math.round")
	}
	if round(25.966666, 1) != 26 || round(1.005, 2) != 1 || round(2.345, 2) != 2.35 {
		t.Errorf("round: %v %v %v", round(25.966666, 1), round(1.005, 2), round(2.345, 2))
	}
	if hms(330.4) != "5:30" || hms(3723) != "1:02:03" || hms(59.5) != "1:00" || seconds("1:02:03") != 3723 || seconds("5:07/km") != 307 || seconds("5:123") != 0 || seconds("x") != 0 {
		t.Error("hms or seconds")
	}
}

func TestParseAndStringify(t *testing.T) {
	in := `{"b":1,"10":"x","2":"y","a":{"t":"q\"\\\n\u0001 <é😀>\u2028"},"n":[1.0,1e2,null,true]}`
	v, err := parseJSON([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"2":"y","10":"x","b":1,"a":{"t":"q\"\\\n\u0001 <é😀>` + "\u2028" + `"},"n":[1,100,null,true]}`
	if got := stringify(v); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if _, err := parseJSON([]byte(`{"a":1} x`)); err == nil {
		t.Error("data after the value must fail")
	}
}

func TestToJSONDropsPrivateKeys(t *testing.T) {
	v, _ := parseJSON([]byte(`{"userId":1,"ownerFullName":"n","keep":{"deviceId":2,"x":1},"gone":{"uuid":"u","deep":{"samplePk":1}},"list":[{"userProfilePk":1},{"ok":1},{}],"id":7,"empty":{}}`))
	if got, want := toJSON(v, nil), `{"keep":{"x":1},"list":[{"ok":1},{}],"id":7,"empty":{}}`; got != want {
		t.Errorf("got %s", got)
	}
	if got, want := toJSON(v, isRecordID), `{"keep":{"x":1},"list":[{"ok":1},{}],"empty":{}}`; got != want {
		t.Errorf("got %s", got)
	}
}

// The answers of the original's 0.20.0 for the same input.
func TestToJSONHidesProfiles(t *testing.T) {
	cases := [][2]string{
		// a profile: the person, and the `id` and `location` beside those details
		{`{"id":99,"userName":"u","fullName":"F L","firstName":"F","lastName":"L","emailAddress":"e","email":"e","phoneNumber":"5","birthDate":"1980-01-01","garminGUID":"g","profileImageUrlLarge":"i","location":"Town","vo2":50}`, `{"vo2":50}`},
		{`{"id":99,"Location":"Town","userData":{"birthDate":"1980-01-01","weight":70000}}`, `{"userData":{"weight":70000}}`},
		// an activity keeps its `id` and `location`
		{`{"id":7,"location":"Park","activityName":"Run","emails":3}`, `{"id":7,"location":"Park","activityName":"Run","emails":3}`},
		// device numbers, also as the keys of an object
		{`{"devices":[{"deviceId":5,"serialNumber":"S1","unitId":77,"model":"FR"}],"lastSync":{"3471234567":{"deviceId":3471234567,"battery":80},"5":{"deviceId":"5","battery":70}}}`, `{"devices":[{"model":"FR"}],"lastSync":[{"battery":70},{"battery":80}]}`},
		{`{"5":{"deviceId":6,"battery":1},"7":{"battery":2}}`, `{"5":{"battery":1},"7":{"battery":2}}`},
		{`{"9":{"deviceId":9}}`, `[]`},
	}
	for _, c := range cases {
		v, err := parseJSON([]byte(c[0]))
		if err != nil {
			t.Fatal(err)
		}
		if got := toJSON(v, nil); got != c[1] {
			t.Errorf("%s:\n got  %s\n want %s", c[0], got, c[1])
		}
	}
}

func TestErrorAnswersHideProfiles(t *testing.T) {
	var body string
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case tokenPath:
			w.Write([]byte(`{"access_token":"tok-123456","expires_in":86400}`))
			return
		case "/broken": // HTTP 200, and not JSON
		default:
			w.WriteHeader(404)
		}
		w.Write([]byte(body))
	}, map[string]string{"GARMIN_PERSONAL_API_KEY": longKey})
	check := func(path, answer, want string) {
		t.Helper()
		body = answer
		if _, err := c.GetJSON(t.Context(), path, nil); err == nil || err.Error() != want {
			t.Errorf("%s:\n got  %v\n want %s", answer, err, want)
		}
	}
	check("/a", `{"message":"not found","emailAddress":"me@example.com","userData":{"birthDate":"1980-01-01"}}`, `GET /a -> HTTP 404: {"message":"not found"}`)
	// cut off: the private keys cannot be found, so nothing of it is shown
	check("/a", ` {"message":"not found","emailAddress":"me@exam`, `GET /a -> HTTP 404: JSON that cannot be read`)
	check("/broken", `{"emailAddress":"me@example.com"`, `Response is not JSON: JSON that cannot be read`)
	// other text stays: it says what went wrong
	check("/a", `<h1>down</h1>`, `GET /a -> HTTP 404: <h1>down</h1>`)
}

func TestQueryEncoding(t *testing.T) {
	q := toQueryString([]kv{{"a", "x y+z"}, {"skip", "  "}, {"é", "~*-._/"}})
	if q != "?a=x+y%2Bz&%C3%A9=%7E*-._%2F" {
		t.Error(q)
	}
	got := parseForm("?a=%20x%2B&b=1+2&=n&c&bad=%zz")
	if len(got) != 5 || got[0] != (kv{"a", " x+"}) || got[1] != (kv{"b", "1 2"}) || got[2] != (kv{"", "n"}) || got[3] != (kv{"c", ""}) || got[4] != (kv{"bad", "%zz"}) {
		t.Errorf("%v", got)
	}
}

func TestDates(t *testing.T) {
	if !isDate("2024-02-29") || isDate("2026-02-29") || isDate("2026-1-01") || isDate(" 2026-01-01") || isDate("2026-13-01") {
		t.Error("isDate")
	}
	if addDays("2026-12-31", 1) != "2027-01-01" || addDays("2024-03-01", -1) != "2024-02-29" {
		t.Error("addDays")
	}
	if err := checkRange("2026-11-01", "2026-11-15", rangeDays); err == nil || err.Error() != "A range has at most 14 days; this one has 15. Ask for it in parts." {
		t.Errorf("%v", err)
	}
	if checkRange("2026-01-01", "2026-11-15", math.Inf(1)) != nil || checkRange("2026-11-02", "2026-11-01", 14) == nil {
		t.Error("checkRange")
	}
}

func TestConfigPrecedence(t *testing.T) {
	env := map[string]string{"HOME": "/h"}
	t.Setenv("HOME", "/h")
	c := loadConfig(func(k string) string { return env[k] })
	if c.BaseURL != "https://personal.connectapi.garmin.com" || c.APIKeyFile != "/h/.config/garmin-mcp/api-key" || c.DataDir != "/h/workspace/garmin-data" {
		t.Errorf("%+v", c)
	}
	env = map[string]string{"GARMIN_BASE_URL": "http://x", "GARMIN_API_KEY_FILE": "/k", "GARMIN_DATA_DIR": "/d"}
	if c := loadConfig(func(k string) string { return env[k] }); c != (Config{"http://x", "/k", "/d"}) {
		t.Errorf("%+v", c)
	}
	// "~" is the home folder, and a path is always absolute
	cwd, _ := os.Getwd()
	for value, want := range map[string]string{"~": "/h", "~/a/../b": "/h/b", "~other/x": filepath.Join(cwd, "~other/x"), "rel": filepath.Join(cwd, "rel"), "/dev/fd/3": "/dev/fd/3"} {
		env = map[string]string{"GARMIN_API_KEY_FILE": value, "GARMIN_DATA_DIR": value}
		if c := loadConfig(func(k string) string { return env[k] }); c.APIKeyFile != want || c.DataDir != want {
			t.Errorf("%s: %+v", value, c)
		}
	}
}

// a long key, as Garmin's: nothing may cut it
var longKey = strings.Repeat("Ab3-_", 26) + "xyz"

func testClient(t *testing.T, handler http.HandlerFunc, env map[string]string) (*GarminAPIClient, *httptest.Server) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	c := newGarminAPIClient(Config{BaseURL: srv.URL, APIKeyFile: filepath.Join(t.TempDir(), "api-key"), DataDir: t.TempDir()})
	c.getenv = func(k string) string { return env[k] }
	return c, srv
}

func TestTokenFlowAndRetry(t *testing.T) {
	if len(longKey) != 133 {
		t.Fatal(len(longKey))
	}
	var tokens, calls int32
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == tokenPath {
			if r.Method != http.MethodPost || r.Header.Get("Authorization") != "ApiKey "+longKey {
				w.WriteHeader(401)
				return
			}
			n := atomic.AddInt32(&tokens, 1)
			w.Write([]byte(`{"access_token":"tok` + string(rune('0'+n)) + `","expires_in":86400}`))
			return
		}
		n := atomic.AddInt32(&calls, 1)
		if n == 2 {
			// the token expired on Garmin's side: one new token, one retry
			w.WriteHeader(401)
			return
		}
		w.Write([]byte(`{"auth":"` + r.Header.Get("Authorization") + `","q":"` + r.URL.RawQuery + `"}`))
	}, map[string]string{"GARMIN_PERSONAL_API_KEY": " " + longKey + "\n"})
	v, err := c.GetJSON(t.Context(), "/a", []kv{{"date", "2026-11-15"}})
	if err != nil || stringify(v) != `{"auth":"Bearer tok1","q":"date=2026-11-15"}` {
		t.Fatalf("%v %v", stringify(v), err)
	}
	v, err = c.GetJSON(t.Context(), "/a", nil)
	if err != nil || stringify(v) != `{"auth":"Bearer tok2","q":""}` {
		t.Fatalf("%v %v", stringify(v), err)
	}
	if tokens != 2 {
		t.Errorf("token requests: %d", tokens)
	}
	for _, bad := range []string{"no-slash", "/a/../b", "/x://y"} {
		if _, err := c.GetJSON(t.Context(), bad, nil); err == nil || err.Error() != "path must be a relative API path starting with '/'" {
			t.Errorf("%s: %v", bad, err)
		}
	}
}

func TestKeyNeverInErrorsOrLog(t *testing.T) {
	// a server that echoes the request, as a proxy error page can
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(403)
		w.Write([]byte("denied: " + r.Header.Get("Authorization")))
	}, map[string]string{"GARMIN_PERSONAL_API_KEY": longKey})
	_, err := c.GetJSON(t.Context(), "/a", nil)
	if err == nil || strings.Contains(err.Error(), longKey) || !strings.Contains(err.Error(), "ApiKey ***") {
		t.Fatalf("%v", err)
	}
	if !strings.HasPrefix(err.Error(), "Token request failed: HTTP 403") || !strings.Contains(err.Error(), "incorrect, expired or revoked") {
		t.Errorf("an auth failure must not read as a network error: %v", err)
	}
	// a network failure names the host and is not an auth failure
	c.config.BaseURL = "http://127.0.0.1:1"
	c.refusedErr = nil // the refused key would not be sent again for a minute
	_, err = c.GetJSON(t.Context(), "/a", nil)
	if err == nil || !strings.HasPrefix(err.Error(), "Network error obtaining token: ") || !strings.HasSuffix(err.Error(), "(host 127.0.0.1)") || strings.Contains(err.Error(), longKey) {
		t.Fatalf("%v", err)
	}
	log, _ := os.ReadFile(filepath.Join(homeDir(), logDir, "garmin-personal-mcp.log"))
	if strings.Contains(string(log), longKey) {
		t.Error("the key is in the log")
	}
}

func TestKeySources(t *testing.T) {
	var got atomic.Value
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == tokenPath {
			got.Store(r.Header.Get("Authorization"))
			w.Write([]byte(`"plain-token"`))
			return
		}
		w.Write([]byte(`{}`))
	}, map[string]string{})
	if _, err := c.GetJSON(t.Context(), "/a", nil); err == nil || !strings.HasPrefix(err.Error(), "No API key: set GARMIN_PERSONAL_API_KEY or create ") {
		t.Fatalf("%v", err)
	}
	os.WriteFile(c.config.APIKeyFile, []byte("file-key\n"), 0o600)
	if _, err := c.GetJSON(t.Context(), "/a", nil); err != nil || got.Load() != "ApiKey file-key" {
		t.Fatalf("%v %v", err, got.Load())
	}
	// the environment comes before the file
	c.clearToken()
	c.getenv = func(k string) string { return map[string]string{"GARMIN_PERSONAL_API_KEY": "env-key"}[k] }
	if _, err := c.GetJSON(t.Context(), "/a", nil); err != nil || got.Load() != "ApiKey env-key" {
		t.Fatalf("%v %v", err, got.Load())
	}
	c.clearToken()
	c.getenv = func(k string) string { return map[string]string{"GARMIN_PERSONAL_API_KEY": "two words"}[k] }
	if _, err := c.GetJSON(t.Context(), "/a", nil); err == nil || !strings.Contains(err.Error(), "characters that a key cannot have") {
		t.Fatalf("%v", err)
	}
}

// A key that the launcher hands over through a pipe: read once at the start, kept for every token.
// The launcher hands the key over through descriptor 3 of a new process, so this test starts itself anew.
func TestKeyFromTheLauncher(t *testing.T) {
	if os.Getenv("CHILD") != "" {
		c := newGarminAPIClient(Config{APIKeyFile: handedKeyFile})
		c.getenv = func(string) string { return "" }
		first, _ := c.apiKey()
		second, err := c.apiKey() // for the next token
		fmt.Println(first.key == longKey, second.key == longKey, err)
		return
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	w.WriteString(longKey + "\n")
	w.Close()
	child := exec.Command(os.Args[0], "-test.run=^TestKeyFromTheLauncher$")
	child.Env = []string{"CHILD=1"}
	child.ExtraFiles = []*os.File{r}
	if out, err := child.Output(); err != nil || !strings.HasPrefix(string(out), "true true <nil>") {
		t.Errorf("%s %v", out, err)
	}

	for _, bad := range []string{"", "two words", "a\nb"} {
		c := &GarminAPIClient{handed: &bad, getenv: func(string) string { return "" }}
		if _, err := c.apiKey(); err == nil || (bad != "" && strings.Contains(err.Error(), bad)) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func TestRedirectToAnotherHostGetsNoToken(t *testing.T) {
	var seen atomic.Value
	seen.Store("")
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.Store("auth=" + r.Header.Get("Authorization"))
		w.Write([]byte(`{"ok":true}`))
	}))
	defer other.Close()
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == tokenPath {
			w.Write([]byte(`{"token":"secret-token"}`))
			return
		}
		http.Redirect(w, r, other.URL+"/elsewhere", http.StatusFound)
	}, map[string]string{"GARMIN_PERSONAL_API_KEY": "k"})
	// a file of an activity may come from another host, without the token
	if b, err := c.GetBytes(t.Context(), "/a", nil); err != nil || string(b) != `{"ok":true}` {
		t.Fatal(string(b), err)
	}
	if seen.Load() != "auth=" {
		t.Errorf("the other host saw %q", seen.Load())
	}
	// data that is shown as Garmin's may not
	if _, err := c.GetJSON(t.Context(), "/a", nil); err == nil || err.Error() != "GET /a -> redirected to another server" {
		t.Errorf("%v", err)
	}
	if seen.Load() != "auth=" {
		t.Errorf("the other host saw %q", seen.Load())
	}
}

// The answers of the original's 0.20.0.
func TestCheckPath(t *testing.T) {
	const relative, token = "path must be a relative API path starting with '/'", "the token service is not available"
	for path, want := range map[string]string{
		"/a/b": "", "/a?x=%zz&y=..": "", "/a#%2e%2e": "", "/caf%C3%A9": "", "/a%20b": "", "/a.b.c": "",
		"/a/%2e%2e/b": relative, "/a/%2E./b": relative, "/a%5Cb": relative, "/a\\b": relative, "/a%00": relative, "/a%0d%0aX: y": relative, "/a\u0085": relative,
		"/a%2": "path has an incorrect % code", "/a%zz": "path has an incorrect % code", "/a%ff": "path has an incorrect % code", "/a%C3": "path has an incorrect % code",
		"/a%252e%252e/b": "path must not have an encoded % sign",
		tokenPath:        token, "/PersonalApiToken-Service/x": token, "/%70ersonalapitoken-service/x": token, "//personalapitoken-service": token,
	} {
		got := ""
		if err := checkPath(path); err != nil {
			got = err.Error()
		}
		if got != want {
			t.Errorf("%q: %q, want %q", path, got, want)
		}
	}
	// nothing goes out for a path that is refused
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) { t.Errorf("asked for %s", r.URL) }, map[string]string{"GARMIN_PERSONAL_API_KEY": "k"})
	for _, path := range []string{tokenPath, "/a/%2e%2e/b"} {
		if _, err := c.GetJSON(t.Context(), path, nil); err == nil {
			t.Errorf("%s was accepted", path)
		}
	}
}

// A call that the client cancels stops the request to Garmin, and leaves the server ready for the next.
func TestCancelledCall(t *testing.T) {
	arrived, gone := make(chan bool, 1), make(chan bool, 1)
	c, _ := testClient(t, tokenThen(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/fast" {
			w.Write([]byte(`{}`))
			return
		}
		arrived <- true
		<-r.Context().Done()
		gone <- true
	}), map[string]string{"GARMIN_PERSONAL_API_KEY": "k"})
	ctx, cancel := context.WithCancel(t.Context())
	go func() { <-arrived; cancel() }()
	start := time.Now()
	if _, err := c.GetJSON(ctx, "/slow", nil); err == nil || !strings.Contains(err.Error(), "canceled") {
		t.Errorf("%v", err)
	}
	select {
	case <-gone:
	case <-time.After(5 * time.Second):
		t.Error("the request to Garmin goes on")
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("took %v", d)
	}
	if _, err := c.GetJSON(t.Context(), "/fast", nil); err != nil {
		t.Errorf("the next call: %v", err)
	}
	// a cancelled download of the catalogue is not a failure that asks for a pause
	tools := newGarminTools(c, t.TempDir())
	tools.api.http = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) { return nil, r.Context().Err() })}
	tools.exerciseCatalogue(ctx)
	if !tools.catalogueRetryAt.IsZero() {
		t.Error("the catalogue is not tried again for ten minutes")
	}
}

func TestOpenKeyFileIsReportedOnce(t *testing.T) {
	c, _ := testClient(t, tokenThen(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{}`)) }), nil)
	logged := func() string {
		b, _ := os.ReadFile(filepath.Join(homeDir(), logDir, "garmin-personal-mcp.log"))
		return string(b)
	}
	call := func() {
		c.clearToken()
		if _, err := c.GetJSON(t.Context(), "/a", nil); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(c.config.APIKeyFile, []byte("file-key\n"), 0o600)
	call()
	if strings.Contains(logged(), "WARN") {
		t.Error(logged())
	}
	os.Chmod(c.config.APIKeyFile, 0o644)
	call()
	call()
	if n := strings.Count(logged(), "WARN Other users have access to the API key file: "+c.config.APIKeyFile+". Run: chmod 600 "+c.config.APIKeyFile); n != 1 || strings.Contains(logged(), "file-key") {
		t.Errorf("%d warnings: %s", n, logged())
	}
	for path, want := range map[string]string{"/a/b-c.d_e": "/a/b-c.d_e", "~/k": "~/k", "~/a b": "~/'a b'", "/it's": `'/it'\''s'`, "/$(x)": "'/$(x)'"} {
		if got := shellArg(path); got != want {
			t.Errorf("%s: %s", path, got)
		}
	}
}

func TestNoProxyFromEnvironment(t *testing.T) {
	if newTransport().Proxy != nil {
		t.Error("the client must not take a proxy from the environment")
	}
}

func TestWriteAtomicallyIsPrivate(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "fit", "1.fit")
	if err := writeAtomically(target, []byte("x")); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(target)
	ds, _ := os.Stat(filepath.Dir(target))
	if st.Mode().Perm() != 0o600 || ds.Mode().Perm() != 0o700 {
		t.Errorf("modes %v %v", st.Mode().Perm(), ds.Mode().Perm())
	}
	entries, _ := os.ReadDir(filepath.Dir(target))
	if len(entries) != 1 {
		t.Error("a temp file is left")
	}
}

func TestValidateArgs(t *testing.T) {
	schema, _ := parseJSON([]byte(`{"type":"object","properties":{"activityId":{"type":"integer"},"raw":{"type":"boolean"},"names":{"type":"array","items":{"type":"string"}}},"required":["activityId"]}`))
	check := func(raw, want string) {
		t.Helper()
		_, err := validateArgs("getX", asObj(schema), json.RawMessage(raw))
		got := ""
		if err != nil {
			got = err.Error()
		}
		if got != want {
			t.Errorf("%s: %q", raw, got)
		}
	}
	check(`{"activityId":5,"extra":1}`, "")
	check(`{}`, "Input validation error: Invalid arguments for tool getX: activityId: Invalid input: expected number, received undefined")
	check(`{"activityId":"5","raw":1}`, "Input validation error: Invalid arguments for tool getX: activityId: Invalid input: expected number, received string, raw: Invalid input: expected boolean, received number")
	check(`{"activityId":1.5,"names":["a",2]}`, "Input validation error: Invalid arguments for tool getX: activityId: Invalid input: expected int, received number, names.1: Invalid input: expected string, received number")
}

// The answers of the Node.js original for synthetic .FIT files (testdata, written by tools/parity).
func TestFitGolden(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var golden []struct {
		Tool    string  `json:"tool"`
		ID      float64 `json:"id"`
		IsError bool    `json:"isError"`
		Text    string  `json:"text"`
	}
	data, err := os.ReadFile("testdata/golden-fit.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &golden); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	files, _ := filepath.Glob("testdata/fit/*.fit")
	os.MkdirAll(filepath.Join(dir, "fit"), 0o700)
	for _, f := range files {
		b, _ := os.ReadFile(f)
		os.WriteFile(filepath.Join(dir, "fit", filepath.Base(f)), b, 0o600)
	}
	cat, _ := os.ReadFile("testdata/exercises.json")
	os.WriteFile(filepath.Join(dir, "exercises.json"), cat, 0o600)
	tools := newGarminTools(newGarminAPIClient(Config{BaseURL: "http://127.0.0.1:1", DataDir: dir}), dir)
	if len(golden) < 90 {
		t.Fatal("golden file is short")
	}
	for _, g := range golden {
		var got string
		var err error
		if g.Tool == "getActivityLaps" {
			got, err = tools.getActivityLaps(t.Context(), g.ID)
		} else {
			got, err = tools.getActivitySets(t.Context(), g.ID)
		}
		if err != nil {
			got = err.Error()
		}
		if (err != nil) != g.IsError || got != g.Text {
			t.Errorf("%s %v:\n got  %.300s\n want %.300s", g.Tool, g.ID, got, g.Text)
		}
	}
}

func TestExerciseNames(t *testing.T) {
	const plank, custom = 19.0, 65533.0
	for _, c := range []struct {
		category, exercise any
		step, want         string
	}{
		{plank, 137.0, "", "Copenhagen Plank"}, // new in FIT SDK 21.225.0
		{plank, 9999.0, "", "Plank"},
		{custom, nil, "My Press", "My Press"},
		{custom, nil, "", "Unknown exercise"},
	} {
		if got := exerciseName(c.category, c.exercise, c.step, c.step != ""); got != c.want {
			t.Errorf("%v: got %q", c, got)
		}
	}
}

func TestUnzipFit(t *testing.T) {
	zipped, _ := os.ReadFile("testdata/download.zip")
	raw, _ := os.ReadFile("testdata/download.fit")
	got, err := unzipFit(zipped, "1")
	if err != nil || string(got) != string(raw) {
		t.Fatalf("zip: %v", err)
	}
	if _, err := unzipFit([]byte("not a fit file at all"), "7"); err == nil || err.Error() != "The download of activity 7 is not a .FIT file" {
		t.Errorf("%v", err)
	}
	if _, err := decodeFitFile(raw[:len(raw)-1], "7"); err == nil || !strings.HasPrefix(err.Error(), "Cannot decode the .FIT file of 7: FIT Runtime Error") {
		t.Errorf("%v", err)
	}
}

// Calls at the same time share one token and never race (run with -race).
func TestConcurrentCalls(t *testing.T) {
	var tokens int32
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == tokenPath {
			atomic.AddInt32(&tokens, 1)
			w.Write([]byte(`{"access_token":"t","expires_in":3600}`))
			return
		}
		w.Write([]byte(`[{"activityId":1,"activityName":"Run","sportTypeId":1,"distance":5000,"duration":1500}]`))
	}, map[string]string{"GARMIN_PERSONAL_API_KEY": "k"})
	tools := newGarminTools(c, t.TempDir())
	done := make(chan string, 16)
	for i := 0; i < 16; i++ {
		go func() {
			s, err := tools.listActivities(t.Context(), nil, nil, nil, nil, false, nil)
			if err != nil {
				s = err.Error()
			}
			done <- s
		}()
	}
	for i := 0; i < 16; i++ {
		if s := <-done; s != `[{"id":1,"name":"Run","sport":"running","km":5,"duration":"25:00","pace":"5:00/km"}]` {
			t.Fatal(s)
		}
	}
	if tokens != 1 {
		t.Errorf("token requests: %d", tokens)
	}
}
