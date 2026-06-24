package engine_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/scyna/impl/core"
	"github.com/scyna/impl/engine"
)

// ---- Fakes in-memory (CHỈ trong test, không nằm trong code chính) ----

type memTransport struct {
	mu   sync.Mutex
	rr   map[string]core.Handler
	subs map[string][]core.EventHandler
}

func newMemTransport() *memTransport {
	return &memTransport{rr: map[string]core.Handler{}, subs: map[string][]core.EventHandler{}}
}

var (
	_ core.Transport = (*memTransport)(nil)
	_ core.Bus       = (*memTransport)(nil)
)

func (m *memTransport) QueueSubscribe(subject, group string, h core.Handler) (func(), error) {
	m.mu.Lock()
	m.rr[subject] = h
	m.mu.Unlock()
	return func() { m.mu.Lock(); delete(m.rr, subject); m.mu.Unlock() }, nil
}

func (m *memTransport) Request(subject string, data []byte) ([]byte, error) {
	return m.RequestWithContext(context.Background(), subject, data)
}

func (m *memTransport) RequestWithContext(_ context.Context, subject string, data []byte) ([]byte, error) {
	m.mu.Lock()
	h, ok := m.rr[subject]
	m.mu.Unlock()
	if !ok {
		return nil, core.ErrNoResponder
	}
	return h(data)
}

func (m *memTransport) Close() error { return nil }

func (m *memTransport) Publish(subject string, data []byte) error {
	m.mu.Lock()
	hs := append([]core.EventHandler(nil), m.subs[subject]...)
	m.mu.Unlock()
	for _, h := range hs {
		h(data)
	}
	return nil
}

func (m *memTransport) Subscribe(subject, _ string, h core.EventHandler) (func(), error) {
	m.mu.Lock()
	m.subs[subject] = append(m.subs[subject], h)
	m.mu.Unlock()
	return func() {}, nil
}

type memScheduler struct {
	mu   sync.Mutex
	reqs []engine.TaskRequest
}

func (s *memScheduler) Schedule(r engine.TaskRequest) error {
	s.mu.Lock()
	s.reqs = append(s.reqs, r)
	s.mu.Unlock()
	return nil
}

type memStore struct {
	mu sync.Mutex
	m  map[string]string
}

func (s *memStore) key(module, key string) string { return module + "|" + key }

func (s *memStore) Read(module, key string) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.m[s.key(module, key)]
	return v, ok, nil
}

func (s *memStore) Write(module, key, value string) error {
	s.mu.Lock()
	s.m[s.key(module, key)] = value
	s.mu.Unlock()
	return nil
}

func (s *memStore) Remove(module, key string) error {
	s.mu.Lock()
	delete(s.m, s.key(module, key))
	s.mu.Unlock()
	return nil
}

// ---- Tests ----

func TestAppLifecycleOrder(t *testing.T) {
	eng := engine.New(newMemTransport())
	app := eng.NewApp()

	var mu sync.Mutex
	var order []string
	// add/snapshot wrap every access to `order` in the mutex. Without
	// `snapshot`, the test reads `order` from the main goroutine without
	// synchronization and `go test -race` flags it (regression for the
	// "logical safety ≠ memory safety" class of bug).
	add := func(s string) {
		mu.Lock()
		order = append(order, s)
		mu.Unlock()
	}
	snapshot := func() []string {
		mu.Lock()
		defer mu.Unlock()
		cp := make([]string, len(order))
		copy(cp, order)
		return cp
	}

	app.OnStart(func() error { add("start1"); return nil })
	app.OnStop(func() { add("stop1") })
	app.OnStart(func() error { add("start2"); return nil })
	app.OnStop(func() { add("stop2") })

	go func() {
		time.Sleep(30 * time.Millisecond)
		app.Shutdown()
	}()
	if err := app.Run(); err != nil {
		t.Fatal(err)
	}

	got := snapshot()
	want := []string{"start1", "start2", "stop2", "stop1"} // stop chạy ngược
	if len(got) != len(want) {
		t.Fatalf("order=%v want=%v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order=%v want=%v", got, want)
		}
	}
}

type pair struct {
	A int `json:"a"`
	B int `json:"b"`
}

