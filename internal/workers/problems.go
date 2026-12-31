package workers

import (
	"slices"
	"strings"
)

// ProblemKind says what is wrong in a Problem: the page writes its sentence, and picks its button, by it.
type ProblemKind string

const (
	ProblemCheckFailed  ProblemKind = "check-failed"   // the check itself didn't run: Error
	ProblemOS           ProblemKind = "os"             // an OS Code Factory doesn't run on: Found
	ProblemCPU          ProblemKind = "cpu"            // a CPU it doesn't run on: Found
	ProblemTool         ProblemKind = "tool"           // a command every worker needs isn't there: Tools, the one
	ProblemNode         ProblemKind = "node"           // node isn't there, is too old or doesn't run: Need, Found, Broken
	ProblemGitHubSignIn ProblemKind = "github-sign-in" // gh isn't signed in
	ProblemGitHubPush   ProblemKind = "github-push"    // gh's sign-in can't push to Repos
	ProblemKeychain     ProblemKind = "keychain"       // macOS's login Keychain is locked, so no account's sign-in can be read
	ProblemSignIn       ProblemKind = "sign-in"        // Account isn't signed in
	ProblemFirstRun     ProblemKind = "first-run"      // Account is signed in, with claude's first-run setup not finished
	ProblemOtherLogin   ProblemKind = "other-login"    // Account is signed in to another login than on the Mac: Login, MacLogin
	ProblemRepoTools    ProblemKind = "repo-tools"     // commands the repo's jobs need aren't there: Repos, Tools
	ProblemRepoGo       ProblemKind = "repo-go"        // go is older than the repos' go.mod files ask for: Repos, Need, Found
	ProblemRepoDocker   ProblemKind = "repo-docker"    // docker isn't there, or its daemon doesn't answer the user: Repos, Tools, Docker
	ProblemEncryption   ProblemKind = "encryption"     // the SSH connection uses outdated encryption: Outdated
	ProblemReads        ProblemKind = "reads"          // what its jobs do can't be read, though it answers: Error
)

// add notes a problem, and its text where the CLI prints it: Missing when it stops jobs, else Warnings.
func (r *Readiness) add(p Problem) {
	r.Problems = append(r.Problems, p)
	if p.Blocks {
		r.Missing = append(r.Missing, p.Text)
	} else {
		r.Warnings = append(r.Warnings, p.Text)
	}
}

// ofAccount says whether p is an account that isn't usable: it holds back only that account's repos.
func (p Problem) ofAccount() bool { return p.Kind == ProblemSignIn || p.Kind == ProblemFirstRun }

// blockingFirst puts the problems that stop jobs before those that don't, each in the order found.
func (r *Readiness) blockingFirst() {
	slices.SortStableFunc(r.Problems, func(a, b Problem) int {
		switch {
		case a.Blocks == b.Blocks:
			return 0
		case a.Blocks:
			return -1
		}
		return 1
	})
}

// differing are the parts of the logins a and b that differ, a's and b's: the email, the organization or both, where
// both say. Both are zero when a and b are the same login, as far as they say. Organizations whose names don't tell
// them apart have their IDs.
func (a Identity) differing(b Identity) (Login, Login) {
	var la, lb Login
	if a.Email != "" && b.Email != "" && !strings.EqualFold(a.Email, b.Email) {
		la.Email, lb.Email = a.Email, b.Email
	}
	byID := a.OrgID != "" && b.OrgID != ""
	named := a.OrgName != "" && b.OrgName != "" && a.OrgName != b.OrgName
	switch {
	case byID && a.OrgID == b.OrgID:
	case named:
		la.Organization, lb.Organization = a.OrgName, b.OrgName
	case byID:
		la.Organization, lb.Organization = a.orgWithID(), b.orgWithID()
	}
	return la, lb
}

func (a Identity) orgWithID() string {
	if a.OrgName == "" {
		return a.OrgID
	}
	return a.OrgName + " (" + a.OrgID + ")"
}

// Differs says whether a and b are different logins: a different email, or a different organization, where both say.
func (a Identity) Differs(b Identity) bool {
	la, _ := a.differing(b)
	return la != Login{}
}
