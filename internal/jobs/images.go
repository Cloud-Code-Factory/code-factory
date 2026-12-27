package jobs

import (
	"context"

	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/window"
)

// AddJobImage saves an image for running job id's session on its machine (machine.SaveImage), and returns its path
// there. NotFound for no such job, Refused for one with no session to paste it into.
func (m *Manager) AddJobImage(ctx context.Context, id, ext string, image []byte) (string, error) {
	j, ok := m.Store.Job(id)
	if !ok {
		return "", NotFound{id}
	}
	if !Running(j) {
		return "", Refused{"that job isn't running"}
	}
	return m.machineFor(j.Worker).SaveImage(ctx, j.ID, ext, image, m.imageOwners())
}

// AddTerminalImage is AddJobImage for blank terminal id; a shell takes no images (Refused).
func (m *Manager) AddTerminalImage(ctx context.Context, id, ext string, image []byte) (string, error) {
	t, ok := m.Store.Terminal(id)
	if !ok || !window.OfTerminal(t).Open() {
		return "", NoTerminal{id}
	}
	if t.Kind != state.TermClaude {
		return "", Refused{"a shell takes no images: only a Claude terminal does"}
	}
	return m.machineFor(t.Worker).SaveImage(ctx, t.ID, ext, image, m.imageOwners())
}

// imageOwners are the jobs and blank terminals whose windows may be open, on any machine: their images stay.
func (m *Manager) imageOwners() []string {
	var ids []string
	for _, j := range m.Store.Jobs() {
		if Running(j) {
			ids = append(ids, j.ID)
		}
	}
	for _, t := range m.Store.Terminals() {
		ids = append(ids, t.ID)
	}
	return ids
}
