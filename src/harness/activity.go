package harness

import "github.com/arocomputer/diffuse/src/harness/tools"

// Activity carries a public assistant update or a completed inspection. Paths
// and text are untrusted. Inspection updates omit arguments and source bodies.
type Activity struct {
	Message    string
	Tool, Path string
	Start, End int
	Files      int
	Verifying  bool
}

// WithActivity returns a client that reports activity in dispatch order.
func (c Client) WithActivity(show func(Activity)) *Client {
	c.show = show
	return &c
}

func inspection(name string, result tools.Result) Activity {
	a := Activity{Tool: name}
	switch name {
	case "read":
		if len(result.Spans) != 0 {
			r := result.Spans[0]
			a.Path, a.Start, a.End = r.Path, r.Start, r.End
		}
	case "diff":
		files := make(map[string]bool)
		for _, span := range result.Spans {
			files[span.Path] = true
		}
		a.Files = len(files)
		if a.Files == 1 {
			a.Path = result.Spans[0].Path
		}
	case "search":
		a.Files = result.MatchedFiles
	}
	return a
}
