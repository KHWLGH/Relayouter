package backend

import (
	"context"
	"log"
	"sync"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/relayouter/internal/clientprefs"
)

var (
	DshMaintenance         = &Maintenance{kind: "dsh", run: agent.KeepDshWired}
	OpenMausBotMaintenance = &Maintenance{kind: "openmausbot", run: agent.KeepOpenMausBotListed}
	ScienceMaintenance     = &Maintenance{kind: agent.ScienceID, run: agent.KeepClaudeScience}
)

// Maintenance runs inside gateway.WhileServing. Each Magpie keeper does
// an immediate first pass, so wait for consent before even calling it.
type Maintenance struct {
	kind string
	run  func(context.Context)

	serving sync.Mutex
	mu      sync.Mutex
	changed chan struct{}
	cancel  context.CancelFunc
	done    chan struct{}
}

// Preference returns an edit bound to the active profile and original
// setting. The UI can hold it while a confirmation dialog is open.
func (m *Maintenance) Preference() (bool, func(bool) error, error) {
	p, err := clientprefs.ReadMaintenance(m.kind)
	if err != nil {
		return false, nil, err
	}
	return p.Enabled, func(enabled bool) error {
		m.mu.Lock()
		defer m.mu.Unlock()
		if err := p.Set(enabled); err != nil {
			return err
		}
		if enabled == p.Enabled {
			return nil
		}
		if m.cancel != nil {
			m.cancel()
			<-m.done // finish any write in progress before reporting success
		}
		if m.changed != nil {
			close(m.changed)
			m.changed = nil
		}
		return nil
	}, nil
}

func (m *Maintenance) serve(ctx context.Context) {
	// Magpie bounds the wait for shutdown. Never overlap two keepers,
	// even if a gateway restarts during a slow final pass.
	m.serving.Lock()
	defer m.serving.Unlock()
	for ctx.Err() == nil {
		m.mu.Lock()
		if m.changed == nil {
			m.changed = make(chan struct{})
		}
		changed := m.changed
		p, err := clientprefs.ReadMaintenance(m.kind)
		if err != nil {
			log.Printf("无法读取 %s 的自动维护设置：%v", m.kind, err)
		}
		if err == nil && p.Enabled {
			child, cancel := context.WithCancel(ctx)
			done := make(chan struct{})
			m.cancel, m.done = cancel, done
			m.mu.Unlock()
			func() {
				defer func() {
					close(done)
					m.mu.Lock()
					m.cancel, m.done = nil, nil
					m.mu.Unlock()
				}()
				defer cancel()
				if child.Err() == nil {
					m.run(child)
				}
			}()
		} else {
			m.mu.Unlock()
		}
		select {
		case <-ctx.Done():
			return
		case <-changed:
		}
	}
}
