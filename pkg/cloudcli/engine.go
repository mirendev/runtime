package cloudcli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"sort"
	"strings"
	"text/tabwriter"

	"miren.dev/mflags"
)

// Backend is how the engine reaches cloud. The CLI's glue supplies it, with
// the identity's auth and the local names it knows.
type Backend interface {
	// Do sends one request. path is absolute (/api/v2/...), and contentType
	// describes body when there is one. A non-2xx status is not an error
	// here; the engine reads the problem details itself.
	Do(ctx context.Context, method, path string, query url.Values, contentType string, body []byte) (status int, resp []byte, err error)
	// Resolve turns a local name into a cloud ID for a parameter whose hint
	// names a resolver kind ("cluster", "organization").
	Resolve(ctx context.Context, kind, value string) (string, error)
}

// Engine turns a Spec into commands.
type Engine struct {
	Spec *Spec
	// Connect returns a Backend for the named identity ("" for the default).
	// It is called only when a command runs, so building the command tree
	// never authenticates.
	Connect func(ctx context.Context, identity string) (Backend, error)
	// Confirm asks before a destructive operation.
	Confirm func(prompt string) (bool, error)
	Out     io.Writer
}

// Resources returns each resource with a command and its description, for
// the caller to register as help sections.
func (e *Engine) Resources() map[string]string {
	out := map[string]string{}
	for _, op := range e.Spec.Ops {
		out[op.Resource] = e.Spec.Tags[op.Resource]
	}
	return out
}

// Register adds `<prefix> <resource> <verb>` for every visible operation.
func (e *Engine) Register(d *mflags.Dispatcher, prefix string) {
	for _, op := range e.Spec.Ops {
		d.Dispatch(prefix+" "+op.Resource+" "+op.Verb, e.command(op))
	}
}

type opCommand struct {
	e    *Engine
	op   Op
	fs   *mflags.FlagSet
	args []string
	// flags holds each hint flag's raw value; mflags' HasValue says whether
	// it was given.
	flags    map[string]*string
	json     bool
	yes      bool
	identity string
}

func (e *Engine) command(op Op) *opCommand {
	c := &opCommand{e: e, op: op, flags: map[string]*string{}}
	c.fs = mflags.NewFlagSet(op.Resource + " " + op.Verb)
	c.args = make([]string, len(op.Args))
	for i, a := range op.Args {
		c.fs.StringPosVar(&c.args[i], argName(a), i, "", a.Doc)
	}
	for _, f := range op.Flags {
		v := new(string)
		usage := f.Doc
		if len(f.Enum) > 0 {
			usage = strings.TrimSpace(usage + " (" + strings.Join(f.Enum, ", ") + ")")
		} else if f.Example != "" {
			usage = strings.TrimSpace(usage + " (e.g. " + f.Example + ")")
		}
		if f.Type == "array" {
			usage = strings.TrimSpace(usage + ", comma-separated")
		}
		if f.Type == "boolean" {
			c.fs.Var(&boolString{v}, f.Name, 0, usage)
		} else {
			c.fs.StringVar(v, f.Name, 0, "", usage)
		}
		c.flags[f.Name] = v
	}
	c.fs.BoolVar(&c.json, "json", 0, false, "Print the response as JSON")
	if op.Method == "DELETE" {
		c.fs.BoolVar(&c.yes, "yes", 'y', false, "Don't ask for confirmation")
	}
	c.fs.StringVar(&c.identity, "identity", 'i', "", "Cloud identity to use")
	return c
}

// argName is how a path parameter reads in usage: <cluster> for
// {cluster-id}.
func argName(a Arg) string { return strings.TrimSuffix(a.Param, "-id") }

func (c *opCommand) FlagSet() *mflags.FlagSet { return c.fs }

func (c *opCommand) Usage() string { return c.op.Summary }

func (c *opCommand) Run(fs *mflags.FlagSet, _ []string) error {
	ctx := context.Background()
	for i, a := range c.op.Args {
		if c.args[i] == "" {
			return fmt.Errorf("missing %s argument", argName(a))
		}
	}
	backend, err := c.e.Connect(ctx, c.identity)
	if err != nil {
		return err
	}

	path := c.op.Path
	for i, a := range c.op.Args {
		v := c.args[i]
		if a.Resolve != "" {
			if v, err = backend.Resolve(ctx, a.Resolve, v); err != nil {
				return err
			}
		}
		path = strings.ReplaceAll(path, "{"+a.Param+"}", url.PathEscape(v))
	}

	// Only flags given on the command line are sent. With a PATCH that is
	// exactly a merge patch; for anything else, cloud says what's missing.
	query := url.Values{}
	body := map[string]any{}
	for _, f := range c.op.Flags {
		if fl := fs.Lookup(f.Name); fl == nil || !fl.HasValue {
			continue
		}
		raw := *c.flags[f.Name]
		if f.InQuery {
			query.Set(f.Field, raw)
			continue
		}
		v, err := typed(f.Type, raw)
		if err != nil {
			return fmt.Errorf("--%s: %w", f.Name, err)
		}
		setPath(body, f.Field, v)
	}

	if c.op.Method == "DELETE" && !c.yes {
		ok, err := c.e.Confirm(fmt.Sprintf("%s %s %s?", c.op.Verb, c.op.Resource, strings.Join(c.args, " ")))
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("cancelled")
		}
	}

	var payload []byte
	if c.op.ContentType != "" {
		if payload, err = json.Marshal(body); err != nil {
			return err
		}
	}
	status, resp, err := backend.Do(ctx, c.op.Method, c.e.Spec.Base+path, query, c.op.ContentType, payload)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return problemError(status, resp)
	}
	return c.render(resp)
}

