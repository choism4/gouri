package desktopadapter

// task is a function for the owner thread. The queue is our own, and the loop only gets a wake for
// each entry, because the loop of the port drops what is queued at its end without telling anybody.
type task struct {
	run      func()
	tidy     bool          // nobody misses it if the application ends first
	done     chan struct{} // nil if nobody waits
	err      error
	panicked any
}

// wake is the user event that runs one task.
type wake struct{}

// Post queues fn for the owner thread and does not wait, also if the caller is on that thread. An
// error means that fn never runs. If the application ends first, the log says so.
func (a *App) Post(fn func()) error {
	if fn == nil {
		return nil
	}
	return a.push(&task{run: fn})
}

// Call runs fn on the owner thread and waits: at once if the caller is there, else when the loop
// gets to it, which before Run is when Run comes. An error means that fn did not run and never
// will. A panic of fn continues in the caller.
func (a *App) Call(fn func()) error {
	if fn == nil {
		return nil
	}
	id, main := a.opts.Thread()
	a.mu.Lock()
	here := a.isOwner(id, main)
	if a.phase == ended {
		defer a.mu.Unlock()
		return a.stopped()
	}
	early := !here && a.phase < running && !a.entered && !a.waiting
	a.waiting = a.waiting || early
	ahead := a.phase == collecting
	a.mu.Unlock()
	if here {
		if prepare := a.opts.Native.Application; ahead && prepare != nil {
			if err := prepare(); err != nil {
				return err
			}
		}
		fn()
		return nil
	}
	if early {
		a.opts.Logger.Warn("main_thread_work_waits_for_run")
	}
	t := &task{run: fn, done: make(chan struct{})}
	if err := a.push(t); err != nil {
		return err
	}
	<-t.done
	if t.panicked != nil {
		panic(t.panicked)
	}
	return t.err
}

// OnOwnerThread says whether Call would run a function at once.
func (a *App) OnOwnerThread() bool {
	id, main := a.opts.Thread()
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.phase != ended && a.isOwner(id, main)
}

// isOwner is for a caller with the lock.
func (a *App) isOwner(id uint64, main bool) bool {
	if a.phase == collecting && !a.opts.AnyThread {
		return main
	}
	return id == a.owner
}

// DispatchMainAsync is Post for core.MainThreadDispatcher, which cannot return the error.
func (a *App) DispatchMainAsync(fn func()) { a.report(a.Post(fn)) }

// DispatchMainSync is Call for core.MainThreadDispatcher, which cannot return the error.
func (a *App) DispatchMainSync(fn func()) { a.report(a.Call(fn)) }

func (a *App) report(err error) {
	if err != nil {
		a.opts.Logger.Error("main_thread_work_refused", "error", err)
	}
}

func (a *App) push(t *task) error {
	a.mu.Lock()
	if a.phase >= stopping {
		defer a.mu.Unlock()
		return a.stopped()
	}
	a.tasks = append(a.tasks, t)
	proxy := a.proxy // nil before build, which then wakes for what is queued
	a.mu.Unlock()
	if proxy != nil {
		// Fails only if the loop is over. Then stop answers for the task.
		_ = proxy.SendEvent(wake{})
	}
	return nil
}

func (a *App) runTask() {
	a.mu.Lock()
	if len(a.tasks) == 0 {
		a.mu.Unlock()
		return
	}
	t := a.tasks[0]
	a.tasks = a.tasks[1:]
	a.mu.Unlock()
	if t.done != nil {
		defer close(t.done)
		defer func() { t.panicked = recover() }()
	}
	t.run()
}

func (a *App) drop(tasks []*task, err error) {
	lost := 0
	for _, t := range tasks {
		if t.done == nil {
			if !t.tidy {
				lost++
			}
			continue
		}
		t.err = err
		close(t.done)
	}
	if lost > 0 {
		a.opts.Logger.Error("main_thread_work_dropped", "count", lost, "error", err)
	}
}

// onOwner says whether the caller is on the owner thread of an application that was built.
func (a *App) onOwner() bool {
	id, _ := a.opts.Thread()
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.phase != collecting && id == a.owner
}
