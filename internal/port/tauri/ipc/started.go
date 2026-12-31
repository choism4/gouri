// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package ipc

import (
	"cmp"
	"sync"
	"time"
)

// Not part of Tauri. The key script sends a call again as a message when its request to the custom scheme fails, and
// it cannot know whether the request was stopped before it came here or only its answer was lost. The command must
// run once in both cases. The message can even overtake the request, which may wait for its document or for the
// checks. So whichever of the two passes its own checks first claims the call, and the other one never runs the
// command. Two requests with the same callback do not stop each other, and neither do two messages.
//
// Each document has these limits. The answer to a request is kept for answerGrace, up to twice as long, and all of
// them together have at most maxKeptAnswers bytes. Beyond that a repeat is rejected, because the command has run. The
// names of maxStartedCalls calls are kept until the document ends. One more pushes out the oldest that has finished
// or came as a message, and the other half of that call would run the command again: that takes a page which hears of
// a failure, or a request which waits, only after so many later calls. While so many requests run at the same time
// that none has finished, a further call is not remembered. The first two limits are those of
// ipc.DirectInflightTracker, which does the same for the requests of Gouri's own bridge. That one knows a call by
// another name and forgets it with its answer.
const (
	maxKeptAnswers  = 64 << 20
	maxStartedCalls = 1 << 12
	answerGrace     = 500 * time.Millisecond
)

type callName struct {
	callback uint32
	command  string
}

// startedCalls are the calls that one document has started. The zero value is ready.
type startedCalls struct {
	mu       sync.Mutex
	ended    bool
	calls    map[callName]*startedCall
	finished []*startedCall // and those that came as messages, the oldest first
	stale    int            // how many of finished have lost their answer
	old      int            // how many of finished lose it when the timer fires, stale or more
	bytes    int            // of the answers in finished
	timer    *time.Timer    // nil if there are no answers
	grace    time.Duration  // answerGrace if it is 0, for tests
}

type startedCall struct {
	of       *startedCalls
	name     callName
	message  bool // claimed by a message, whose answer is not kept
	finished bool
	kept     bool
	answer   ProtocolReply
	repeat   func(ProtocolReply) // waits for the answer
}

// request claims a call for a request. It is false if a message has run the command already. The call can be nil,
// which finish and forget accept.
func (s *startedCalls) request(callback uint32, command string) (*startedCall, bool) {
	name := callName{callback, command}
	s.mu.Lock()
	defer s.mu.Unlock()
	if last := s.calls[name]; last != nil {
		if last.message {
			return nil, false
		}
		// The page uses the callback again, so nobody asks for the last call any more.
		last.repeat = nil
		s.dropAnswer(last)
	}
	return s.add(name), true
}

// message claims a call for a message, or answers it, now or when the command has finished, if a request has claimed
// the call before. It says whether it did that.
func (s *startedCalls) message(callback uint32, command string, respond func(ProtocolReply)) (answered bool) {
	name := callName{callback, command}
	s.mu.Lock()
	c := s.calls[name]
	if c == nil {
		if c = s.add(name); c != nil {
			c.message = true
			s.queue(c)
		}
	}
	if c == nil || c.message {
		s.mu.Unlock()
		return false
	}
	var answer ProtocolReply
	switch {
	case c.kept:
		answer = c.answer
	case c.finished:
		answer = refusedRepeat("the command ran, but its answer was lost and is no longer kept")
	case c.repeat != nil:
		answer = refusedRepeat("the command is still running, and another repeat of this call waits for its answer")
	default:
		c.repeat = respond
		s.mu.Unlock()
		return true
	}
	s.mu.Unlock()
	respond(answer)
	return true
}

// add, queue, dropAnswer and dropFirst need the lock. The result of add is nil if there is no room.
func (s *startedCalls) add(name callName) *startedCall {
	if s.ended {
		return nil
	}
	for len(s.calls) >= maxStartedCalls {
		if len(s.finished) == 0 {
			return nil
		}
		s.dropFirst()
	}
	if s.calls == nil {
		s.calls = map[callName]*startedCall{}
	}
	c := &startedCall{of: s, name: name}
	s.calls[name] = c
	return c
}

func (s *startedCalls) queue(c *startedCall) {
	if len(s.finished) >= maxStartedCalls {
		s.dropFirst()
	}
	s.finished = append(s.finished, c)
}

func refusedRepeat(message string) ProtocolReply {
	return ProtocolReply{IsErr: true, Body: ProtocolBody{Data: jsonString(message)}}
}

// finish keeps the answer, without a copy, and gives it to the repeat that waits.
func (c *startedCall) finish(answer ProtocolReply) {
	if c == nil {
		return
	}
	s := c.of
	s.mu.Lock()
	if s.calls[c.name] != c { // the document has ended, or the page has used the callback again
		s.mu.Unlock()
		return
	}
	repeat := c.repeat
	c.repeat, c.finished = nil, true
	s.queue(c)
	if s.bytes+len(answer.Body.Data) <= maxKeptAnswers {
		c.answer, c.kept = answer, true
		s.bytes += len(answer.Body.Data)
	}
	if s.timer == nil {
		s.timer = time.AfterFunc(cmp.Or(s.grace, answerGrace), s.expire)
	}
	s.mu.Unlock()
	if repeat != nil {
		repeat(answer)
	}
}

// forget takes back the claim of a request: the command has not run after all.
func (c *startedCall) forget() {
	if c == nil {
		return
	}
	s := c.of
	s.mu.Lock()
	repeat := c.repeat
	c.repeat = nil
	if s.calls[c.name] == c {
		delete(s.calls, c.name)
	}
	s.mu.Unlock()
	if repeat != nil {
		repeat(refusedRepeat("the command did not run, because the page moved to another window"))
	}
}

func (s *startedCalls) expire() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended {
		return
	}
	for ; s.stale < s.old; s.stale++ {
		s.dropAnswer(s.finished[s.stale])
	}
	s.old, s.timer = len(s.finished), nil
	if s.stale < s.old {
		s.timer = time.AfterFunc(cmp.Or(s.grace, answerGrace), s.expire)
	}
}

func (s *startedCalls) dropAnswer(c *startedCall) {
	s.bytes -= len(c.answer.Body.Data)
	c.answer, c.kept = ProtocolReply{}, false
}

func (s *startedCalls) dropFirst() {
	c := s.finished[0]
	s.finished[0] = nil
	s.finished = s.finished[1:]
	s.stale, s.old = max(0, s.stale-1), max(0, s.old-1)
	s.dropAnswer(c)
	if s.calls[c.name] == c { // a page can use a callback again
		delete(s.calls, c.name)
	}
}

// end drops everything, also a repeat that waits: nobody is left to hear the answer.
func (s *startedCalls) end() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ended = true
	for _, c := range s.calls {
		c.repeat, c.answer = nil, ProtocolReply{}
	}
	s.calls, s.finished, s.stale, s.old, s.bytes = nil, nil, 0, 0, 0
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
}
