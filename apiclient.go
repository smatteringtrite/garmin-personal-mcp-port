package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const tokenPath = "/personalapitoken-service/personal-api/personal-api-key/token"

// keyPageURL is where the user creates a new personal API key.
const keyPageURL = "https://connect.garmin.com/app/settings/personalApiToken"

const exerciseCatalogueURL = "https://connect.garmin.com/web-data/exercises/Exercises.json"

// The token is obtained again a bit before the documented 24 h validity.
const defaultTokenTTL = 23 * time.Hour

// The most bytes read of one answer. Garmin's real answers are far smaller; without a limit a wrong or
// hostile answer could fill the memory.
const (
	maxTokenBytes     = 1 << 20   // the token answer is a few hundred bytes
	maxJSONBytes      = 64 << 20  // the largest JSON answers (200 raw activities) are a few MB
	maxDownloadBytes  = 128 << 20 // an activity file is a few MB at most
	maxCatalogueBytes = 32 << 20  // the exercise catalogue is about 300 KB
)

// The longest a token is kept, whatever the answer says, and how long a refused key is not tried again.
const (
	maxTokenTTL       = 24 * time.Hour
	refusedKeyBackoff = 60 * time.Second
)

// userAgent names this program honestly; the original sends "node".
const userAgent = "garmin-personal-mcp-port/" + serverVersion + " (Go)"

// GarminAPIError is a failed call. Status is the HTTP status of an answer from Garmin; a network or
// token failure has 0. An OK answer with bad content has 200.
type GarminAPIError struct {
	Message string
	Status  int
	// KeyRefused: Garmin refuses the key, or it cannot be a key. Another key is necessary.
	KeyRefused bool
}

func (e *GarminAPIError) Error() string { return e.Message }

func apiError(status int, format string, a ...any) *GarminAPIError {
	return &GarminAPIError{Message: fmt.Sprintf(format, a...), Status: status}
}

// apiKey is the key and where it comes from: the fix for a refused key is different for each source.
type apiKey struct {
	key  string
	from string // "env", "file" or "launcher"
	file string
}

// handedKeyFile is the pipe through which the launcher hands over the key. A pipe can be read only
// once, so the server reads it when it starts and keeps the text for every later token.
const handedKeyFile = "/dev/fd/3"

func readHandedKey() *string {
	pipe := os.NewFile(3, handedKeyFile)
	defer pipe.Close()
	data, _ := io.ReadAll(io.LimitReader(pipe, maxTokenBytes)) // on an error the key is empty, which apiKey reports
	text := decodeUTF8(data)
	return &text
}

// GarminAPIClient is a minimal client for the Garmin Connect Personal API.
//
// Flow: personal API key -> POST token endpoint -> OAuth2 access token (valid 24 h, no refresh token)
// -> "Authorization: Bearer ..." on every call. The token is kept in memory only and obtained again
// when it expires or when a call answers 401. Neither the key nor the token is ever logged, written
// to a file or returned.
type GarminAPIClient struct {
	config Config
	getenv func(string) string
	// handed is the key that came from the launcher; nil without a launcher
	handed *string
	// http follows redirects for GET; httpToken, for the request that carries the key, follows none
	http      *http.Client
	httpToken *http.Client
	now       func() time.Time

	mu        sync.Mutex
	token     string
	expiresAt time.Time
	// a key that Garmin refused is not sent again for a while: every tool call would repeat it
	refusedKey   string
	refusedUntil time.Time
	refusedErr   *GarminAPIError
	// warned: the log has the warning about the mode of the key file
	warned bool
}

func newGarminAPIClient(config Config) *GarminAPIClient {
	tr := newTransport()
	c := &GarminAPIClient{config: config, getenv: os.Getenv, http: newHTTPClient(tr), httpToken: newTokenHTTPClient(tr), now: time.Now}
	if config.APIKeyFile == handedKeyFile {
		c.handed = readHandedKey()
	}
	return c
}

