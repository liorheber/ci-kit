package prbrief

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/liorheber/ci-kit/internal/diffparse"
	"github.com/liorheber/ci-kit/internal/githubx"
	"github.com/liorheber/ci-kit/internal/review"
)

// Inspect only changed, size-limited blobs from the selected commit. Match
// unqualified calls in tests by directory, package and function. This is a
// navigation hint, never a claim that a test ran or that it covers a branch.
type goFunction struct{ dir, pkg, name string }
type functionSpan struct {
	start, end int
	key        goFunction
}
type goExample struct {
	Path, Name, URL string
	Line            int
}
type writeHint struct{ method, collection, surface string }
type selectorUse struct {
	spec, name string
	line       int
}
type goEvidence struct {
	uses      map[string][]selectorUse
	functions map[string][]functionSpan
	writes    map[string]map[int]writeHint
	examples  map[goFunction]goExample
	callers   map[goFunction][]goFunction
}

var simpleTest = regexp.MustCompile(`^Test[A-Z0-9_][a-zA-Z0-9_]{0,95}$`)

func (g *goEvidence) index(name, src string) {
	if g.functions == nil {
		g.uses = map[string][]selectorUse{}
		g.functions = map[string][]functionSpan{}
		g.writes = map[string]map[int]writeHint{}
		g.examples = map[goFunction]goExample{}
		g.callers = map[goFunction][]goFunction{}
	}
	set := token.NewFileSet()
	file, err := parser.ParseFile(set, name, src, parser.SkipObjectResolution)
	if err != nil {
		return
	}
	httpName := ""
	aliases := map[string]string{}
	for _, imp := range file.Imports {
		if spec, err := strconv.Unquote(imp.Path.Value); err == nil {
			alias := path.Base(spec)
			if imp.Name != nil {
				alias = imp.Name.Name
			}
			aliases[alias] = spec
		}
		if imp.Path.Value == `"net/http"` {
			httpName = "http"
			if imp.Name != nil {
				httpName = imp.Name.Name
			}
		}
	}
	line := func(pos token.Pos) int { return set.PositionFor(pos, false).Line }
	key := func(s string) goFunction { return goFunction{path.Dir(name), file.Name.Name, s} }
	for _, d := range file.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		if strings.HasSuffix(name, "_test.go") {
			if fn.Recv != nil || !simpleTest.MatchString(fn.Name.Name) {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				if call, ok := n.(*ast.CallExpr); ok {
					if id, ok := call.Fun.(*ast.Ident); ok && g.examples[key(id.Name)].Path == "" {
						g.examples[key(id.Name)] = goExample{Path: name, Line: line(fn.Pos()), Name: fn.Name.Name}
					}
				}
				return true
			})
			continue
		}
		if fn.Recv == nil {
			g.functions[name] = append(g.functions[name], functionSpan{line(fn.Pos()), line(fn.End()), key(fn.Name.Name)})
		}
		// Keep one-hop calls local. A test invoking a wrapper is a lead,
		// not proof that the wrapper reaches the call on every path.
		routes := map[string]string{}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if bind, ok := n.(*ast.AssignStmt); ok && len(bind.Lhs) == len(bind.Rhs) {
				for i, left := range bind.Lhs {
					if id, ok := left.(*ast.Ident); ok {
						if _, ambiguous := routes[id.Name]; ambiguous {
							routes[id.Name] = ""
						} else {
							routes[id.Name] = routeShape(bind.Rhs[i], nil)
						}
					}
				}
			}
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if id, ok := call.Fun.(*ast.Ident); ok && fn.Recv == nil && id.Name != fn.Name.Name {
				k := key(id.Name)
				if len(g.callers[k]) < 16 {
					g.callers[k] = append(g.callers[k], key(fn.Name.Name))
				}
			}
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && len(g.uses[name]) < 256 {
				if id, ok := sel.X.(*ast.Ident); ok && aliases[id.Name] != "" {
					g.uses[name] = append(g.uses[name], selectorUse{aliases[id.Name], sel.Sel.Name, line(sel.Pos())})
				}
			}
			if httpName == "" {
				return true
			}
			for idx, arg := range call.Args {
				sel, ok := arg.(*ast.SelectorExpr)
				if !ok {
					continue
				}
				if id, ok := sel.X.(*ast.Ident); !ok || id.Name != httpName {
					continue
				}
				switch sel.Sel.Name {
				case "MethodPost", "MethodPatch", "MethodPut", "MethodDelete":
					if g.writes[name] == nil {
						g.writes[name] = map[int]writeHint{}
					}
					hint := writeHint{method: strings.ToUpper(strings.TrimPrefix(sel.Sel.Name, "Method"))}
					if idx+1 < len(call.Args) {
						hint.collection = collectionSuffix(call.Args[idx+1])
						switch routeShape(call.Args[idx+1], routes) {
						case "pull/artifacts":
							if hint.method == "PUT" {
								hint.surface = "PR artifacts"
							}
						case "pull/reviews":
							if hint.method == "POST" {
								hint.surface = "PR reviews"
							}
						}
					}
					g.writes[name][line(sel.Pos())] = hint
				}
			}
			return true
		})
	}
}

