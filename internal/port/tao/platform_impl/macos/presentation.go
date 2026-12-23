// Not in upstream, where the application cannot run inside an operation: who has changed the
// presentation options.

package macos

import "slices"

// presentationChange is one change of the presentation options. They belong to the
// application and not to a window, so a window that gives its change back has to look at what
// others have done since.
type presentationChange struct {
	d       *WindowDelegate
	before  NSApplicationPresentationOptions // what an interrupted change goes back to
	running bool                             // the operation that makes it has not ended
}

// presentationChanges are the changes that are running or in force, in the order in which
// they were made. Main thread only.
var presentationChanges []*presentationChange

// beginPresentation notes the options before d changes them.
func (d *WindowDelegate) beginPresentation() *presentationChange {
	c := &presentationChange{d: d, before: sys.AppPresentationOptions(), running: true}
	presentationChanges = append(presentationChanges, c)
	return c
}

// undo takes back a change that was interrupted. If another window has made one since that is
// still in force, that one has saved the options of c. It gets those from before c instead,
// and they come back when it ends. Otherwise they come back now.
func (c *presentationChange) undo() {
	i := slices.Index(presentationChanges, c)
	if i < 0 {
		return
	}
	later := slices.Clone(presentationChanges[i+1:])
	presentationChanges = slices.Delete(presentationChanges, i, i+1)
	for _, next := range later {
		if !next.d.closed() {
			before := c.before
			next.d.savePresentationOpts = &before
			return
		}
	}
	sys.AppSetPresentationOptions(c.before)
}

// passOnPresentation is for a window that is about to restore the options it has saved. What
// another window has begun after it, and has not finished, goes back to those now.
func (d *WindowDelegate) passOnPresentation(options NSApplicationPresentationOptions) {
	i := slices.IndexFunc(presentationChanges, func(c *presentationChange) bool { return c.d == d })
	if i < 0 {
		return
	}
	for _, c := range presentationChanges[i+1:] {
		if c.running && c.d != d {
			c.before = options
		}
	}
}

// endPresentation forgets the changes of d. Its window has left fullscreen, or is gone.
func (d *WindowDelegate) endPresentation() {
	presentationChanges = slices.DeleteFunc(presentationChanges, func(c *presentationChange) bool { return c.d == d })
}
