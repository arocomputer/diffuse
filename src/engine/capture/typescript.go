package capture

import (
	"bytes"
	"fmt"
	"path"
	"regexp"
	"strings"
)

var tsImport = regexp.MustCompile(`(?m)^[ \t]*(?:import|export)\s*(?:type\s+)?(\{[^{}]+\}|[\w$]+|\*)\s*from\s*['"](\.[^'"\n]+)['"]`)
var tsToken = regexp.MustCompile("(?s)/\\*.*?\\*/|//[^\\n]*|" + `"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|` + "`(?:\\\\.|[^`\\\\])*`" + `|[(){}]|[\pL_$][\pL\pN_$]*`)

func scriptStem(file string) string {
	switch ext := path.Ext(file); ext {
	case ".ts", ".js", ".tsx", ".jsx", ".cjs", ".mjs", ".mts", ".cts":
		return strings.TrimSuffix(file, ext)
	}
	return file
}

// importedNames maps the target's exported names to local aliases.
func importedNames(bindings string, exports map[string]bool, names map[string]bool) {
	if bindings == "*" {
		for name := range exports {
			if name != "default" {
				names[name] = true
			}
		}
		return
	}
	if !strings.HasPrefix(bindings, "{") {
		if exports["default"] {
			names[bindings] = true
		}
		return
	}
	for part := range strings.SplitSeq(strings.Trim(bindings, "{}"), ",") {
		fields := strings.Fields(part)
		if len(fields) > 1 && fields[0] == "type" {
			fields = fields[1:]
		}
		if len(fields) == 0 || !exports[fields[0]] {
			continue
		}
		if len(fields) == 1 {
			names[fields[0]] = true
		}
		if len(fields) == 3 && fields[1] == "as" {
			names[fields[2]] = true
		}
	}
}

// tsReferences follows relative imports and one re-export through a barrel.
func tsReferences(files map[string]File, decl, name string, data []byte) (func(string, []byte) lineMatcher, error) {
	declaration := regexp.MustCompile(`(?m)^[ \t]*(?:export\s+)?(default\s+)?(?:async\s+)?(?:function|const|let|class|interface|type)\s+` + regexp.QuoteMeta(name) + `(?:[^\pL\pN_$]|$)`)
	match := declaration.FindSubmatch(data)
	if match == nil {
		return nil, fmt.Errorf("no named script binding; try symbol")
	}
	stem := scriptStem(decl)
	exports := map[string]bool{name: true}
	if len(match[1]) > 0 || regexp.MustCompile(`(?m)^\s*export\s+default\s+`+regexp.QuoteMeta(name)+`\s*;?\s*$`).Match(data) {
		exports["default"] = true
	}
	targetOf := func(file, spec string) string { return scriptStem(path.Join(path.Dir(file), spec)) }
	direct := func(target string) bool { return target == stem || target+"/index" == stem }
	barrels := map[string]map[string]bool{}
	lookup := func(target string) map[string]bool {
		if direct(target) {
			return exports
		}
		if names, ok := barrels[target]; ok {
			return names
		}
		names := map[string]bool{}
		if len(barrels) < 2000 {
			barrels[target] = names
		}
		for _, suffix := range []string{".ts", ".js", ".tsx", ".jsx", ".mjs", ".mts", "/index.ts", "/index.js", "/index.tsx", "/index.jsx"} {
			file := target + suffix
			f, ok := files[file]
			if !ok || len(f.Content) > 256<<10 || !textSource(f.Content) {
				continue
			}
			for _, re := range tsImport.FindAllSubmatch(f.Content, -1) {
				if bytes.HasPrefix(bytes.TrimSpace(re[0]), []byte("export")) && direct(targetOf(file, string(re[2]))) {
					importedNames(string(re[1]), exports, names)
				}
			}
			break
		}
		return names
	}
	return func(file string, data []byte) lineMatcher {
		if scriptStem(file) == file {
			return nil
		}
		names := map[string]bool{}
		if file == decl {
			names[name] = true
		}
		for _, m := range tsImport.FindAllSubmatch(data, -1) {
			importedNames(string(m[1]), lookup(targetOf(file, string(m[2]))), names)
		}
		if len(names) == 0 {
			return nil
		}
		lines := map[int]bool{}
		row, depth := 0, 0
		function, params := false, false
		hidden := map[string]int{}
		for len(data) > 0 {
			loc := tsToken.FindIndex(data)
			if loc == nil {
				break
			}
			row += bytes.Count(data[:loc[0]], []byte{'\n'})
			word := string(data[loc[0]:loc[1]])
			switch word {
			case "function":
				function = true
			case "(":
				if function {
					params = true
					function = false
				}
			case ")":
				params = false
			case "{":
				depth++
			case "}":
				for id, level := range hidden {
					if level == depth {
						delete(hidden, id)
					}
				}
				depth--
			default:
				if names[word] {
					if params {
						hidden[word] = depth + 1
					}
					if _, shadowed := hidden[word]; !shadowed {
						lines[row] = true
					}
				}
			}
			row += strings.Count(word, "\n")
			data = data[loc[1]:]
		}
		return func(i int, _ []byte) bool { return lines[i] }
	}, nil
}
