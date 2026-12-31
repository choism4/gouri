package core

// NavigationType identifies what triggered a webview navigation.
type NavigationType string

const (
	NavigationLinkClicked   NavigationType = "link_clicked"
	NavigationFormSubmitted NavigationType = "form_submitted"
	NavigationBackForward   NavigationType = "back_forward"
	NavigationReload        NavigationType = "reload"
	NavigationFormResubmit  NavigationType = "form_resubmitted"
	NavigationOther         NavigationType = "other"
)

// NavigationRequest describes an attempted webview navigation passed to OnNavigation.
// Returning true allows the navigation; returning false cancels it.
type NavigationRequest struct {
	WindowLabel    string         `json:"windowLabel"`
	URL            string         `json:"url"`
	IsMainFrame    bool           `json:"isMainFrame"`
	IsNewWindow    bool           `json:"isNewWindow"`
	NavigationType NavigationType `json:"navigationType"`
}

// NavigationHandler decides whether a webview navigation should proceed (true) or be cancelled (false).
type NavigationHandler func(req NavigationRequest) bool

// PageLoadEventType identifies the phase of a webview page load lifecycle.
type PageLoadEventType string

const (
	PageLoadStarted  PageLoadEventType = "started"
	PageLoadFinished PageLoadEventType = "finished"
	PageLoadFailed   PageLoadEventType = "failed"
)

// PageLoadEvent reports a page load lifecycle transition for a window's webview.
// Benign cancellations (such as macOS NSURLErrorCancelled -999 caused by policy
// cancellation or superseded navigations) are ignored and do not emit PageLoadFailed.
// On Windows, WebView2 retries a failed HTTP load by itself, so an application can see the same address again.
type PageLoadEvent struct {
	WindowLabel string            `json:"windowLabel"`
	URL         string            `json:"url"`
	Event       PageLoadEventType `json:"event"`
	Error       string            `json:"error,omitempty"`
	ErrorCode   int               `json:"errorCode,omitempty"`
}

// PageLoadHandler observes page load lifecycle transitions.
type PageLoadHandler func(ev PageLoadEvent)

// DownloadKind distinguishes an initial download request from completion/failure notification.
type DownloadKind string

const (
	DownloadRequested DownloadKind = "requested"
	DownloadFinished  DownloadKind = "finished"
)

// DownloadEvent describes a webview file download request or completion event.
type DownloadEvent struct {
	Kind              DownloadKind `json:"kind"`
	WindowLabel       string       `json:"windowLabel"`
	URL               string       `json:"url"`
	SuggestedFilename string       `json:"suggestedFilename,omitempty"`
	DestinationPath   string       `json:"destinationPath,omitempty"`
	Success           bool         `json:"success,omitempty"`
	Error             string       `json:"error,omitempty"`
}

// DownloadDecision controls how a DownloadRequested event is handled.
type DownloadDecision struct {
	// Cancel aborts the download when true.
	Cancel bool `json:"cancel,omitempty"`
	// DestinationPath overrides the local filesystem path where the download is saved.
	// When empty, the runtime chooses a default Downloads directory path.
	DestinationPath string `json:"destinationPath,omitempty"`
}

// DownloadHandler intercepts download requests and observes download completions/failures.
type DownloadHandler func(ev DownloadEvent) DownloadDecision
