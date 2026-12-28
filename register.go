package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The definitions that the original answers to tools/list, written by tools/gendefs.
//
//go:embed defs/tools.json
var toolDefsJSON []byte

type toolDef struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
	Annotations *struct {
		ReadOnlyHint  bool `json:"readOnlyHint"`
		OpenWorldHint bool `json:"openWorldHint"`
	} `json:"annotations"`
	Meta map[string]any `json:"_meta"`
}

// args holds the validated arguments of a tool call.
type args struct{ o *Obj }

func (a args) str(name string) string {
	s, _ := a.o.V(name).(string)
	return s
}

func (a args) optStr(name string) *string {
	if s, ok := a.o.V(name).(string); ok {
		return &s
	}
	return nil
}

func (a args) num(name string) float64 {
	f, _ := a.o.V(name).(float64)
	return f
}

func (a args) optNum(name string) *float64 {
	if f, ok := a.o.V(name).(float64); ok {
		return &f
	}
	return nil
}

func (a args) boolean(name string) bool {
	b, _ := a.o.V(name).(bool)
	return b
}

func (a args) strings(name string) []string {
	list, _ := a.o.V(name).([]any)
	var out []string
	for _, x := range list {
		s, _ := x.(string)
		out = append(out, s)
	}
	return out
}

func receivedType(v any, present bool) string {
	if !present {
		return "undefined"
	}
	switch v.(type) {
	case nil:
		return "null"
	case string:
		return "string"
	case float64:
		return "number"
	case bool:
		return "boolean"
	case []any:
		return "array"
	}
	return "object"
}

// validateArgs checks the arguments against the tool's schema, with the messages of the original
// (zod): a wrong type or a missing required value is an error, an unknown name is ignored.
func validateArgs(tool string, schema *Obj, raw json.RawMessage) (args, error) {
	fail := func(issues []string) (args, error) {
		return args{}, fmt.Errorf("Input validation error: Invalid arguments for tool %s: %s", tool, strings.Join(issues, ", "))
	}
	var value any = newObj()
	if len(raw) > 0 {
		v, err := parseJSON(raw)
		if err != nil {
			return fail([]string{"Invalid input: expected object, received undefined"})
		}
		value = v
	}
	in := asObj(value)
	if in == nil {
		return fail([]string{"Invalid input: expected object, received " + receivedType(value, true)})
	}
	required := map[string]bool{}
	if list, ok := asArray(schema.V("required")); ok {
		for _, r := range list {
			required[strOf(r)] = true
		}
	}
	props := asObj(schema.V("properties"))
	out := newObj()
	var issues []string
	for _, name := range props.Keys() {
		v, present := in.Get(name)
		if !present && !required[name] {
			continue
		}
		typ := strOf(field(props.V(name), "type"))
		bad := func(path, expected string, got any, gotPresent bool) {
			issues = append(issues, fmt.Sprintf("%s: Invalid input: expected %s, received %s", path, expected, receivedType(got, gotPresent)))
		}
		switch typ {
		case "string":
			if _, ok := v.(string); !ok {
				bad(name, "string", v, present)
				continue
			}
		case "boolean":
			if _, ok := v.(bool); !ok {
				bad(name, "boolean", v, present)
				continue
			}
		case "integer":
			f, ok := v.(float64)
			if !ok {
				bad(name, "number", v, present)
				continue
			}
			if !isInteger(f) {
				bad(name, "int", v, present)
				continue
			}
			if f > 9007199254740991 {
				issues = append(issues, name+": Too big: expected int to be <=9007199254740991")
				continue
			}
			if f < -9007199254740991 {
				issues = append(issues, name+": Too small: expected int to be >=-9007199254740991")
				continue
			}
		case "array":
			list, ok := v.([]any)
			if !ok {
				bad(name, "array", v, present)
				continue
			}
			ok = true
			for i, x := range list {
				if _, isText := x.(string); !isText {
					bad(fmt.Sprintf("%s.%d", name, i), "string", x, true)
					ok = false
				}
			}
			if !ok {
				continue
			}
		}
		out.Set(name, v)
	}
	if len(issues) > 0 {
		return fail(issues)
	}
	return args{out}, nil
}

func textResult(s string, isError bool) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}, IsError: isError}
}

// dayOrRange: a tool call for one date or for a range: `date` alone, or `fromDate` and `toDate` without it.
func dayOrRange(a args, day func(string) (string, error), rng func(from, to string) (string, error)) (string, error) {
	date, from, to := a.optStr("date"), a.optStr("fromDate"), a.optStr("toDate")
	if date != nil && from == nil && to == nil {
		return day(*date)
	}
	if date == nil && from != nil && to != nil {
		return rng(*from, *to)
	}
	return "", fmt.Errorf("Give date, or fromDate and toDate")
}