// newTransport: no proxy from the environment (as Node's fetch, and so that no variable can route
// the key through another host). TLS is always verified.
func newTransport() *http.Transport {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	return tr
}

// newTokenHTTPClient: the token request carries the key and follows no redirect at all.
func newTokenHTTPClient(tr *http.Transport) *http.Client {
	return &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
}

// checkBaseURL: the key and the token go to this URL, so it must be https, without a user, query or
// fragment. Plain http is accepted for this computer only (tests).
func checkBaseURL(raw string) error {
	u, err := url.Parse(raw)
	bad := errors.New("GARMIN_BASE_URL must be an https URL such as " + defaultBaseURL + " (http only for localhost)")
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return bad
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		host := u.Hostname()
		if ip := net.ParseIP(host); host == "localhost" || (ip != nil && ip.IsLoopback()) {
			return nil
		}
	}
	return bad
}

var errPath = errors.New("path must be a relative API path starting with '/'")

// checkPath refuses a hidden "..", which could leave the part of the API that a path names, and the
// token service, whose answer is the token. The rules are the original's.
func checkPath(path string) error {
	name := path
	if i := strings.IndexAny(name, "?#"); i >= 0 {
		name = name[:i]
	}
	plain, err := url.PathUnescape(name)
	if err != nil || !utf8.ValidString(plain) {
		return errors.New("path has an incorrect % code")
	}
	if strings.Contains(name, "%25") {
		return errors.New("path must not have an encoded % sign")
	}
	if strings.Contains(plain, "..") || strings.Contains(plain, `\`) || strings.ContainsFunc(plain, unicode.IsControl) {
		return errPath
	}
	if strings.Contains(strings.ToLower(plain), "personalapitoken-service") {
		return errors.New("the token service is not available")
	}
	return nil
}

// readLimited reads a body of at most max bytes; ok is false when it is larger.
func readLimited(r io.Reader, max int64) (data []byte, ok bool, err error) {
	data, err = io.ReadAll(io.LimitReader(r, max+1))
	if err != nil {
		return nil, true, err
	}
	if int64(len(data)) > max {
		return nil, false, nil
	}
	return data, true, nil
}

// newHTTPClient: a redirect to another origin gets no Authorization header (as fetch), and a
// redirect from https to plain http is refused.
func newHTTPClient(tr *http.Transport) *http.Client {
	return &http.Client{
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("stopped after 10 redirects")
			}
			first := via[0].URL
			if first.Scheme == "https" && req.URL.Scheme != "https" {
				return errors.New("refused a redirect from https to " + req.URL.Scheme)
			}
			if req.URL.Scheme != first.Scheme || req.URL.Host != first.Host {
				req.Header.Del("Authorization")
			}
			return nil
		},
	}
}

// hostOf is the host name of a URL for an error message.
func hostOf(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Hostname() == "" {
		return "unknown host"
	}
	return u.Hostname()
}

// failure is the text of a network error: the reason without the URL (the message names the host
// itself), and a timeout in plain words.
func failure(err error, timeout time.Duration) string {
	var ne net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()) {
		return fmt.Sprintf("timed out after %d s", int(timeout.Seconds()))
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err.Error()
	}
	return err.Error()
}

// GetJSON GETs a JSON resource. path must start with "/" (e.g. "/hrv-service/hrv/2026-10-25").
func (c *GarminAPIClient) GetJSON(ctx context.Context, path string, query []kv) (any, error) {
	body, err := c.get(ctx, path, query, "application/json")
	if err != nil {
		return nil, err
	}
	v, perr := parseJSON(body)
	if perr != nil {
		return nil, apiError(200, "Response is not JSON: %s", c.preview(body, c.currentToken()))
	}
	return v, nil
}

// GetBytes GETs a binary resource (e.g. an activity file download).
func (c *GarminAPIClient) GetBytes(ctx context.Context, path string, query []kv) ([]byte, error) {
	return c.get(ctx, path, query, "*/*")
}

// GetExerciseCatalogue GETs Garmin's exercise catalogue (primary and secondary muscles per exercise),
// a public static file of the Garmin Connect web app. Sent without the token: it is another host and
// needs none.
func (c *GarminAPIClient) GetExerciseCatalogue(ctx context.Context) ([]byte, error) {
	const timeout = 60 * time.Second
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, exerciseCatalogueURL, nil)
	if err != nil {
		return nil, apiError(0, "Network error reading the exercise catalogue: %s", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, apiError(0, "Network error reading the exercise catalogue: %s (host %s)", failure(err, timeout), hostOf(exerciseCatalogueURL))
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, apiError(0, "GET exercise catalogue -> HTTP %d", resp.StatusCode)
	}
	data, ok, err := readLimited(resp.Body, maxCatalogueBytes)
	if err != nil {
		return nil, apiError(0, "Network error reading the exercise catalogue: %s (host %s)", failure(err, timeout), hostOf(exerciseCatalogueURL))
	}
	if !ok {
		return nil, apiError(0, "the exercise catalogue is larger than %d MB", maxCatalogueBytes>>20)
	}
	return data, nil
}

type kv struct{ k, v string }

type response struct {
	status int
	body   []byte
	// readErr: the answer came, but its body could not be read
	readErr error
	// tooLarge: the body is larger than the limit and was not read to its end
	tooLarge bool
	// elsewhere: a redirect led to another server, which gave this answer
	elsewhere bool
}

func (c *GarminAPIClient) get(ctx context.Context, path string, query []kv, accept string) ([]byte, error) {
	if !strings.HasPrefix(path, "/") || strings.Contains(path, "://") || strings.Contains(path, "..") {
		return nil, errPath
	}
	if err := checkPath(path); err != nil {
		return nil, err
	}
	if err := checkBaseURL(c.config.BaseURL); err != nil {
		return nil, err
	}
	limit := int64(maxJSONBytes)
	if accept == "*/*" {
		limit = maxDownloadBytes
	}
	u := c.config.BaseURL + path + toQueryString(query)
	resp, err := c.send(ctx, u, path, accept, limit)
	if err != nil {
		return nil, err
	}
	if resp.status == 401 {
		logLine("INFO", fmt.Sprintf("401 from %s, refreshing token and retrying once", path))
		c.clearToken()
		if resp, err = c.send(ctx, u, path, accept, limit); err != nil {
			return nil, err
		}
	}
	if resp.status == 406 && accept != "*/*" {
		logLine("INFO", fmt.Sprintf("406 from %s with Accept %s, retrying with */*", path, accept))
		if resp, err = c.send(ctx, u, path, "*/*", limit); err != nil {
			return nil, err
		}
	}
	// the files of activities may come from another server; data that is shown as Garmin's may not
	if resp.elsewhere && accept != "*/*" {
		return nil, apiError(0, "GET %s -> redirected to another server", path)
	}
	if resp.tooLarge {
		return nil, apiError(resp.status, "GET %s -> HTTP %d: the answer is larger than %d MB and was not read", path, resp.status, limit>>20)
	}
	if resp.readErr != nil {
		return nil, apiError(0, "Network error reading %s: %s (host %s)", path, c.scrub(failure(resp.readErr, 60*time.Second), c.currentToken()), hostOf(c.config.BaseURL))
	}
	if resp.status < 200 || resp.status > 299 {
		return nil, apiError(resp.status, "GET %s -> HTTP %d: %s", path, resp.status, c.preview(resp.body, c.currentToken()))
	}
	return resp.body, nil
}

func (c *GarminAPIClient) send(ctx context.Context, u, path, accept string, limit int64) (*response, error) {
	token, err := c.accessToken(ctx)
	if err != nil {
		return nil, err
	}
	const timeout = 60 * time.Second
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	fail := func(err error) (*response, error) {
		return nil, apiError(0, "Network error calling %s: %s (host %s)", path, c.scrub(failure(err, timeout), token), hostOf(c.config.BaseURL))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return fail(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return fail(err)
	}
	defer resp.Body.Close()
	// resp.Request is the last request, after any redirect
	last := resp.Request.URL
	elsewhere := last.Scheme != req.URL.Scheme || last.Host != req.URL.Host
	body, ok, rerr := readLimited(resp.Body, limit)
	return &response{status: resp.StatusCode, body: body, readErr: rerr, tooLarge: !ok, elsewhere: elsewhere}, nil
}

func (c *GarminAPIClient) currentToken() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.token
}

func (c *GarminAPIClient) clearToken() {
	c.mu.Lock()
	c.token = ""
	c.mu.Unlock()
}

// accessToken gives the cached token, or a new one. Callers at the same time wait for one request.
func (c *GarminAPIClient) accessToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && c.now().Before(c.expiresAt) {
		return c.token, nil
	}
	return c.requestToken(ctx)
}

// requestToken asks Garmin for a token with the key. The caller holds c.mu.
func (c *GarminAPIClient) requestToken(ctx context.Context) (string, error) {
	source, err := c.apiKey()
	if err != nil {
		return "", err
	}
	key := source.key
	if err := checkBaseURL(c.config.BaseURL); err != nil {
		return "", err
	}
	if c.refusedErr != nil && key == c.refusedKey && c.now().Before(c.refusedUntil) {
		return "", c.refusedErr
	}
	const timeout = 30 * time.Second
	host := hostOf(c.config.BaseURL)
	// "Network error obtaining token" marks a failure of the network, never of the key
	fail := func(err error) (string, error) {
		return "", apiError(0, "Network error obtaining token: %s (host %s)", c.scrub(failure(err, timeout), key), host)
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.config.BaseURL+tokenPath, nil)
	if err != nil {
		return fail(err)
	}
	req.Header.Set("Authorization", "ApiKey "+key)
	req.Header.Set("Accept", "*/*")
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.httpToken.Do(req)
	if err != nil {
		return fail(err)
	}
	defer resp.Body.Close()
	raw, ok, err := readLimited(resp.Body, maxTokenBytes)
	if err != nil {
		return fail(err)
	}
	if !ok {
		return "", apiError(0, "Token response is larger than %d MB (HTTP %d)", maxTokenBytes>>20, resp.StatusCode)
	}
	text := decodeUTF8(raw)
	contentType := "none"
	if v := resp.Header.Values("Content-Type"); len(v) > 0 {
		contentType = strings.Join(v, ", ")
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		// the assistant shows this text to the user: it must tell how to recover
		refused := resp.StatusCode == 401 || resp.StatusCode == 403
		fix := "the Garmin token service did not answer correctly. Try again later."
		if refused {
			fix = "the personal API key is incorrect, expired or revoked. " + replaceKey(source)
		}
		e := apiError(0, "Token request failed: HTTP %d (Content-Type: %s, body: %s) - %s",
			resp.StatusCode, contentType, c.preview([]byte(text), key), fix)
		e.KeyRefused = refused
		if refused {
			c.refusedKey, c.refusedUntil, c.refusedErr = key, c.now().Add(refusedKeyBackoff), e
		}
		return "", e
	}
	body := jsTrim(text)
	if body == "" {
		return "", apiError(0, "Token response is empty (Content-Type: %s)", contentType)
	}
	if !strings.HasPrefix(body, "{") {
		// plain-text token, possibly wrapped in quotes
		plain := strings.TrimPrefix(body, `"`)
		plain = strings.TrimSuffix(plain, `"`)
		if !isHeaderSafe(plain) {
			return "", apiError(0, "Token response is not a token (Content-Type: %s)", contentType)
		}
		c.token = plain
		c.expiresAt = c.now().Add(defaultTokenTTL)
		logLine("INFO", fmt.Sprintf("Obtained Garmin access token (plain text, %s), valid until %s", contentType, isoTime(c.expiresAt)))
		return c.token, nil
	}
	parsed, perr := parseJSON([]byte(body))
	obj := asObj(parsed)
	if perr != nil || obj == nil {
		// a parse message quotes the text around the error, which can be part of the token
		return "", apiError(0, "Token response is not valid JSON (Content-Type: %s, %d characters)", contentType, utf16Len(body))
	}
	token := ""
	for _, n := range []string{"access_token", "accessToken", "token"} {
		if s, ok := obj.V(n).(string); ok && jsTrim(s) != "" {
			token = s
			break
		}
	}
	if token == "" {
		return "", apiError(0, "Token response has no access token field (Content-Type: %s). Fields: %s", contentType, strings.Join(obj.Keys(), " "))
	}
	if !isHeaderSafe(token) {
		return "", apiError(0, "Token response is not a token (Content-Type: %s)", contentType)
	}
	expiresIn, ok := asLong(obj.V("expires_in"))
	if !ok {
		if expiresIn, ok = asLong(obj.V("expiresIn")); !ok {
			expiresIn = 0
		}
	}
	c.token = token
	if expiresIn > 120 {
		// never longer than the documented validity: an absurd number would also overflow the time
		ttl := maxTokenTTL
		if expiresIn-60 < int64(maxTokenTTL/time.Second) {
			ttl = time.Duration(expiresIn-60) * time.Second
		}
		c.expiresAt = c.now().Add(ttl)
	} else {
		c.expiresAt = c.now().Add(defaultTokenTTL)
	}
	logLine("INFO", fmt.Sprintf("Obtained Garmin access token, valid until %s", isoTime(c.expiresAt)))
	return token, nil
}

