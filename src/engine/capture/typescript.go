package capture

import (
	"bytes"
	"fmt"
	"path"
	"regexp"
	"strings"
)

var tsImport = regexp.MustCompile(`(?m)^[ \t]*import\s*\{([^{}]+)\}\s*from\s*['"](\.[^'"\n]+)['"]`)
var tsToken = regexp.MustCompile("(?s)/\\*.*?\\*/|//[^\\n]*|" + `"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|` + "`(?:\\\\.|[^`\\\\])*`" + `|[\pL_$][\pL\pN_$]*`)

func tsReferences(decl, name string, data []byte) (func(string, []byte) lineMatcher, error) {
	declaration := regexp.MustCompile(`(?m)^[ \t]*(?:export\s+)?(?:async\s+)?(?:function|const|let)\s+` + regexp.QuoteMeta(name) + `(?:[^\pL\pN_$]|$)`)
	if !declaration.Match(data) {
		return nil, fmt.Errorf("no named TypeScript function or binding; try symbol")
	}
	stem := strings.TrimSuffix(decl, path.Ext(decl))
	return func(file string, data []byte) lineMatcher {
		if !strings.HasSuffix(file, ".ts") && !strings.HasSuffix(file, ".tsx") || !bytes.Contains(data, []byte(name)) {
			return nil
		}
		names := map[string]bool{}
		if file == decl {
			names[name] = true
		}
		for _, match := range tsImport.FindAllSubmatch(data, -1) {
			target := path.Join(path.Dir(file), string(match[2]))
			if target != decl && target != stem && target+"/index" != stem && target != stem+".js" {
				continue
			}
			for part := range strings.SplitSeq(string(match[1]), ",") {
				fields := strings.Fields(part)
				if len(fields) == 1 && fields[0] == name {
					names[name] = true
				}
				if len(fields) == 3 && fields[0] == name && fields[1] == "as" {
					names[fields[2]] = true
				}
			}
		}
		if len(names) == 0 {
			return nil
		}
		lines := map[int]bool{}
		row := 0
		for len(data) > 0 {
			loc := tsToken.FindIndex(data)
			if loc == nil {
				break
			}
			row += bytes.Count(data[:loc[0]], []byte{'\n'})
			word := data[loc[0]:loc[1]]
			if names[string(word)] {
				lines[row] = true
			}
			row += bytes.Count(word, []byte{'\n'})
			data = data[loc[1]:]
		}
		return func(i int, _ []byte) bool { return lines[i] }
	}, nil
}
