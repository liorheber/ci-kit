package changefacts

import (
	"encoding/json"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/liorheber/ci-kit/internal/gitx"
	"gopkg.in/yaml.v3"
)

var (
	module  = regexp.MustCompile(`^(?:require\s+)?([A-Za-z0-9_./-]+)\s+(v[0-9][a-zA-Z0-9.+-]*)$`)
	pkgName = regexp.MustCompile(`^(?:@[a-zA-Z0-9_.-]+/)?[a-zA-Z0-9_.-]{1,100}$`)
	version = regexp.MustCompile(`^[~^<>= ]*v?[0-9][0-9.x* +~-]{0,32}$`)
)

// Compare complete manifests. A missing side is accepted only when Git
// explicitly identified the file as added or deleted.
type Manifests struct {
	count   int
	Limited bool
}

func (m *Manifests) Read(cwd, p, base, head string) []Fact {
	switch path.Base(p) {
	case "package.json", "action.yml", "action.yaml", "go.mod":
	default:
		return nil
	}
	if m.count >= 12 {
		m.Limited = true
		return nil
	}
	m.count++
	read := func(sha string) ([]declaration, bool) {
		if sha == "" {
			return nil, true
		}
		obj := sha + ":" + p
		size, err := gitx.Run(cwd, "cat-file", "-s", obj)
		if err != nil {
			return nil, false
		}
		n, err := strconv.Atoi(strings.TrimSpace(size))
		if err != nil || n > 256<<10 {
			return nil, false
		}
		src, err := gitx.Run(cwd, "cat-file", "blob", obj)
		if err != nil {
			return nil, false
		}
		return parseManifest(path.Base(p), src)
	}
	old, ok := read(base)
	if !ok {
		m.Limited = true
		return nil
	}
	next, ok := read(head)
	if !ok {
		m.Limited = true
		return nil
	}
	return compare(p, base, head, old, next)
}

func parseManifest(file, src string) ([]declaration, bool) {
	var decls []declaration
	if file == "go.mod" {
		block := false
		for i, raw := range strings.Split(src, "\n") {
			line, _, _ := strings.Cut(raw, "//")
			line = strings.TrimSpace(line)
			if line == "require (" {
				block = true
				continue
			}
			if line == ")" {
				block = false
				continue
			}
			if !block && !strings.HasPrefix(line, "require ") {
				continue
			}
			if m := module.FindStringSubmatch(line); m != nil {
				decls = append(decls, declaration{kind: "dependency", name: m[1], value: m[2], line: i + 1})
			}
		}
		return decls, true
	}
	npm := file == "package.json"
	if npm && !json.Valid([]byte(src)) {
		return nil, false
	}
	var doc yaml.Node
	if yaml.Unmarshal([]byte(src), &doc) != nil || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, false
	}
	root := doc.Content[0].Content
	for i := 0; i < len(root); i += 2 {
		key, group := root[i].Value, root[i+1]
		if npm && key != "dependencies" && key != "devDependencies" && key != "peerDependencies" && key != "optionalDependencies" || !npm && key != "inputs" {
			continue
		}
		if group.Kind != yaml.MappingNode {
			return nil, false
		}
		for j := 0; j < len(group.Content); j += 2 {
			k, v := group.Content[j], group.Content[j+1]
			if !pkgName.MatchString(k.Value) {
				continue
			}
			if npm {
				ver := v.Value
				if !version.MatchString(ver) {
					ver = ""
				}
				decls = append(decls, declaration{kind: "dependency", scope: key, name: k.Value, value: ver, line: k.Line})
			} else if v.Kind == yaml.MappingNode {
				def := ""
				for t := 0; t < len(v.Content); t += 2 {
					if v.Content[t].Value == "default" && scalar.MatchString(v.Content[t+1].Value) {
						def = v.Content[t+1].Value
					}
				}
				decls = append(decls, declaration{kind: "input", name: k.Value, value: def, line: k.Line})
			}
		}
	}
	return decls, true
}
