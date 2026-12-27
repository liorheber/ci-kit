package release

import (
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"strings"

	"github.com/liorheber/ci-kit/internal/diffparse"
	"github.com/liorheber/ci-kit/internal/review"
)

// Keep review prompts separate from release copy, model inputs and the gate.
// A changed declaration is evidence for a reviewer, not proof of runtime behavior.
type previewPoint struct {
	location               Evidence
	name, detail, addendum string
}

const maxPreviewPoints = 3

var (
	actionInput = regexp.MustCompile(`^\s*(INPUT_[A-Z0-9_]+):\s*\$\{\{\s*inputs\.([a-zA-Z][a-zA-Z0-9_-]{0,63})(?:\s*\|\|\s*(github\.[a-z._]+))?\s*\}\}\s*$`)
	commandName = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,63}$`)
	flagHelp    = regexp.MustCompile(`^[a-z][a-zA-Z0-9 ,.'()-]{3,100}$`)
)

// Only describe a fallback when it replaces a direct reference to the same
// input in the same binding. Never quote arbitrary YAML values or expressions.
func actionFallback(p, sha string, h diffparse.Hunk) (previewPoint, bool) {
	action := actionManifest.FindStringSubmatch(p)
	if action == nil || len(h.Lines) != 2 || h.Lines[0].Kind != diffparse.KindDel || h.Lines[1].Kind != diffparse.KindAdd {
		return previewPoint{}, false
	}
	old, next := actionInput.FindStringSubmatch(h.Lines[0].Text), actionInput.FindStringSubmatch(h.Lines[1].Text)
	if old == nil || next == nil || old[1] != next[1] || old[2] != next[2] || old[3] != "" || review.Sanitize(next[2]) != next[2] {
		return previewPoint{}, false
	}
	value := map[string]string{
		"github.event.pull_request.head.sha": "the PR head SHA",
		"github.event.pull_request.base.sha": "the PR base SHA",
		"github.sha":                         "the event SHA",
		"github.ref":                         "the event ref",
	}[next[3]]
	if value == "" {
		return previewPoint{}, false
	}
	name := action[1] + " action"
	return previewPoint{
		location: Evidence{Path: p, SHA: sha, Line: h.Lines[1].NewLine},
		name:     name,
		detail:   "An empty " + next[2] + " input now falls back to " + value + " when available.",
		addendum: "The " + name + " uses " + value + " if " + next[2] + " is empty.",
	}, true
}

func (s signalSet) newOptions(cwd string, limit int) []previewPoint {
	type key struct{ path, name string }
	before := map[key]bool{}
	for _, v := range s.declarations {
		if v.removed {
			before[key{v.evidence.Path, v.key}] = true
		}
	}
	var points []previewPoint
	parsed := map[string]map[int]previewPoint{}
	for _, v := range s.declarations {
		if len(points) >= limit {
			break
		}
		p := v.evidence.Path
		if v.removed || !strings.HasSuffix(p, ".go") || !strings.HasPrefix(v.key, "--") || before[key{p, v.key}] {
			continue
		}
		// Parse only a few committed blobs. The working tree might not be
		// checked out at the PR head. Skip ambiguous or unavailable context.
		if _, ok := parsed[p]; !ok && len(parsed) < maxPreviewPoints {
			src, err := boundedHistory(cwd, "cat-file", "blob", v.evidence.SHA+":"+p)
			parsed[p] = nil
			if err == nil && len(src) <= 256<<10 {
				parsed[p] = optionPoints(src)
			}
		}
		point, ok := parsed[p][v.evidence.Line]
		if ok && strings.HasSuffix(point.name, " "+v.key) {
			point.location = v.evidence
			points = append(points, point)
		}
	}
	return points
}

// Resolve a local flag set and its literal command in the same function.
// Avoid guessing the command from a filename or a shared flag name.
func optionPoints(src string) map[int]previewPoint {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "", src, parser.SkipObjectResolution)
	if err != nil {
		return nil
	}
	pkg := ""
	for _, imp := range file.Imports {
		if literal(imp.Path) == "flag" {
			pkg = "flag"
			if imp.Name != nil {
				pkg = imp.Name.Name
			}
		}
	}
	if pkg == "" {
		return nil
	}
	points := map[int]previewPoint{}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		names := map[string]string{}
		sets := map[string]string{}
		for _, stmt := range fn.Body.List {
			var expr ast.Expr
			var target string
			switch st := stmt.(type) {
			case *ast.DeclStmt:
				d, ok := st.Decl.(*ast.GenDecl)
				if ok && d.Tok == token.CONST && len(d.Specs) == 1 {
					v := d.Specs[0].(*ast.ValueSpec)
					if len(v.Names) == 1 && len(v.Values) == 1 {
						names[v.Names[0].Name] = literal(v.Values[0])
					}
				}
			case *ast.AssignStmt:
				for _, lhs := range st.Lhs {
					if id, ok := lhs.(*ast.Ident); ok {
						delete(sets, id.Name)
					}
				}
				if len(st.Lhs) == 1 && len(st.Rhs) == 1 {
					expr = st.Rhs[0]
					if id, ok := st.Lhs[0].(*ast.Ident); ok {
						target = id.Name
					}
				}
			case *ast.ExprStmt:
				expr = st.X
			}
			call, ok := expr.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				continue
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				continue
			}
			obj, ok := sel.X.(*ast.Ident)
			if !ok {
				continue
			}
			if obj.Name == pkg && sel.Sel.Name == "NewFlagSet" && target != "" {
				name := literal(call.Args[0])
				if id, ok := call.Args[0].(*ast.Ident); ok {
					name = names[id.Name]
				}
				sets[target] = name
				continue
			}
			cmd := sets[obj.Name]
			if !commandName.MatchString(cmd) || review.Sanitize(cmd) != cmd || len(call.Args) < 3 {
				continue
			}
			args := call.Args[len(call.Args)-3:]
			name := literal(args[0])
			if !commandName.MatchString(name) || review.Sanitize(name) != name {
				continue
			}
			point := previewPoint{name: cmd + " --" + name, detail: "New CLI option."}
			if help := literal(args[2]); flagHelp.MatchString(help) && review.Sanitize(help) == help {
				point.detail = sentence(help)
			}
			if d, ok := args[1].(*ast.Ident); ok && d.Name == "false" && (sel.Sel.Name == "Bool" || sel.Sel.Name == "BoolVar") {
				point.detail += " Off by default."
				point.addendum = "The new " + point.name + " is opt-in."
			}
			points[fset.PositionFor(call.Pos(), false).Line] = point
		}
	}
	return points
}

func literal(e ast.Expr) string {
	if lit, ok := e.(*ast.BasicLit); ok && lit.Kind == token.STRING {
		return strings.Trim(lit.Value, `"`)
	}
	return ""
}
