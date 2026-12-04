// Package cloudcli builds `miren cloud api` from the OpenAPI document Miren
// Cloud serves at /api/v2/spec.
//
// The document is plain OpenAPI with no CLI hints. The CLI is a thin shim
// over it: path parameters become positional arguments, query parameters and
// request body fields become flags, and responses print as key/value pairs
// or JSON. It relies on three v2 conventions beyond OpenAPI, versioned by
// x-miren-conventions: operationIds are resource.verb (which names the
// command), the canonical {cluster-id} and {org-id} parameters accept a
// name the CLI resolves, and a list responds with {"items": [...]}, which
// prints as a table. Runtime never imports cloud's definitions, so cloud
// can add, change or retire endpoints without a runtime release.
package cloudcli

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// SupportedConventions is the newest x-miren-conventions this CLI follows.
const SupportedConventions = 1

// Resolvers maps a canonical path parameter to the kind of name the CLI
// accepts in its place. This is the v2 convention, not a per-endpoint hint.
var Resolvers = map[string]string{
	"cluster-id": "cluster",
	"org-id":     "organization",
}

// Spec is the part of the served document the CLI uses.
type Spec struct {
	Conventions int
	// Base is the path the operation paths are relative to (/api/v2).
	Base string
	Ops  []Op
	// Tags are resource descriptions, keyed by resource name.
	Tags map[string]string
}

// Op is one operation, shaped for the command line.
type Op struct {
	ID          string
	Resource    string
	Verb        string
	Method      string
	Path        string
	Summary     string
	Description string
	Args        []Arg
	Flags       []Flag
	// ContentType is the request body's media type, when it has one.
	ContentType string
	// Columns is what a list prints, from its item schema: id and name,
	// then the fields with an enum (a mode or a state, what you scan a list
	// for). Empty when the response isn't a list.
	Columns []string
}

// Arg is a path parameter, given positionally.
type Arg struct {
	Param   string
	Resolve string
	Doc     string
}

// Flag is a query parameter or a leaf of the request body.
type Flag struct {
	// Name is the flag: the field path with dots between objects and
	// dashes for underscores (window.start, miren-anywhere-mode).
	Name string
	// Field is where the value goes: the query parameter name, or the
	// body's dotted field path.
	Field   string
	InQuery bool
	// Type is the JSON schema type: string, integer, number, boolean, or
	// array (of strings, given comma-separated).
	Type    string
	Doc     string
	Enum    []string
	Example string
}

// UpgradeError says the spec is newer than this CLI.
type UpgradeError struct{ Have, Want int }

func (e *UpgradeError) Error() string {
	return fmt.Sprintf("this cloud's API uses conventions version %d, but this miren follows up to %d; upgrade the CLI (miren upgrade)", e.Want, e.Have)
}

type schema struct {
	Ref         string             `json:"$ref"`
	Type        string             `json:"type"`
	Description string             `json:"description"`
	Enum        []string           `json:"enum"`
	Example     any                `json:"example"`
	Items       *schema            `json:"items"`
	Properties  map[string]*schema `json:"properties"`
	AllOf       []*schema          `json:"allOf"`
}

type parameter struct {
	Name        string  `json:"name"`
	In          string  `json:"in"`
	Description string  `json:"description"`
	Schema      *schema `json:"schema"`
}

type operation struct {
	OperationID string      `json:"operationId"`
	Summary     string      `json:"summary"`
	Description string      `json:"description"`
	Parameters  []parameter `json:"parameters"`
	RequestBody struct {
		Content map[string]struct {
			Schema *schema `json:"schema"`
		} `json:"content"`
	} `json:"requestBody"`
	Responses map[string]struct {
		Content map[string]struct {
			Schema *schema `json:"schema"`
		} `json:"content"`
	} `json:"responses"`
}

