// Package discovery (3rd): service registration and discovery abstraction (inspired by
// go-zero's core/discov, which is etcd-backed). The lib only defines the Registry interface
// + an IN-PROCESS impl ready to use; etcd/consul backends are ADAPTERS implementing Registry
// (decoupled dependency, to be added later). Pure stdlib, NO engine dependency.
//
// Note: in the scyna model, load-balancing + routing are already handled by NATS queue-groups;
// this package is only needed when you want to manage instance lists/metadata (e.g. for a gateway or ops tooling).
package discovery

import (
	"context"
	"sync"
)

// Instance represents a running service instance.
type Instance struct {
	ID      string
	Address string
	Meta    map[string]string
}

// Registry registers, discovers, and watches changes to the instance list for a service name.
type Registry interface {
	Register(ctx context.Context, service string, inst Instance) error
	Deregister(ctx context.Context, service, id string) error
	Instances(ctx context.Context, service string) ([]Instance, error)
	// Watch returns a channel that receives a new snapshot whenever the list changes, plus an unsubscribe function.
	Watch(ctx context.Context, service string) (<-chan []Instance, func(), error)
}

// InProcess is an in-process Registry (default/dev/test). Thread-safe with watcher support.
type InProcess struct {
	mu       sync.Mutex
	services map[string]map[string]Instance // service -> id -> instance
	watchers map[string][]chan []Instance    // service -> watcher channels
}

// NewInProcess creates an in-process registry.
func NewInProcess() *InProcess {
	return &InProcess{
		services: make(map[string]map[string]Instance),
		watchers: make(map[string][]chan []Instance),
	}
}

var _ Registry = (*InProcess)(nil)

func (r *InProcess) Register(_ context.Context, service string, inst Instance) error {
	r.mu.Lock()
	m := r.services[service]
	if m == nil {
		m = make(map[string]Instance)
		r.services[service] = m
	}
	m[inst.ID] = inst
	snap := snapshot(m)
	r.mu.Unlock()
	r.notify(service, snap)
	return nil
}

func (r *InProcess) Deregister(_ context.Context, service, id string) error {
	r.mu.Lock()
	var snap []Instance
	if m := r.services[service]; m != nil {
		delete(m, id)
		snap = snapshot(m)
	}
	r.mu.Unlock()
	r.notify(service, snap)
	return nil
}

func (r *InProcess) Instances(_ context.Context, service string) ([]Instance, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return snapshot(r.services[service]), nil
}

func (r *InProcess) Watch(ctx context.Context, service string) (<-chan []Instance, func(), error) {
	ch := make(chan []Instance, 1)
	r.mu.Lock()
	r.watchers[service] = append(r.watchers[service], ch)
	ch <- snapshot(r.services[service]) // deliver current snapshot immediately
	r.mu.Unlock()

	cancel := func() {
		r.mu.Lock()
		ws := r.watchers[service]
		for i, c := range ws {
			if c == ch {
				r.watchers[service] = append(ws[:i], ws[i+1:]...)
				close(ch)
				break
			}
		}
		r.mu.Unlock()
	}
	// Auto-cancel via ctx if the caller does not call cancel.
	if ctx != nil {
		go func() {
			<-ctx.Done()
			cancel()
		}()
	}
	return ch, cancel, nil
}

func (r *InProcess) notify(service string, snap []Instance) {
	r.mu.Lock()
	ws := append([]chan []Instance(nil), r.watchers[service]...)
	r.mu.Unlock()
	for _, ch := range ws {
		select {
		case ch <- snap:
		default: // slow watcher -> skip this snapshot (will receive next update)
		}
	}
}

func snapshot(m map[string]Instance) []Instance {
	if len(m) == 0 {
		return nil
	}
	out := make([]Instance, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	return out
}
