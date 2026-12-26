// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Not in tauri: the drop of a closure. A runtime that ends with closures in its queue drops them, and
// that drops what they captured: a menu loses an owner, and a channel wakes whoever waits for it.

package tauri

import "sync"

// mainThreadJobs has the closures that were given to the main thread and have not run. The runtime
// promises that it discards a closure only when the event loop ends, so end says the rest.
type mainThreadJobs struct {
	mu      sync.Mutex
	pending map[*mainThreadJob]struct{}
	ended   bool
}

type mainThreadJob struct{ work, release func() }

// run gives work to post, which is a RunOnMainThread. release is the drop of what work captured: it
// runs once in all cases, and has run or will run when run returns. That is after work, also if work
// panics; at once if post fails; or at the end of the event loop if work never ran.
func (j *mainThreadJobs) run(post func(func()) error, work, release func()) error {
	job := &mainThreadJob{work, release}
	j.mu.Lock()
	if j.pending == nil {
		j.pending = map[*mainThreadJob]struct{}{}
	}
	j.pending[job] = struct{}{}
	j.mu.Unlock()

	err := post(func() {
		if work, release := j.take(job); work != nil {
			defer release()
			work()
		}
	})
	j.mu.Lock()
	ended := j.ended
	j.mu.Unlock()
	if err != nil || ended {
		if _, release := j.take(job); release != nil {
			release()
		}
	}
	return err
}

// OnMainThread is RunOnMainThread for a caller that waits: lost runs instead of work if the event loop ends first or does
// not take it.
func (w *Webview) OnMainThread(work, lost func()) error {
	return wrapRuntimeErr(w.manager().jobs.runOrLose(w.Dispatcher().RunOnMainThread, work, lost))
}

// OnMainThread is RunOnMainThread for a caller that waits: lost runs instead of work if the event loop ends first or does
// not take it.
func (h *AppHandle) OnMainThread(work, lost func()) error {
	return h.core.jobs.runOrLose(h.RunOnMainThread, work, lost)
}

func (j *mainThreadJobs) runOrLose(post func(func()) error, work, lost func()) error {
	started := false
	return j.run(post, func() {
		started = true
		work()
	}, func() {
		if !started {
			lost()
		}
	})
}

// take gives the job to one caller. The closure that the runtime may still hold is empty from then on.
func (j *mainThreadJobs) take(job *mainThreadJob) (work, release func()) {
	j.mu.Lock()
	defer j.mu.Unlock()
	delete(j.pending, job)
	work, release = job.work, job.release
	job.work, job.release = nil, nil
	return work, release
}

// end is called when the event loop has returned, or was closed without having run.
func (j *mainThreadJobs) end() {
	j.mu.Lock()
	j.ended = true
	pending := j.pending
	j.pending = nil
	j.mu.Unlock()
	for job := range pending {
		if _, release := j.take(job); release != nil {
			release()
		}
	}
}
