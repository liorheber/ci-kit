package prove

import (
	"context"
	"os"
	"os/exec"
	"path"
	"sort"
	"strings"
)

// ProjectPlan describes committed paths. Workloads are advisory --record
// values, never shell commands. Only the base is eligible for recording.
type ProjectPlan struct {
	Manifests   []string `json:"manifests,omitempty"`
	Lockfiles   []string `json:"lockfiles,omitempty"`
	SourceRoots []string `json:"source_roots,omitempty"`
	Workloads   []string `json:"workloads,omitempty"`
	Truncated   bool     `json:"truncated"`
}

func discoverProject(ctx context.Context, root, ref string, files []string) *ProjectPlan {
	plan := &ProjectPlan{}
	if len(files) == 0 {
		return plan
	}
	// gitx.Run buffers output without a limit. Read only bounded tree
	// metadata, without loading manifests, scripts or the working tree.
	cmd := exec.CommandContext(ctx, "git", "ls-tree", "-rz", "--full-tree", "--", ref)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=")
	out := limitedBuffer{limit: 16 << 20}
	cmd.Stdout = &out
	if cmd.Run() != nil {
		plan.Truncated = true
		return plan
	}
	tree := map[string]bool{}
	data := out.buf.String()
	for i := 0; data != ""; i++ {
		if i >= 100000 || ctx.Err() != nil {
			plan.Truncated = true
			break
		}
		var entry string
		entry, data, _ = strings.Cut(data, "\x00")
		meta, name, _ := strings.Cut(entry, "\t")
		if !(strings.HasPrefix(meta, "100644 blob ") || strings.HasPrefix(meta, "100755 blob ")) ||
			len(name) > 512 || !goPrefix.MatchString(name) {
			continue
		}
		full := "/" + name
		if strings.Contains(full, "/node_modules/") || strings.Contains(full, "/vendor/") && !strings.HasSuffix(full, "/vendor/modules.txt") {
			continue
		}
		tree[name] = true
	}
	plan.collect(tree, files)
	return plan
}

func (p *ProjectPlan) collect(tree map[string]bool, files []string) {
	dirs, goPackages := map[string]bool{}, map[string]bool{}
	python, node := map[string]bool{}, map[string]bool{}
	roots, workloads := map[string]bool{}, map[string]bool{}
	pythonRoot := func(dir string) string {
		return projectRoot(tree, dir, "pyproject.toml", "setup.py", "setup.cfg", "requirements.txt")
	}
	for _, file := range files {
		if !tree[file] {
			continue // added/deleted file, symlink, submodule or unsafe path
		}
		dir := path.Dir(file)
		for d := dir; !dirs[d]; d = path.Dir(d) {
			dirs[d] = true
		}
		switch path.Ext(file) {
		case ".go":
			goPackages[dir] = true
			roots[projectRoot(tree, dir, "go.mod")] = true
		case ".py":
			root := pythonRoot(dir)
			python[root] = true
			roots[sourceRoot(dir, root, "src")] = true
		case ".java":
			root := projectRoot(tree, dir, "pom.xml", "build.gradle", "build.gradle.kts")
			roots[sourceRoot(dir, root, "src/main/java")] = true
		default:
			root := projectRoot(tree, dir, "package.json")
			roots[sourceRoot(dir, root, "src")] = true
			if nodeSource(file) {
				node[root] = true
			}
		}
	}

	for file := range tree {
		dir, name := path.Dir(file), path.Base(file)
		if dirs[dir] {
			switch name {
			case "go.mod", "go.work", "pyproject.toml", "Pipfile", "setup.py", "setup.cfg",
				"package.json", "tsconfig.json", "pnpm-workspace.yaml", "pom.xml", "build.gradle", "build.gradle.kts":
				p.Manifests = append(p.Manifests, file)
			case "go.sum", "go.work.sum", "uv.lock", "poetry.lock", "Pipfile.lock", "pdm.lock",
				"package-lock.json", "npm-shrinkwrap.json", "yarn.lock", "pnpm-lock.yaml", "bun.lock", "bun.lockb", "gradle.lockfile":
				p.Lockfiles = append(p.Lockfiles, file)
			default:
				if strings.HasPrefix(name, "requirements") && strings.HasSuffix(name, ".txt") {
					p.Manifests = append(p.Manifests, file)
				}
			}
		} else if path.Base(dir) == "vendor" && name == "modules.txt" && dirs[path.Dir(dir)] {
			p.Lockfiles = append(p.Lockfiles, file)
		}
		switch {
		case goPackages[dir] && strings.HasSuffix(name, "_test.go") && !strings.HasPrefix(name, "_"):
			workloads["go:"+dir] = true
		case len(python) > 0 && strings.HasSuffix(name, ".py"):
			if !python[pythonRoot(dir)] {
				continue
			}
			if strings.HasPrefix(name, "test_") || strings.HasSuffix(name, "_test.py") {
				target := file
				for d := dir; d != "."; d = path.Dir(d) {
					if path.Base(d) == "tests" || path.Base(d) == "test" {
						target = d
						break
					}
				}
				workloads["pytest:"+target] = true
			} else if path.Base(dir) == "examples" && !strings.HasPrefix(name, "_") {
				workloads[file] = true
			}
		case len(node) > 0 && strings.HasSuffix(name, ".cjs") &&
			(path.Base(dir) == "examples" || strings.HasSuffix(name, ".test.cjs")) &&
			node[projectRoot(tree, dir, "package.json")]:
			workloads[file] = true
		}
	}
	for root := range roots {
		p.SourceRoots = append(p.SourceRoots, root)
	}
	for workload := range workloads {
		p.Workloads = append(p.Workloads, workload)
	}
	for _, list := range []*[]string{&p.Manifests, &p.Lockfiles, &p.SourceRoots, &p.Workloads} {
		sort.Strings(*list)
		if len(*list) > 64 {
			*list = (*list)[:64]
			p.Truncated = true
		}
	}
}

func projectRoot(tree map[string]bool, dir string, markers ...string) string {
	for ; dir != "."; dir = path.Dir(dir) {
		for _, marker := range markers {
			if tree[path.Join(dir, marker)] {
				return dir
			}
		}
	}
	return "."
}

func sourceRoot(dir, root, src string) string {
	folder := path.Join(root, src)
	if dir == folder || strings.HasPrefix(dir, folder+"/") {
		return folder
	}
	return root
}