// scrub gives the text of an error without the key or the token: some errors quote a header.
func (c *GarminAPIClient) scrub(message string, secrets ...string) string {
	for _, s := range secrets {
		if s != "" {
			message = strings.ReplaceAll(message, s, "***")
		}
	}
	return message
}

// withoutPrivate: an error answer can be a profile too, so its JSON is given without the private keys.
// What starts as JSON but cannot be read is left out, because its private keys cannot be found.
func withoutPrivate(body string) string {
	if v, err := parseJSON([]byte(body)); err == nil {
		return toJSON(v, nil)
	}
	if start := jsTrim(body); strings.HasPrefix(start, "{") || strings.HasPrefix(start, "[") {
		return "JSON that cannot be read"
	}
	return body
}

// preview is the start of a body for an error message, without the private keys of its JSON and
// without the secret: a server can echo the request.
func (c *GarminAPIClient) preview(body []byte, secret string) string {
	s := c.scrub(withoutPrivate(decodeUTF8(body)), secret)
	if utf16Len(s) > 500 {
		return utf16Prefix(s, 500) + "..."
	}
	return s
}

// decodeUTF8 reads bytes as text; an invalid byte becomes U+FFFD and a byte order mark is dropped.
func decodeUTF8(b []byte) string {
	b = bytes.TrimPrefix(b, []byte("\xEF\xBB\xBF"))
	if utf8.Valid(b) {
		return string(b)
	}
	return string(bytes.ToValidUTF8(b, []byte("�")))
}

