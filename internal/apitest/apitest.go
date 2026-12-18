// Package apitest checks HTTP responses against the service's OpenAPI
// contract, api/openapi.yaml. Tests only: it is never linked into the
// service, and it is the only package that imports kin-openapi (ADR 0002).
package apitest

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
)

// standardHeaders are set by net/http, not the service, so the contract
// doesn't document them.
var standardHeaders = map[string]bool{
	"Allow": true, "Connection": true, "Content-Length": true, "Content-Type": true,
	"Date": true, "Transfer-Encoding": true, "X-Content-Type-Options": true,
}

// Spec is a loaded, validated OpenAPI document.
type Spec struct {
	doc *openapi3.T
}

// Operation is one documented method and path pattern, with its documented
// response statuses in ascending order.
type Operation struct {
	Method   string
	Path     string
	Statuses []int
}

// Route returns the operation as a ServeMux pattern, e.g. "GET /healthz".
func (o Operation) Route() string { return o.Method + " " + o.Path }

// Load reads and validates the OpenAPI document at path.
func Load(path string) (*Spec, error) {
	doc, err := openapi3.NewLoader().LoadFromFile(path)
	if err != nil {
		return nil, fmt.Errorf("load %s: %w", path, err)
	}
	if err := doc.Validate(context.Background()); err != nil {
		return nil, fmt.Errorf("validate %s: %w", path, err)
	}
	s := &Spec{doc: doc}
	if err := s.lint(); err != nil {
		return nil, fmt.Errorf("%s is too loose for the contract test to check:\n%w", path, err)
	}
	return s, nil
}

// lint rejects what kin-openapi would let through unchecked: a response
// without a body schema is never validated, and an object schema without
// additionalProperties: false accepts undocumented fields. Requiring a
// required list makes a missing field fail too.
func (s *Spec) lint() error {
	var errs []error
	for _, op := range s.Operations() {
		o := s.doc.Paths.Value(op.Path).GetOperation(op.Method)
		// default and ranges (4XX) can't be checked both ways: no scenario
		// can show a range is fully produced. List the codes instead.
		for _, code := range slices.Sorted(maps.Keys(o.Responses.Map())) {
			if _, err := strconv.Atoi(code); err != nil {
				errs = append(errs, fmt.Errorf("%s: response %q is not a status code; list each status the route returns", op.Route(), code))
			}
		}
		for _, status := range op.Statuses {
			where := fmt.Sprintf("%s %d", op.Route(), status)
			resp := o.Responses.Status(status).Value
			if status == http.StatusNoContent || status == http.StatusNotModified {
				continue // no body by definition
			}
			if len(resp.Content) == 0 {
				errs = append(errs, fmt.Errorf("%s: no content; document the body and its schema", where))
				continue
			}
			for mime, media := range resp.Content {
				if media.Schema == nil {
					errs = append(errs, fmt.Errorf("%s %s: no schema", where, mime))
					continue
				}
				errs = append(errs, lintSchema(where+" "+mime, "schema", media.Schema)...)
			}
		}
	}
	return errors.Join(errs...)
}