// registerTools registers the 15 data tools.
func registerTools(server *mcp.Server, t *GarminTools) {
	handlers := map[string]func(ctx context.Context, a args) (string, error){
		"listActivities": func(ctx context.Context, a args) (string, error) {
			return t.listActivities(ctx, a.optStr("startDate"), a.optStr("endDate"), a.optStr("activityType"), a.optNum("limit"), a.boolean("raw"), a.strings("names"))
		},
		"getActivity": func(ctx context.Context, a args) (string, error) { return t.getActivity(ctx, a.num("activityId")) },
		"getActivityWorkouts": func(ctx context.Context, a args) (string, error) {
			return t.getActivityWorkouts(ctx, a.num("activityId"))
		},
		"downloadActivityFit": func(ctx context.Context, a args) (string, error) {
			return t.downloadActivityFit(ctx, a.num("activityId"))
		},
		"getActivityLaps": func(ctx context.Context, a args) (string, error) { return t.getActivityLaps(ctx, a.num("activityId")) },
		"getActivitySets": func(ctx context.Context, a args) (string, error) { return t.getActivitySets(ctx, a.num("activityId")) },
		"getHrvRange": func(ctx context.Context, a args) (string, error) {
			return t.getHrvRange(ctx, a.str("fromDate"), a.str("toDate"))
		},
		"getDailyHeartRate": func(ctx context.Context, a args) (string, error) { return t.getDailyHeartRate(ctx, a.str("date")) },
		"getSleep": func(ctx context.Context, a args) (string, error) {
			raw := a.boolean("raw")
			return dayOrRange(a,
				func(d string) (string, error) { return t.getSleep(ctx, d, raw) },
				func(f, to string) (string, error) { return t.getSleepRange(ctx, f, to, raw) })
		},
		"getWeight": func(ctx context.Context, a args) (string, error) {
			return t.getWeight(ctx, a.str("fromDate"), a.str("toDate"), a.boolean("includeAll"))
		},
		"getBodyBattery": func(ctx context.Context, a args) (string, error) {
			return t.getBodyBattery(ctx, a.str("fromDate"), a.str("toDate"))
		},
		"getHeartRateZones": func(ctx context.Context, a args) (string, error) { return t.getHeartRateZones(ctx) },
		"getFitnessAge":     func(ctx context.Context, a args) (string, error) { return t.getFitnessAge(ctx, a.str("date")) },
		"getDailySummary": func(ctx context.Context, a args) (string, error) {
			return dayOrRange(a,
				func(d string) (string, error) { return t.getDailySummary(ctx, d) },
				func(f, to string) (string, error) { return t.getDailySummaryRange(ctx, f, to) })
		},
		"garminGet": func(ctx context.Context, a args) (string, error) {
			return t.garminGet(ctx, a.str("path"), a.optStr("query"))
		},
	}
	var defs []toolDef
	if err := json.Unmarshal(toolDefsJSON, &defs); err != nil {
		panic(err)
	}
	if len(defs) != len(handlers) {
		panic("defs/tools.json does not match the tools of the port")
	}
	for _, d := range defs {
		handler, ok := handlers[d.Name]
		if !ok {
			panic("no handler for tool " + d.Name)
		}
		parsed, err := parseJSON(d.InputSchema)
		if err != nil {
			panic(err)
		}
		schema, name := asObj(parsed), d.Name
		tool := &mcp.Tool{Name: d.Name, Description: d.Description, InputSchema: d.InputSchema, Meta: mcp.Meta(d.Meta)}
		if d.Annotations != nil {
			open := d.Annotations.OpenWorldHint
			tool.Annotations = &mcp.ToolAnnotations{ReadOnlyHint: d.Annotations.ReadOnlyHint, OpenWorldHint: &open}
		}
		server.AddTool(tool, func(ctx context.Context, req *mcp.CallToolRequest) (res *mcp.CallToolResult, _ error) {
			// a failure inside a tool is an answer for the assistant, never the end of the server
			defer func() {
				if r := recover(); r != nil {
					logLine("WARN", fmt.Sprintf("tool %s failed unexpectedly", name))
					res = textResult("Internal error in "+name, true)
				}
			}()
			a, err := validateArgs(name, schema, req.Params.Arguments)
			if err != nil {
				return textResult(err.Error(), true), nil
			}
			out, err := handler(ctx, a)
			if err != nil {
				return textResult(err.Error(), true), nil
			}
			return textResult(out, false), nil
		})
	}
}
