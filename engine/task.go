package engine

import "time"

// Task = a deferred/recurring job. The lib only defines the abstraction; the scheduling
// BACKEND (control-plane / JetStream scheduler) is plugged in via the Scheduler interface.
// The handler processing a task is a consumer on `Topic` (using Bus/DurableBus) — not duplicated here.
//
// Corresponds to taskBuilder + RegisterTask in scyna-go, but with scheduling separated into an interface.

// TaskRequest is a scheduling request sent to the Scheduler.
type TaskRequest struct {
	Topic    string        // subject the task handler listens on
	Data     []byte        // payload
	TraceID  uint64        // originating trace (to link trace when the task runs)
	First    time.Time     // time of the first run
	Interval time.Duration // repeat interval (0 = run once)
	Count    uint64        // number of runs (0 = infinite when Interval>0)
}

// Scheduler is the scheduling backend (control-plane). In-memory impl is for tests only.
type Scheduler interface {
	Schedule(req TaskRequest) error
}

// TaskBuilder builds a TaskRequest fluently.
type TaskBuilder struct {
	sch   Scheduler
	req   TaskRequest
}

// Task starts building a task on topic, inheriting the current TraceID.
func (c *Context) Task(sch Scheduler, topic string) *TaskBuilder {
	return &TaskBuilder{sch: sch, req: TaskRequest{Topic: topic, TraceID: c.TraceID, First: time.Now()}}
}

func (b *TaskBuilder) Data(data []byte) *TaskBuilder { b.req.Data = data; return b }
func (b *TaskBuilder) At(t time.Time) *TaskBuilder    { b.req.First = t; return b }

// Once schedules the task to run exactly once.
func (b *TaskBuilder) Once() error {
	b.req.Count = 1
	b.req.Interval = 0
	return b.sch.Schedule(b.req)
}

// Times schedules the task to run `count` times, separated by `interval`.
func (b *TaskBuilder) Times(count uint64, interval time.Duration) error {
	b.req.Count = count
	b.req.Interval = interval
	return b.sch.Schedule(b.req)
}

// Repeat schedules the task to repeat indefinitely every `interval`.
func (b *TaskBuilder) Repeat(interval time.Duration) error {
	b.req.Count = 0
	b.req.Interval = interval
	return b.sch.Schedule(b.req)
}