func (c *GarminAPIClient) apiKey() (apiKey, error) {
	if env := jsTrim(c.getenv("GARMIN_PERSONAL_API_KEY")); env != "" {
		if !isHeaderSafe(env) {
			return apiKey{}, apiError(0, "GARMIN_PERSONAL_API_KEY has spaces, line breaks or other characters that a key cannot have")
		}
		return apiKey{key: env, from: "env"}, nil
	}
	if c.handed != nil {
		key := jsTrim(*c.handed)
		if !isHeaderSafe(key) {
			return apiKey{}, apiError(0, "The launcher handed over no key, or more than a key (spaces, line breaks or other characters). Store the key again and restart the client.")
		}
		return apiKey{key: key, from: "launcher"}, nil
	}
	file := c.config.APIKeyFile
	data, err := os.ReadFile(file)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return apiKey{}, apiError(0, "No API key: set GARMIN_PERSONAL_API_KEY or create %s", file)
		}
		code := "unknown error"
		var pe *os.PathError
		if errors.As(err, &pe) {
			code = pe.Err.Error()
		}
		return apiKey{}, apiError(0, "API key file cannot be read (%s): %s. Check its permissions, or set GARMIN_PERSONAL_API_KEY.", code, file)
	}
	key := jsTrim(decodeUTF8(data))
	if key == "" {
		return apiKey{}, apiError(0, "API key file is empty: %s", file)
	}
	if !isHeaderSafe(key) {
		return apiKey{}, apiError(0, "The API key file has more than the key (spaces, line breaks or other characters): %s", file)
	}
	c.warnIfReadable(file)
	return apiKey{key: key, from: "file", file: file}, nil
}