// ParseSpec reads the served document.
func ParseSpec(data []byte) (*Spec, error) {
	var doc struct {
		Conventions int `json:"x-miren-conventions"`
		Servers     []struct {
			URL string `json:"url"`
		} `json:"servers"`
		Paths      map[string]map[string]operation `json:"paths"`
		Components struct {
			Schemas map[string]*schema `json:"schemas"`
		} `json:"components"`
		Tags []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"tags"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parse cloud API spec: %w", err)
	}
	if doc.Conventions == 0 {
		return nil, fmt.Errorf("cloud API spec has no x-miren-conventions")
	}
	if doc.Conventions > SupportedConventions {
		return nil, &UpgradeError{Have: SupportedConventions, Want: doc.Conventions}
	}
	spec := &Spec{Conventions: doc.Conventions, Base: "/api/v2", Tags: map[string]string{}}
	if len(doc.Servers) > 0 && doc.Servers[0].URL != "" {
		spec.Base = strings.TrimSuffix(doc.Servers[0].URL, "/")
	}
	for _, t := range doc.Tags {
		spec.Tags[t.Name] = t.Description
	}
	r := &resolver{schemas: doc.Components.Schemas}
	for path, methods := range doc.Paths {
		for method, o := range methods {
			resource, verb, ok := strings.Cut(o.OperationID, ".")
			if !ok || resource == "" || verb == "" {
				continue // not named by the convention: reachable through raw
			}
			op := Op{
				ID:          o.OperationID,
				Resource:    resource,
				Verb:        verb,
				Method:      strings.ToUpper(method),
				Path:        path,
				Summary:     o.Summary,
				Description: o.Description,
			}
			params := map[string]parameter{}
			for _, p := range o.Parameters {
				params[p.In+":"+p.Name] = p
			}
			// Positional arguments follow the path's order, not the
			// parameter list's.
			for _, name := range pathParams(path) {
				op.Args = append(op.Args, Arg{Param: name, Resolve: Resolvers[name], Doc: params["path:"+name].Description})
			}
			for _, p := range o.Parameters {
				if p.In != "query" {
					continue
				}
				f := r.leaf(p.Schema)
				f.Name = strings.ReplaceAll(p.Name, "_", "-")
				f.Field = p.Name
				f.InQuery = true
				if f.Doc == "" {
					f.Doc = p.Description
				}
				op.Flags = append(op.Flags, f)
			}
			for _, ct := range sortedKeys(o.RequestBody.Content) {
				op.ContentType = ct
				r.flatten(o.RequestBody.Content[ct].Schema, "", &op.Flags, 0)
				break
			}
			if resp, ok := o.Responses["200"]; ok {
				if media, ok := resp.Content["application/json"]; ok {
					op.Columns = r.columns(media.Schema)
				}
			}
			spec.Ops = append(spec.Ops, op)
		}
	}
	sort.Slice(spec.Ops, func(i, j int) bool { return spec.Ops[i].ID < spec.Ops[j].ID })
	return spec, nil
}

// Find returns the operation with the given ID.
func (s *Spec) Find(id string) (Op, bool) {
	for _, op := range s.Ops {
		if op.ID == id {
			return op, true
		}
	}
	return Op{}, false
}

func pathParams(path string) []string {
	var out []string
	for _, seg := range strings.Split(path, "/") {
		if strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") {
			out = append(out, seg[1:len(seg)-1])
		}
	}
	return out
}

type resolver struct {
	schemas map[string]*schema
}

// deref follows $ref and single-element allOf (how OpenAPI 3.0 documents a
// reference), keeping the outermost description.
func (r *resolver) deref(s *schema) *schema {
	desc := ""
	for i := 0; s != nil && i < 16; i++ {
		if desc == "" {
			desc = s.Description
		}
		switch {
		case s.Ref != "":
			s = r.schemas[strings.TrimPrefix(s.Ref, "#/components/schemas/")]
		case len(s.AllOf) == 1:
			s = s.AllOf[0]
		default:
			if desc != "" && s.Description != desc {
				c := *s
				c.Description = desc
				return &c
			}
			return s
		}
	}
	return s
}

// flatten turns an object schema into one flag per leaf. Objects nest with
// dots; anything that isn't a scalar or a list of strings is left to raw.
func (r *resolver) flatten(s *schema, prefix string, out *[]Flag, depth int) {
	s = r.deref(s)
	if s == nil || depth > 8 {
		return
	}
	for _, name := range sortedKeys(s.Properties) {
		field := name
		if prefix != "" {
			field = prefix + "." + name
		}
		prop := r.deref(s.Properties[name])
		if prop == nil {
			continue
		}
		if prop.Type == "object" || len(prop.Properties) > 0 {
			r.flatten(prop, field, out, depth+1)
			continue
		}
		f := r.leaf(prop)
		if f.Type == "" {
			continue
		}
		f.Field = field
		f.Name = strings.ReplaceAll(field, "_", "-")
		*out = append(*out, f)
	}
}

// columns reads a list's columns from its response schema: by convention a
// list is an object whose items property is an array of objects.
func (r *resolver) columns(s *schema) []string {
	s = r.deref(s)
	if s == nil || s.Properties["items"] == nil {
		return nil
	}
	items := r.deref(s.Properties["items"])
	if items == nil || items.Type != "array" {
		return nil
	}
	item := r.deref(items.Items)
	if item == nil {
		return nil
	}
	var cols []string
	for _, k := range []string{"id", "name"} {
		if item.Properties[k] != nil {
			cols = append(cols, k)
		}
	}
	for _, k := range sortedKeys(item.Properties) {
		if p := r.deref(item.Properties[k]); p != nil && len(p.Enum) > 0 && k != "id" && k != "name" {
			cols = append(cols, k)
		}
	}
	return cols
}

func (r *resolver) leaf(s *schema) Flag {
	s = r.deref(s)
	if s == nil {
		return Flag{}
	}
	f := Flag{Type: s.Type, Doc: s.Description, Enum: s.Enum}
	if s.Example != nil {
		f.Example = fmt.Sprint(s.Example)
	}
	switch s.Type {
	case "string", "integer", "number", "boolean":
	case "array":
		items := r.deref(s.Items)
		if items == nil || items.Type != "string" {
			return Flag{}
		}
		f.Enum = items.Enum
	default:
		return Flag{}
	}
	return f
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
