package server

import (
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/Cloud-Code-Factory/code-factory/internal/jobs"
)

// maxImage is the largest image a Claude window takes.
const maxImage = 10 << 20

// imageExts are the images Claude Code attaches, by what their bytes say they are, with the extension each is saved with.
var imageExts = map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp"}

// addImage saves an image pasted into a Claude window code-factory opened, on the window's machine: POST /api/image
// with ?job=<id> or ?terminal=<id>, the image as the body. It answers {"path": ...}, which the page pastes into the
// session. What the image is comes from its bytes, never from the request, which names no file or folder either.
// 413 for one too large, 415 for anything else than a PNG, JPEG, GIF or WebP, 404 for no such job or terminal, 409
// for a shell or a job that isn't running, 502 when it can't be saved.
func (s *Server) addImage(w http.ResponseWriter, r *http.Request) {
	if !s.needJobs(w) {
		return
	}
	image, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxImage))
	var large *http.MaxBytesError
	if errors.As(err, &large) {
		httpError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("it's larger than %d MB", maxImage>>20))
		return
	}
	if err != nil {
		httpError(w, http.StatusBadRequest, "the image didn't arrive whole")
		return
	}
	ext, ok := imageExts[http.DetectContentType(image)]
	if !ok {
		httpError(w, http.StatusUnsupportedMediaType, "it isn't a PNG, JPEG, GIF or WebP image")
		return
	}
	q := r.URL.Query()
	var path string
	if id := q.Get("terminal"); id != "" {
		path, err = s.Jobs.AddTerminalImage(r.Context(), id, ext, image)
	} else {
		path, err = s.Jobs.AddJobImage(r.Context(), q.Get("job"), ext, image)
	}
	var noJob jobs.NotFound
	var noTerminal jobs.NoTerminal
	var refused jobs.Refused
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, map[string]string{"path": path})
	case errors.As(err, &noJob), errors.As(err, &noTerminal):
		httpError(w, http.StatusNotFound, err.Error())
	case errors.As(err, &refused):
		httpError(w, http.StatusConflict, refused.Msg)
	default:
		httpError(w, http.StatusBadGateway, err.Error())
	}
}