func TestAppTypedEndpointRoundtrip(t *testing.T) {
	eng := engine.New(newMemTransport())
	app := eng.NewApp()
	engine.AppEndpoint(app, "/sum", func(c *engine.Context, in pair) (int, error) {
		return in.A + in.B, nil
	})
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer app.Stop()

	res, err := engine.CallEndpoint[pair, int](eng, context.Background(), "/sum", pair{A: 2, B: 3})
	if err != nil || res != 5 {
		t.Fatalf("want 5,nil got %d,%v", res, err)
	}
}

type evt struct{ Name string }

func TestDomainEventDispatch(t *testing.T) {
	eng := engine.New(newMemTransport())
	db := eng.Domain()
	db.Start()
	defer db.Stop()

	got := make(chan string, 1)
	engine.RegisterDomainHandler(db, func(c *engine.Context, e evt) {
		if c.TraceID == 0 {
			t.Error("domain handler phải có trace-id")
		}
		got <- e.Name
	})

	db.Publish(evt{Name: "x"})

	select {
	case v := <-got:
		if v != "x" {
			t.Fatalf("want x, got %q", v)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("domain event không được dispatch")
	}
}

func TestSessionSequenceAndHeartbeat(t *testing.T) {
	mem := newMemTransport()
	eng := engine.New(mem)

	beat := make(chan []byte, 4)
	_, _ = mem.Subscribe("hb", "", func(d []byte) { beat <- d })

	s := eng.NewSession(42, "billing")
	if s.ID() != 42 {
		t.Fatalf("want id 42, got %d", s.ID())
	}
	if a, b := s.NextSequence(), s.NextSequence(); b <= a {
		t.Fatalf("sequence phải tăng: %d,%d", a, b)
	}

	s.StartHeartbeat("hb", 10*time.Millisecond, func() []byte { return []byte("alive") })
	defer s.Stop()

	select {
	case d := <-beat:
		if string(d) != "alive" {
			t.Fatalf("want alive, got %q", d)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("không nhận heartbeat")
	}
}

func TestSettingsCacheAndSignals(t *testing.T) {
	store := &memStore{m: map[string]string{"billing|k": "v"}}
	eng := engine.New(newMemTransport())
	st := eng.NewSettings("billing", store)

	if v, ok := st.ReadString("k"); !ok || v != "v" {
		t.Fatalf("want v, got %q ok=%v", v, ok)
	}
	// Đổi store nhưng giá trị đã cache -> vẫn trả cũ.
	store.m["billing|k"] = "v2"
	if v, _ := st.ReadString("k"); v != "v" {
		t.Fatalf("muốn dùng cache 'v', got %q", v)
	}
	// Write cập nhật cả store lẫn cache.
	if err := st.Write("k", "v3"); err != nil {
		t.Fatal(err)
	}
	if store.m["billing|k"] != "v3" {
		t.Fatalf("store chưa cập nhật: %q", store.m["billing|k"])
	}

	// Live-update qua signal.
	sig := eng.Signaler("billing")
	unbind, err := st.BindSignals(sig, "cfg.upd", "cfg.rm")
	if err != nil {
		t.Fatal(err)
	}
	defer unbind()

	_ = sig.Emit("cfg.upd", []byte("k=v4")) // mem publish đồng bộ
	if v, _ := st.ReadString("k"); v != "v4" {
		t.Fatalf("signal updated chưa áp dụng: %q", v)
	}
	_ = sig.Emit("cfg.rm", []byte("k")) // xoá cache -> đọc lại store (v3)
	if v, ok := st.ReadString("k"); !ok || v != "v3" {
		t.Fatalf("sau remove cache phải đọc store v3, got %q ok=%v", v, ok)
	}
}

func TestTaskBuilder(t *testing.T) {
	sch := &memScheduler{}
	eng := engine.New(newMemTransport())

	if _, err := engine.RegisterEndpoint(eng, "/do",
		func(c *engine.Context, _ pair) (pair, error) {
			return pair{}, c.Task(sch, "jobs.email").Data([]byte("p")).Times(3, time.Minute)
		}); err != nil {
		t.Fatal(err)
	}

	if _, err := engine.CallEndpoint[pair, pair](eng, context.Background(), "/do", pair{}); err != nil {
		t.Fatal(err)
	}

	if len(sch.reqs) != 1 {
		t.Fatalf("want 1 scheduled, got %d", len(sch.reqs))
	}
	r := sch.reqs[0]
	if r.Topic != "jobs.email" || r.Count != 3 || r.Interval != time.Minute || string(r.Data) != "p" || r.TraceID == 0 {
		t.Fatalf("task request sai: %+v", r)
	}
}