// warnIfReadable says once in the log that other users have access to the key file, and how to correct
// it. It never stops the call. The caller holds c.mu.
func (c *GarminAPIClient) warnIfReadable(file string) {
	st, err := os.Stat(file)
	if err != nil || c.warned || st.Mode().Perm()&0o077 == 0 {
		return
	}
	c.warned = true
	logLine("WARN", fmt.Sprintf("Other users have access to the API key file: %s. Run: chmod 600 %s", file, shellArg(file)))
}

var plainPath = regexp.MustCompile(`^[\w./~-]+$`)

// shellArg is a path for a POSIX shell. "~/" stays outside the quotes, or the shell does not expand it.
func shellArg(path string) string {
	if plainPath.MatchString(path) {
		return path
	}
	rest, home := strings.CutPrefix(path, "~/")
	quoted := "'" + strings.ReplaceAll(rest, "'", `'\''`) + "'"
	if home {
		return "~/" + quoted
	}
	return quoted
}

// replaceKey tells how to put a new key in place: the server reads a key file again for each token,
// but not its environment.
func replaceKey(source apiKey) string {
	if source.from == "file" {
		return fmt.Sprintf("Create a new key at %s and save it in %s: the next call uses it, no restart is necessary.", keyPageURL, source.file)
	}
	if source.from == "launcher" {
		return fmt.Sprintf("Create a new key at %s, store it where the launcher reads it (the macOS Keychain) and restart the client.", keyPageURL)
	}
	return fmt.Sprintf("Create a new key at %s, put it in GARMIN_PERSONAL_API_KEY in the MCP client configuration and restart the client.", keyPageURL)
}

