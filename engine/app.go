package engine

import (
	"os"
	"os/signal"
	"sync"
	"syscall"
)

// App is the runtime/lifecycle of a service: collects initialization steps (registering
// endpoints, events, signals…), runs until SIGINT/SIGTERM is received, then gracefully
// shuts down (unsubscribes, stops domain bus, closes sink/transport) — corresponds to
// RegisterSetup/StartCoreServices/Start/Release in scyna-go, but cleanly separated and
// independent of the control-plane.
type App struct {
	eng      *Engine
	setups   []func() error
	cleanups []func()

	// sig is created in Run() and may be read by Shutdown() from any
	// goroutine. Without sigMu, Run() and Shutdown() race on the
	// pointer/channel — `go test -race` flags it (regression fix).
	sig   chan os.Signal
	sigMu sync.Mutex
}

// NewApp creates an App bound to an engine.
func (e *Engine) NewApp() *App { return &App{eng: e} }

// Engine returns the underlying engine (useful for registering typed endpoints via generic functions).
func (a *App) Engine() *Engine { return a.eng }

// OnStart adds an initialization step (called in order during Start).
func (a *App) OnStart(fn func() error) *App { a.setups = append(a.setups, fn); return a }

// OnStop adds a cleanup step (called in REVERSE order during Stop).
func (a *App) OnStop(fn func()) *App { a.cleanups = append(a.cleanups, fn); return a }

// Endpoint registers a []byte endpoint on Start and automatically unregisters on Stop.
func (a *App) Endpoint(path string, h EndpointHandler, mw ...Middleware) *App {
	return a.OnStart(func() error {
		unsub, err := a.eng.Endpoint(path, h, mw...)
		if err != nil {
			return err
		}
		a.OnStop(unsub)
		return nil
	})
}

// AppEndpoint registers a TYPED endpoint on Start, automatically unregisters on Stop (generic so it's a function).
func AppEndpoint[Req any, Resp any](a *App, path string, fn func(*Context, Req) (Resp, error), mw ...Middleware) {
	a.OnStart(func() error {
		unsub, err := RegisterEndpoint(a.eng, path, fn, mw...)
		if err != nil {
			return err
		}
		a.OnStop(unsub)
		return nil
	})
}

// Start runs all initialization steps and starts the domain bus. Stops immediately on error.
func (a *App) Start() error {
	a.eng.domain.Start()
	for _, s := range a.setups {
		if err := s(); err != nil {
			return err
		}
	}
	return nil
}

// Stop runs cleanups in reverse order and stops the domain bus. Safe to call multiple times.
func (a *App) Stop() {
	for i := len(a.cleanups) - 1; i >= 0; i-- {
		a.cleanups[i]()
	}
	a.cleanups = nil
	a.eng.domain.Stop()

	// Unregister the signal handler so the OS signal isn't delivered to a
	// channel we no longer read from (which would log a "signal received"
	// warning on shutdown).
	a.sigMu.Lock()
	if a.sig != nil {
		signal.Stop(a.sig)
		a.sig = nil
	}
	a.sigMu.Unlock()
}

// Run = Start then blocks until SIGINT/SIGTERM (or Shutdown), finally Stop.
func (a *App) Run() error {
	if err := a.Start(); err != nil {
		return err
	}

	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)

	a.sigMu.Lock()
	a.sig = ch
	a.sigMu.Unlock()

	<-ch
	a.Stop()
	return nil
}

// Shutdown programmatically stops Run (for tests or code-driven shutdown).
// Safe to call before Run() (no-op) and from any goroutine.
func (a *App) Shutdown() {
	a.sigMu.Lock()
	ch := a.sig
	a.sigMu.Unlock()
	if ch != nil {
		select {
		case ch <- syscall.SIGTERM:
		default:
			// channel already has a pending signal; nothing to do.
		}
	}
}
