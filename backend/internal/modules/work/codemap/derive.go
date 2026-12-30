// Package codemap finds the modules of a code repository (CF-292): from the
// list of its files, without reading or running the code. The result is a
// proposal; people correct it in the project's module map.
package codemap

import (
	"path"
	"slices"
	"sort"
	"strings"
)

// MaxModules is the most modules one extraction proposes.
const MaxModules = 200

// Module is one module found in a repository. Key is the folder it was found
// under; an extraction matches the modules of an earlier one by it.
type Module struct {
	Key    string
	Name   string
	Paths  []string
	Owners []string
	Files  int
}

// containers are folder names whose sub-folders are usually modules of their own.
var containers = map[string]bool{
	"modules": true, "features": true, "packages": true, "apps": true, "services": true,
	"plugins": true, "domains": true, "components": true, "libs": true, "cmd": true,
}

// ignored are folders that are never a module.
var ignored = map[string]bool{
	"node_modules": true, "vendor": true, "dist": true, "build": true, "out": true, "target": true,
	"coverage": true, "tmp": true, "__pycache__": true, "test": true, "tests": true, "__tests__": true,
	"docs": true, "doc": true, "examples": true, "fixtures": true, "testdata": true, "generated": true,
}

func skipped(dir string) bool {
	for _, part := range strings.Split(dir, "/") {
		if part == "" || strings.HasPrefix(part, ".") || ignored[part] {
			return true
		}
	}
	return false
}

// Derive proposes the modules of a repository from the paths of its files.
// A folder right under a container folder (modules/, features/, packages/,
// apps/ ...) is a module; a repository without such folders gets one module
// per top-level folder. Owners come from CODEOWNERS (codeowners may be empty).
func Derive(files []string, codeowners string) []Module {
	count := map[string]int{}
	for _, f := range files {
		f = strings.Trim(f, "/")
		dir := path.Dir(f)
		if dir == "." || skipped(dir) {
			continue
		}
		parts := strings.Split(dir, "/")
		for i := 1; i < len(parts); i++ {
			if containers[parts[i-1]] {
				count[strings.Join(parts[:i+1], "/")]++
			}
		}
	}
	// A module inside another module (packages/a/modules/b) belongs to the outer one.
	keys := make([]string, 0, len(count))
	for k := range count {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var found []string
	for _, k := range keys {
		if len(found) > 0 && strings.HasPrefix(k, found[len(found)-1]+"/") {
			continue
		}
		found = append(found, k)
	}
	if len(found) == 0 {
		top := map[string]int{}
		for _, f := range files {
			f = strings.Trim(f, "/")
			dir := path.Dir(f)
			if dir == "." || skipped(dir) {
				continue
			}
			top[strings.Split(dir, "/")[0]]++
		}
		for k, n := range top {
			found = append(found, k)
			count[k] = n
		}
		sort.Strings(found)
	}

	rules := parseCodeowners(codeowners)
	names := map[string]int{}
	for _, k := range found {
		names[strings.ToLower(path.Base(k))]++
	}
	out := make([]Module, 0, len(found))
	for _, k := range found {
		name := path.Base(k)
		if names[strings.ToLower(name)] > 1 {
			// Two modules called "auth": name them by their top folder as well
			// (backend/auth, frontend/auth), or by the whole folder.
			name = k
			if parts := strings.Split(k, "/"); len(parts) > 2 {
				name = parts[0] + "/" + path.Base(k)
			}
		}
		out = append(out, Module{Key: k, Name: name, Paths: []string{k + "/"}, Owners: ownersOf(rules, k), Files: count[k]})
	}
	// The largest modules first when there are too many.
	if len(out) > MaxModules {
		sort.SliceStable(out, func(i, j int) bool { return out[i].Files > out[j].Files })
		out = out[:MaxModules]
		sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	}
	return out
}

type rule struct {
	pattern string
	owners  []string
}

// parseCodeowners reads the lines of a CODEOWNERS file ("pattern @owner ...").
func parseCodeowners(text string) []rule {
	var out []rule
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		owners := []string{}
		for _, f := range fields[1:] {
			if strings.HasPrefix(f, "#") {
				break
			}
			owners = append(owners, f)
		}
		out = append(out, rule{pattern: fields[0], owners: owners})
	}
	return out
}

// ownersOf applies the last rule that covers the folder, as GitHub does. Only
// folder rules ("/dir/", "dir/", "*") are understood; file globs are skipped.
func ownersOf(rules []rule, dir string) []string {
	var owners []string
	for _, r := range rules {
		p := r.pattern
		switch {
		case p == "*" || p == "/*" || p == "/**":
			owners = r.owners
		case strings.ContainsAny(p, "*?["):
			continue
		default:
			p = strings.Trim(p, "/")
			if dir == p || strings.HasPrefix(dir+"/", p+"/") {
				owners = r.owners
			}
		}
	}
	if len(owners) > 20 {
		owners = owners[:20]
	}
	return slices.Clone(owners)
}
