package capture

import (
	"bytes"
	"fmt"
	"path"
	"regexp"
	"strings"
)

var pythonWord = regexp.MustCompile(`[\pL\pN_.]+`)

var pythonDecl = regexp.MustCompile(`^(?:async\s+)?(def|class)\s+([\pL_][\pL\pN_]*)`)

type pythonScope struct {
	class, current string
	indent         int
}

// binding associates a line with a top-level declaration or a direct method
// of its class. Nested helpers stay attributed to their enclosing function.
func (s *pythonScope) binding(line []byte) string {
	body := bytes.TrimSpace(line)
	if len(body) == 0 || body[0] == '#' {
		return s.current
	}
	indent := len(line) - len(bytes.TrimLeft(line, " \t"))
	if indent == 0 {
		*s = pythonScope{}
		if m := pythonDecl.FindSubmatch(body); m != nil {
			s.current = string(m[2])
			if string(m[1]) == "class" {
				s.class = s.current
			}
		}
	} else if s.class != "" {
		if s.indent == 0 {
			s.indent = indent
		}
		if indent == s.indent {
			s.current = s.class
			if m := pythonDecl.FindSubmatch(body); m != nil && string(m[1]) == "def" {
				s.current += "." + string(m[2])
			}
		}
	}
	return s.current
}

func pythonModule(file, spec string) string {
	if !strings.HasPrefix(spec, ".") {
		return spec
	}
	dir := path.Dir(file)
	for strings.HasPrefix(spec, "..") {
		dir = path.Dir(dir)
		spec = spec[1:]
	}
	return strings.ReplaceAll(path.Join(dir, strings.TrimPrefix(spec, ".")), "/", ".")
}

// pythonReferences tracks imported aliases in source order. Dynamic dispatch
// and assignments in nested scopes still require inspecting the actual code.
func pythonReferences(decl, name string, data []byte) (func(string, []byte) lineMatcher, error) {
	base, method, qualified := strings.Cut(name, ".")
	var scope pythonScope
	found := false
	for line := range bytes.Lines(data) {
		if scope.binding(line) == name {
			found = true
			break
		}
	}
	if !found {
		return nil, fmt.Errorf("no matching Python declaration; try symbol")
	}
	suffix := ""
	if qualified {
		suffix = "." + method
	}
	module := strings.TrimSuffix(strings.ReplaceAll(strings.TrimSuffix(decl, ".py"), "/", "."), ".__init__")
	return func(file string, data []byte) lineMatcher {
		if !strings.HasSuffix(file, ".py") || !bytes.Contains(data, []byte(base)) {
			return nil
		}
		names := map[string]bool{}
		if file == decl {
			names[name] = true
		}
		return func(_ int, line []byte) bool {
			text, _, _ := strings.Cut(string(line), "#")
			fields := strings.Fields(text)
			if len(fields) == 0 {
				return false
			}
			if len(fields) >= 2 && (fields[0] == "from" || fields[0] == "import") {
				if len(names) >= 64 {
					return false
				}
				mod := pythonModule(file, fields[1])
				alias := ""
				if len(fields) >= 4 && fields[len(fields)-2] == "as" {
					alias = fields[len(fields)-1]
					fields = fields[:len(fields)-2]
				}
				if len(fields) == 4 && fields[0] == "from" && fields[2] == "import" {
					if alias == "" {
						alias = fields[3]
					}
					if mod == module && fields[3] == base {
						names[alias+suffix] = true
					}
					if mod+"."+fields[3] == module {
						names[alias+"."+name] = true
					}
				} else if len(fields) == 2 && fields[0] == "import" && mod == module {
					if alias == "" {
						alias = mod
					}
					names[alias+"."+name] = true
				}
				return false
			}
			if lhs, rhs, ok := strings.Cut(text, "="); ok && !strings.HasPrefix(rhs, "=") {
				lhs = strings.TrimSpace(lhs)
				instance := false
				for key := range names {
					if strings.HasPrefix(key, lhs+".") || key == lhs {
						delete(names, key)
					}
					if qualified && strings.HasSuffix(key, suffix) && strings.HasPrefix(strings.TrimSpace(rhs), strings.TrimSuffix(key, suffix)+"(") && len(names) < 64 {
						instance = true
					}
				}
				if instance {
					names[lhs+suffix] = true
				}
				text = rhs
			}
			for _, word := range pythonWord.FindAllString(text, -1) {
				if names[word] {
					return true
				}
			}
			return false
		}
	}, nil
}