// isHeaderSafe: a key or token is printable ASCII without spaces; anything else would break the header.
func isHeaderSafe(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < 0x21 || s[i] > 0x7e {
			return false
		}
	}
	return true
}

// formEscape encodes as URLSearchParams does (application/x-www-form-urlencoded).
func formEscape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '*', c == '-', c == '.', c == '_':
			b.WriteByte(c)
		case c == ' ':
			b.WriteByte('+')
		default:
			b.WriteByte('%')
			b.WriteByte("0123456789ABCDEF"[c>>4])
			b.WriteByte("0123456789ABCDEF"[c&0xf])
		}
	}
	return b.String()
}

// toQueryString leaves out the parameters without a value.
func toQueryString(query []kv) string {
	var parts []string
	for _, p := range query {
		if jsTrim(p.v) != "" {
			parts = append(parts, formEscape(p.k)+"="+formEscape(p.v))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "?" + strings.Join(parts, "&")
}

// asLong: a number or numeric text, without its decimals; not ok otherwise or when absurd.
func asLong(v any) (int64, bool) {
	var f float64
	switch x := v.(type) {
	case float64:
		f = x
	case string:
		n, ok := numericText(x)
		if !ok {
			return 0, false
		}
		f = n
	default:
		return 0, false
	}
	if f != f || f > 9007199254740991 || f < -9007199254740991 {
		return 0, false
	}
	return int64(f), true
}