func (g *goEvidence) enrich(item *ReviewItem, hunks []diffparse.Hunk, repo, head string) {
	if item.Side != "head" || path.Ext(item.Path) != ".go" {
		return
	}
	funcs := g.functions[item.Path]
	for _, hunk := range hunks {
		for _, l := range hunk.Lines {
			if l.Kind != diffparse.KindAdd {
				continue
			}
			for len(funcs) > 0 && funcs[0].end < l.NewLine {
				funcs = funcs[1:]
			}
			if len(funcs) > 0 && funcs[0].start <= l.NewLine && len(item.Functions) < 12 {
				name := funcs[0].key.name
				if (len(item.Functions) == 0 || item.Functions[len(item.Functions)-1] != name) && review.Sanitize(name) == name {
					item.Functions = append(item.Functions, name)
				}
			}
			hint := g.writes[item.Path][l.NewLine]
			method := hint.method
			if method != "" && item.priority < 7 {
				item.priority, item.Line, item.method = 7, l.NewLine, method
				item.Reason = "HTTP " + method
				item.Check = "Simulate a timeout after the server accepts the " + method + ". Retry once and verify the operation takes effect only once."
				if method == "POST" && hint.collection != "" {
					item.question = "Can a retry create duplicate " + hint.collection + "?"
					item.Check = "Have a test server accept the POST but drop its response. Retry once. The number of " + hint.collection + " should increase by exactly one in total."
				}
				item.indirect = false
				item.surface = hint.surface
				switch hint.surface {
				case "PR artifacts":
					item.question = "Artifact upload failure"
					item.Check = "Simulate a 403. The comment should still show the result without a broken link."
				case "PR reviews":
					item.question = "Duplicate inline comments"
					item.Check = "Have the server save a review but drop its response. Retry the submission. Each finding should appear once."
				}
				item.example = nil
			}
			if item.example == nil && (item.method == "" || l.NewLine == item.Line) {
				if len(funcs) == 0 || funcs[0].start > l.NewLine {
					continue
				}
				key := funcs[0].key
				ref, ok := g.examples[key]
				if !ok && item.method != "" {
					for _, caller := range g.callers[key] {
						if ref, ok = g.examples[caller]; ok {
							item.indirect = true
							break
						}
					}
				}
				if ok {
					ref.URL = githubx.BlobURL(repo, head, ref.Path, ref.Line)
					item.example = &ref
				}
			}
		}
	}
}

// Accept only a simple plural resource such as "/orders" in the URL
// argument. Never copy a full URL, parameters or a dynamic identifier.
var collectionPattern = regexp.MustCompile(`^"/([a-z]{2,23}s)"$`)

func collectionSuffix(expr ast.Expr) string {
	if sum, ok := expr.(*ast.BinaryExpr); ok && sum.Op == token.ADD {
		expr = sum.Y
	}
	if lit, ok := expr.(*ast.BasicLit); ok {
		if m := collectionPattern.FindStringSubmatch(lit.Value); m != nil {
			return m[1]
		}
	}
	return ""
}

// Recognize a GitHub PR API route in a literal, format string or local prefix.
// Return only the route class. Do not expose any URL or format arguments.
var pullRoute = regexp.MustCompile(`/repos/[^/?#]+/[^/?#]+/pulls/[^/?#]+(?:/(artifacts|reviews)(?:/[^/?#]+)?)?$`)

func routeShape(expr ast.Expr, vars map[string]string) string {
	switch e := expr.(type) {
	case *ast.Ident:
		return vars[e.Name]
	case *ast.CallExpr:
		if sel, ok := e.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Sprintf" && len(e.Args) > 0 {
			if lit, ok := e.Args[0].(*ast.BasicLit); ok {
				return routeShape(lit, nil)
			}
		}
	case *ast.BinaryExpr:
		if e.Op == token.ADD && routeShape(e.X, vars) == "pull" {
			if suffix := collectionSuffix(e.Y); suffix == "reviews" || suffix == "artifacts" {
				return "pull/" + suffix
			}
		}
	case *ast.BasicLit:
		if e.Kind == token.STRING {
			if match := pullRoute.FindStringSubmatch(e.Value[1 : len(e.Value)-1]); match != nil {
				if match[1] == "" {
					return "pull"
				}
				return "pull/" + match[1]
			}
		}
	}
	return ""
}

// A matching selector is stronger navigation evidence than a package import.
// It is still a static reference, not proof the call executes at runtime.
func (g *goEvidence) linkUse(ref *Reference, item ReviewItem, packages map[string][]string) {
	for _, use := range g.uses[ref.Path] {
		for _, name := range item.Functions {
			if use.name != name {
				continue
			}
			for _, file := range packages[use.spec] {
				if file == item.Path {
					ref.Symbol, ref.Line = name, use.line
					return
				}
			}
		}
	}
}
