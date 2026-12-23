package jobs

import (
	"context"

	"github.com/Cloud-Code-Factory/code-factory/internal/state"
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
	return m.machineFor(j.Worker).SaveImage(ctx, j.ID, ext, image)
}

// AddTerminalImage is AddJobImage for blank terminal id; a shell takes no images (Refused).
func (m *Manager) AddTerminalImage(ctx context.Context, id, ext string, image []byte) (string, error) {
	t, ok := m.Store.Terminal(id)
	if !ok || t.KillOnReach != "" {
		return "", NoTerminal{id}
	}
	if t.Kind != state.TermClaude {
		return "", Refused{"a shell takes no images: only a Claude terminal does"}
	}
	return m.machineFor(t.Worker).SaveImage(ctx, t.ID, ext, image)
}
