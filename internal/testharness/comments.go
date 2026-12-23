package testharness

import (
	"encoding/json"
	"time"
)

// CommentAs posts a comment on one of repo's issues in the fake gh now, as an author with this author_association
// (OWNER, MEMBER, COLLABORATOR, CONTRIBUTOR, NONE) would.
func (s *Server) CommentAs(repo string, number int, association, body string) {
	s.t.Helper()
	s.CommentAt(repo, number, association, body, time.Now())
}

// CommentAt is CommentAs with the time GitHub gives the comment, by its own clock.
func (s *Server) CommentAt(repo string, number int, association, body string, at time.Time) {
	s.t.Helper()
	s.editWorld("issues", func(raw json.RawMessage) any {
		var issues map[string][]map[string]any
		if err := json.Unmarshal(raw, &issues); err != nil {
			s.t.Fatal(err)
		}
		id := 5000
		for _, is := range issues[repo] {
			comments, _ := is["comments"].([]any)
			id += len(comments)
		}
		for _, is := range issues[repo] {
			if is["number"] == float64(number) {
				comments, _ := is["comments"].([]any)
				is["comments"] = append(comments, map[string]any{"id": id, "body": body, "association": association, "createdAt": at})
				return issues
			}
		}
		s.t.Fatalf("no issue #%d in %s", number, repo)
		return nil
	})
}
