package tracker

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/github"
)

const (
	// fileLimit is how long GitHub may take to answer with a file.
	fileLimit = 20 * time.Second
	// fileKept is how long Files keeps what GitHub answered, and fileRetry how soon it asks again after no answer.
	fileKept  = 30 * time.Minute
	fileRetry = 5 * time.Minute
)

// ReadFile is what the file at path in repo's default branch on GitHub says. One that isn't there, or isn't a file, is an
// error.
func ReadFile(ctx context.Context, repo, path string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, fileLimit)
	defer cancel()
	out, err := github.Gh(ctx, "api", "repos/"+repo+"/contents/"+path)
	if err != nil {
		return nil, err
	}
	var f struct {
		Type    string `json:"type"`
		Content []byte `json:"content"`
	}
	if err := json.Unmarshal(out, &f); err != nil || f.Type != "file" { // a folder's answer is a list
		return nil, fmt.Errorf("%s in %s isn't a file", path, repo)
	}
	return f.Content, nil
}

// Files keeps files read from repos' default branches on GitHub, so that asking for one often doesn't reach GitHub each
// time. The zero Files is empty and ready.
type Files struct {
	mu   sync.Mutex
	kept map[[2]string]*keptFile // by repo name and path
	// Read reads a file from GitHub; nil is the package's ReadFile. Tests set it, and Now (nil is time.Now).
	Read func(ctx context.Context, repo, path string) ([]byte, error)
	Now  func() time.Time
}

type keptFile struct {
	first   chan struct{} // closed once the first read ended
	reading bool
	content []byte
	due     time.Time // when it is read again
}

// Get is the file at path in repo's default branch, as last read: nil when it isn't there or was never read. Only the
// first call for a file waits for GitHub. A later one that finds it old starts another read and returns what is kept,
// which a read that got no answer leaves as it was.
func (f *Files) Get(repo, path string) []byte {
	f.mu.Lock()
	key := [2]string{repo, path}
	k, ok := f.kept[key]
	if !ok {
		k = &keptFile{first: make(chan struct{})}
		if f.kept == nil {
			f.kept = map[[2]string]*keptFile{}
		}
		f.kept[key] = k
	}
	if !k.reading && !f.now().Before(k.due) {
		k.reading = true
		go f.read(k, repo, path, !ok)
	}
	f.mu.Unlock()
	<-k.first
	f.mu.Lock()
	defer f.mu.Unlock()
	return k.content
}

func (f *Files) read(k *keptFile, repo, path string, first bool) {
	read := f.Read
	if read == nil {
		read = ReadFile
	}
	content, err := read(context.Background(), repo, path)
	f.mu.Lock()
	defer f.mu.Unlock()
	k.reading, k.due = false, f.now().Add(fileKept)
	if err == nil || strings.Contains(err.Error(), "HTTP 404") {
		k.content = content
	} else {
		k.due = f.now().Add(fileRetry)
	}
	if first {
		close(k.first)
	}
}

func (f *Files) now() time.Time {
	if f.Now != nil {
		return f.Now()
	}
	return time.Now()
}
