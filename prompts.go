package main

import (
	"context"
	"embed"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// MCP prompts: ready-made instructions the client shows in its prompt menu. The texts are the
// original's prompts/*.md, with {{placeholder}} markers filled in one pass.
// The port has the four review prompts; the others need the dashboard tools.

//go:embed prompts/*.md
var promptFiles embed.FS

//go:embed defs/prompts.json
var promptDefsJSON []byte

func loadPrompt(name string) string {
	b, err := promptFiles.ReadFile("prompts/" + name)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// localToday: today in the system time zone, yyyy-MM-dd.
func localToday() string { return time.Now().Format("2006-01-02") }

var marker = regexp.MustCompile(`\{\{(\w+)\}\}`)

// render fills each {{key}} of values once; a value goes in as it is, and other markers stay.
func render(template string, values map[string]string) string {
	return marker.ReplaceAllStringFunc(template, func(m string) string {
		if v, ok := values[m[2:len(m)-2]]; ok {
			return v
		}
		return m
	})
}

// argText: the argument without white space or control characters at either end.
func argText(v string) string {
	return strings.TrimFunc(v, func(r rune) bool { return isJSSpace(r) || r <= 0x1f })
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// findActivity: the step that finds the activity of a review: by id, by words of its name, or the
// latest one of its kind.
func findActivity(activity, one, many, typ string) string {
	if allDigits(activity) {
		return "The " + one + " is the activity with `activityId` = " + activity + "."
	}
	if activity != "" {
		return "Call `listActivities` with `names` = " + stringify([]any{activity}) + ", and keep the " + many + " (" + typ + "). My words can be only the start of the name: when the " + many + " have more than one name, list the 5 most recent with date and name and ask me which one. Then take the most recent " + one + " of that name. When no row is a " + one + " and the list has 20 rows, call it again with `endDate` = the day of the oldest row, at most 5 calls in all. When no row is a " + one + " and the last list has fewer than 20 rows, say that none of my activities with that name is a " + one + ", and stop. After 5 calls without one, say that none of my last 100 activities with that name is a " + one + ", and stop."
	}
	return "Call `listActivities` and take the most recent " + one + " (" + typ + "). When none of them is one, call it again with `endDate` = the day of the oldest activity in the list, at most 5 calls in all. When none of them has one, say that none of my last 100 activities is a " + one + ", and stop."
}

func registerPrompts(server *mcp.Server) {
	reviews := map[string][4]string{
		"run-review":      {"run-review.md", "run", "runs", "a type that ends in `running`"},
		"strength-review": {"strength-review.md", "strength session", "strength sessions", "a type that contains `strength`"},
		"swim-review":     {"swim-review.md", "swim", "swims", "a type that contains `swimming`"},
		"ride-review":     {"ride-review.md", "ride", "rides", "`sport` = `cycling`"},
	}
	var defs []*mcp.Prompt
	if err := json.Unmarshal(promptDefsJSON, &defs); err != nil {
		panic(err)
	}
	if len(defs) != len(reviews) {
		panic("defs/prompts.json does not match the prompts of the port")
	}
	for _, def := range defs {
		r, ok := reviews[def.Name]
		if !ok {
			panic("no text for prompt " + def.Name)
		}
		template, description := loadPrompt(r[0]), def.Description
		server.AddPrompt(def, func(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
			find := findActivity(argText(req.Params.Arguments["activity"]), r[1], r[2], r[3])
			text := render(template, map[string]string{"today": localToday(), "find": find})
			return &mcp.GetPromptResult{
				Description: description,
				Messages:    []*mcp.PromptMessage{{Role: "user", Content: &mcp.TextContent{Text: text}}},
			}, nil
		})
	}
}
