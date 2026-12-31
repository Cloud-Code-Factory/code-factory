package testharness

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// IssueStatus is the status one of repo's issues has in the fake gh now, such as In progress.
func (s *Server) IssueStatus(repo string, number int) string {
	s.t.Helper()
	b, err := os.ReadFile(filepath.Join(s.ghDir, "issues.json"))
	if err != nil {
		s.t.Fatal(err)
	}
	var w struct {
		Issues map[string][]Issue `json:"issues"`
	}
	if err := json.Unmarshal(b, &w); err != nil {
		s.t.Fatal(err)
	}
	for _, is := range w.Issues[repo] {
		switch {
		case is.Number != number:
		case is.Status != "":
			return is.Status
		case is.State == "CLOSED":
			return "Done"
		}
	}
	return "Backlog"
}

// SetIssueStatus moves one of repo's issues to another status in the fake gh, as someone does on GitHub.
func (s *Server) SetIssueStatus(repo string, number int, status string) {
	s.t.Helper()
	s.editWorld("issues", func(raw json.RawMessage) any {
		var issues map[string][]map[string]any
		if err := json.Unmarshal(raw, &issues); err != nil {
			s.t.Fatal(err)
		}
		for _, is := range issues[repo] {
			if is["number"] == float64(number) {
				is["status"] = status
			}
		}
		return issues
	})
}

// FailStatuses makes every query about repo's issue statuses fail with msg, as on a GitHub without them.
func (s *Server) FailStatuses(repo, msg string) {
	s.t.Helper()
	s.editWorld("statusFailures", func(json.RawMessage) any { return map[string]string{repo: msg} })
}