func lintSchema(where, path string, ref *openapi3.SchemaRef) []error {
	if ref == nil || ref.Value == nil {
		return nil
	}
	sc := ref.Value
	var errs []error
	if sc.Type.Includes(openapi3.TypeObject) || len(sc.Properties) > 0 {
		if ap := sc.AdditionalProperties.Has; ap == nil || *ap {
			errs = append(errs, fmt.Errorf("%s: %s: object without additionalProperties: false", where, path))
		}
		if len(sc.Required) == 0 {
			errs = append(errs, fmt.Errorf("%s: %s: object with no required list", where, path))
		}
		// An optional field can't be shown to be sent, so it could be
		// documented and never produced: every field must be required.
		for _, name := range slices.Sorted(maps.Keys(sc.Properties)) {
			if !slices.Contains(sc.Required, name) {
				errs = append(errs, fmt.Errorf("%s: %s: property %s is optional; list it in required", where, path, name))
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(sc.Properties)) {
		errs = append(errs, lintSchema(where, path+".properties."+name, sc.Properties[name])...)
	}
	errs = append(errs, lintSchema(where, path+".items", sc.Items)...)
	errs = append(errs, lintSchema(where, path+".additionalProperties", sc.AdditionalProperties.Schema)...)
	for name, refs := range map[string]openapi3.SchemaRefs{"allOf": sc.AllOf, "oneOf": sc.OneOf, "anyOf": sc.AnyOf} {
		for i, r := range refs {
			errs = append(errs, lintSchema(where, fmt.Sprintf("%s.%s[%d]", path, name, i), r)...)
		}
	}
	return errs
}

// Operations returns every documented operation, sorted by route.
func (s *Spec) Operations() []Operation {
	var ops []Operation
	for path, item := range s.doc.Paths.Map() {
		for method, op := range item.Operations() {
			o := Operation{Method: method, Path: path}
			for code := range op.Responses.Map() {
				if n, err := strconv.Atoi(code); err == nil {
					o.Statuses = append(o.Statuses, n)
				}
			}
			slices.Sort(o.Statuses)
			ops = append(ops, o)
		}
	}
	slices.SortFunc(ops, func(a, b Operation) int { return strings.Compare(a.Route(), b.Route()) })
	return ops
}

// Check validates a response to route ("METHOD /path" as documented) against
// the spec: the status must be documented for that operation, and headers
// and body must match it. resp.Body is ignored; pass the body read from it.
func (s *Spec) Check(ctx context.Context, route string, resp *http.Response, body []byte) error {
	method, path, _ := strings.Cut(route, " ")
	item := s.doc.Paths.Value(path)
	var op *openapi3.Operation
	if item != nil {
		op = item.GetOperation(method)
	}
	if op == nil {
		return fmt.Errorf("%s is not in the spec", route)
	}
	documented := op.Responses.Status(resp.StatusCode)
	if documented == nil {
		return fmt.Errorf("status %d is not documented for %s", resp.StatusCode, route)
	}
	// kin-openapi checks documented headers are sent; this checks the
	// reverse, except headers net/http itself manages.
	for name := range resp.Header {
		if standardHeaders[name] {
			continue
		}
		if !slices.ContainsFunc(slices.Collect(maps.Keys(documented.Value.Headers)), func(h string) bool {
			return http.CanonicalHeaderKey(h) == name
		}) {
			return fmt.Errorf("%s %d: header %s is not documented", route, resp.StatusCode, name)
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, path, http.NoBody)
	if err != nil {
		return fmt.Errorf("check %s: %w", route, err)
	}
	in := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{
			Request: req,
			Route:   &routers.Route{Spec: s.doc, Path: path, PathItem: item, Method: method, Operation: op},
		},
		Status:  resp.StatusCode,
		Header:  resp.Header,
		Options: &openapi3filter.Options{IncludeResponseStatus: true, MultiError: true},
	}
	in.SetBodyBytes(body)
	if err := openapi3filter.ValidateResponse(ctx, in); err != nil {
		return fmt.Errorf("%s %d: %w", route, resp.StatusCode, err)
	}
	return nil
}

// openAPIPath writes a ServeMux path the way OpenAPI writes it: "/{$}"
// (exactly "/") is "/", and a rest wildcard "{name...}" is "{name}".
func openAPIPath(p string) string {
	p = strings.TrimSuffix(p, "{$}")
	return strings.ReplaceAll(p, "...}", "}")
}

// SourceRoutes returns the ServeMux patterns registered in the non-test Go
// files under root, sorted. It finds every call to a Handle or HandleFunc
// method: the pattern must be a string literal (so the contract test can see
// it) and must name a method, as the contract is per method; anything else
// is an error. The one exception is a Handle whose first argument is ctx,
// such as slog's Handle(ctx, record), which is not a route.
func SourceRoutes(root string) ([]string, error) {
	fset := token.NewFileSet()
	var routes []string
	var errs []error
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && (d.Name() == "testdata" || d.Name() == "vendor" || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || (sel.Sel.Name != "Handle" && sel.Sel.Name != "HandleFunc") {
				return true
			}
			pos := fset.Position(call.Pos())
			if id, ok := call.Args[0].(*ast.Ident); ok && id.Name == "ctx" && sel.Sel.Name == "Handle" {
				return true
			}
			lit, ok := call.Args[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				errs = append(errs, fmt.Errorf("%s: route pattern is not a string literal; use one so the contract test sees the route", pos))
				return true
			}
			pattern, err := strconv.Unquote(lit.Value)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", pos, err))
				return true
			}
			method, rest, ok := strings.Cut(pattern, " ")
			rest = strings.TrimSpace(rest)
			switch {
			case !ok || method == "" || method != strings.ToUpper(method):
				errs = append(errs, fmt.Errorf("%s: route %q has no method; write \"GET /path\"", pos, pattern))
			case !strings.HasPrefix(rest, "/"):
				errs = append(errs, fmt.Errorf("%s: route %q has a host; the contract has no host patterns", pos, pattern))
			default:
				routes = append(routes, method+" "+openAPIPath(rest))
			}
			return true
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	slices.Sort(routes)
	return routes, nil
}

// WrongMethod returns a method that no operation on path documents, for
// probing the path's 405. It returns "" when the path documents them all.
func (s *Spec) WrongMethod(path string) string {
	item := s.doc.Paths.Value(path)
	for _, m := range []string{http.MethodDelete, http.MethodPatch, http.MethodPut, http.MethodPost, http.MethodGet} {
		if item == nil || item.GetOperation(m) == nil {
			return m
		}
	}
	return ""
}
