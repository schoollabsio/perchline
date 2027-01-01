package perchline

import "github.com/robfig/cron/v3"

// cronEngine is the production TimingEngine: a thin adapter over
// github.com/robfig/cron/v3. It is the only file in the package that names the
// library, so the timing engine stays an implementation detail of the scheduler
// instead of a type the scheduling policy depends on, and a test can hand the
// policy a different engine without editing the policy code.
type cronEngine struct {
	c *cron.Cron
}

// newCronEngine returns the production timing engine, over a robfig/cron
// instance the scheduler owns and starts.
func newCronEngine() TimingEngine {
	return &cronEngine{c: cron.New()}
}

// Add arms spec as a recurring job calling fn, and returns the id the engine
// uses to refer to it. An expression the library cannot parse is reported here,
// at arm time.
func (e *cronEngine) Add(spec string, fn func()) (ScheduleID, error) {
	id, err := e.c.AddFunc(spec, fn)
	return ScheduleID(id), err
}

// Remove disarms the job registered under id. An id the engine does not hold is
// not an error.
func (e *cronEngine) Remove(id ScheduleID) { e.c.Remove(cron.EntryID(id)) }

// Start begins firing the armed schedules. An engine that is already running is
// left running.
func (e *cronEngine) Start() { e.c.Start() }

// Stop halts the engine. The library's own Stop returns a context for the
// in-flight jobs; the scheduler does not wait on it, so it is dropped here.
func (e *cronEngine) Stop() { e.c.Stop() }

// The production timing engine is a TimingEngine: the library is reached only
// through this adapter.
var _ TimingEngine = (*cronEngine)(nil)
