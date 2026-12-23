# GTK window lifetime

The goroutine creating the event loop locks its OS thread and owns the
default context until Close, even before and between runs. RunReturn
pushes the default GLib context for its duration. Close on that goroutine
pops any remaining run scope before releasing the application and unlocking.
A callback can request close. The run then ends through LoopDestroyed.
Run exits the process with the returned code.

Window requests are FIFO closures posted to GLib at default priority.
Proxies enqueue directly and wake the context. The event and redraw queues
are separate. As in tao, WaitUntil checks its deadline on each wake and
does not install a separate timer. No queue lock is held through a GTK call.
GTK objects, direct queries and selected fullscreen monitors belong to
the GTK thread. Cache reads and asynchronous requests may cross threads.
Close returned monitor and video-mode references on the owning thread.
Window handles borrow until unrealize. An X11 display handle owns a separate
connection, shared by copies and released once by Close.

GTK keeps the original toplevel reference. The wrapper takes one more
reference, sinks its own box reference and owns its IM context and CSS
provider. A destroy guard is installed before any show. It retires the
window immediately, including for queued requests, but only starts sending
Destroyed at the normal wiring point. Final unrefs wait for the outermost
operation. Deferred maximize steps have their own reference, released on
completion or cancellation. Adopting a GTK application window transfers
responsibility for destroying it to the wrapper. WithTransientForRaw takes
one reference to a borrowed GtkWindow without adopting it. Builder copies
share this reference. One build consumes it and releases it after setup or
failure. Loop teardown releases abandoned references.

Queries that call GTK directly require the owner thread. Calling them from
other threads can yield zero values, including false visibility and
resizability, no fullscreen mode and no primary monitor. The port cannot
safely query GTK on a worker or synchronously wait for an idle loop.

Native closures hold integer keys. GLib destroy notifiers remove the Go
captures. Signal arguments and Cairo contexts are borrowed only during the
call. Portal subscriptions copy values before posting. The XInput reader
owns a private display and closes it on its own goroutine after a bounded
poll observes shutdown. Neither reader calls GTK on the background thread.
