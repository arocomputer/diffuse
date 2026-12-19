package github

import "time"

// Pull is the GitHub PR metadata used for automatic review eligibility.
type Pull struct {
	UpdatedAt  time.Time `json:"updated_at"`
	Number     int
	State      string
	Draft      bool
	Title      string
	Head, Base struct {
		SHA, Ref string
		Repo     struct{ ID int64 }
	}
}

// Eligible excludes forks, deleted branches and incomplete API results.
func (p Pull) Eligible(repo int64) bool {
	return repo > 0 && p.Number > 0 && p.State == "open" && !p.Draft && p.Head.Repo.ID == repo && p.Base.Repo.ID == repo &&
		commitSHA.MatchString(p.Head.SHA) && commitSHA.MatchString(p.Base.SHA)
}