// APIError is a v2 error: RFC 9457 problem details.
type APIError struct {
	Status int
	// Type identifies the kind of problem.
	Type   string
	Title  string
	Detail string
}

func (e *APIError) Error() string {
	switch {
	case e.Detail != "":
		return e.Detail
	case e.Title != "":
		return e.Title
	}
	return fmt.Sprintf("cloud returned %d", e.Status)
}

func problemError(status int, body []byte) error {
	var p struct {
		Type   string `json:"type"`
		Title  string `json:"title"`
		Detail string `json:"detail"`
	}
	if json.Unmarshal(body, &p) == nil && (p.Title != "" || p.Detail != "") {
		return &APIError{Status: status, Type: p.Type, Title: p.Title, Detail: p.Detail}
	}
	// Not problem details: a proxy or something outside v2 answered.
	return &APIError{Status: status, Detail: strings.TrimSpace(string(body))}
}

// render prints a list ({"items": [...]}, by convention) as a table, an
// object as one line per leaf (tags.env  prod), which greps and reads well,
// and anything else as JSON.
func (c *opCommand) render(resp []byte) error {
	if len(bytes.TrimSpace(resp)) == 0 {
		return nil
	}
	var obj map[string]any
	if c.json || json.Unmarshal(resp, &obj) != nil {
		return printJSON(c.e.Out, resp)
	}
	if items, ok := listItems(obj); ok && len(c.op.Columns) > 0 {
		return printTable(c.e.Out, c.op.Columns, items)
	}
	var rows [][2]string
	flattenValue("", obj, &rows)
	tw := tabwriter.NewWriter(c.e.Out, 0, 4, 2, ' ', 0)
	for _, r := range rows {
		fmt.Fprintf(tw, "%s\t%s\n", r[0], r[1])
	}
	return tw.Flush()
}

func flattenValue(prefix string, v any, rows *[][2]string) {
	switch t := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			name := k
			if prefix != "" {
				name = prefix + "." + k
			}
			flattenValue(name, t[k], rows)
		}
	case []any:
		parts := make([]string, len(t))
		for i, x := range t {
			switch x.(type) {
			case map[string]any, []any:
				b, _ := json.Marshal(x)
				parts[i] = string(b)
			default:
				parts[i] = scalar(x)
			}
		}
		*rows = append(*rows, [2]string{prefix, strings.Join(parts, ",")})
	default:
		*rows = append(*rows, [2]string{prefix, scalar(t)})
	}
}

func scalar(v any) string {
	switch t := v.(type) {
	case nil:
		return "-"
	case float64:
		if t == float64(int64(t)) {
			return fmt.Sprint(int64(t))
		}
	}
	return fmt.Sprint(v)
}

func printJSON(w io.Writer, data []byte) error {
	var buf bytes.Buffer
	if err := json.Indent(&buf, data, "", "  "); err != nil {
		_, err = w.Write(data)
		return err
	}
	buf.WriteByte('\n')
	_, err := w.Write(buf.Bytes())
	return err
}

// boolString is a bool flag stored as a string, so the engine can tell
// "not given" from "false" and treat every flag the same way.
type boolString struct{ v *string }

func (b *boolString) String() string { return *b.v }
func (b *boolString) Set(s string) error {
	if s == "" {
		s = "true"
	}
	*b.v = s
	return nil
}
func (b *boolString) IsBool() bool { return true }
func (b *boolString) Type() string { return "bool" }

// listItems returns a list response's items, when every one is an object.
func listItems(obj map[string]any) ([]map[string]any, bool) {
	raw, ok := obj["items"].([]any)
	if !ok {
		return nil, false
	}
	items := make([]map[string]any, 0, len(raw))
	for _, x := range raw {
		m, ok := x.(map[string]any)
		if !ok {
			return nil, false
		}
		items = append(items, m)
	}
	return items, true
}

// printTable prints one row per item, in the spec's columns.
func printTable(w io.Writer, cols []string, items []map[string]any) error {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	header := make([]string, len(cols))
	for i, k := range cols {
		header[i] = strings.ToUpper(k)
	}
	fmt.Fprintln(tw, strings.Join(header, "\t"))
	for _, item := range items {
		row := make([]string, len(cols))
		for i, k := range cols {
			row[i] = scalar(item[k])
		}
		fmt.Fprintln(tw, strings.Join(row, "\t"))
	}
	return tw.Flush()
}
