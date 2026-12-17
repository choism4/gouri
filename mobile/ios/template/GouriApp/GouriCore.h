// Declarations for the Go core static archive (libgouri.a), built from
// mobile/ios/gocore with -buildmode=c-archive.
//
// `go build -buildmode=c-archive` also generates libgouri.h with these exact
// declarations; this handwritten copy exists so the Xcode project typechecks
// before the first Go build. Keep the two in sync — if they ever disagree,
// the generated header wins.
#ifndef GOURI_CORE_H
#define GOURI_CORE_H

#ifdef __cplusplus
extern "C" {
#endif

// Initializes the Go core. Call once before creating the webview.
void GouriStart(void);

// Document-start JS bridge source. Malloc'd; release with GouriFree.
char *GouriInitScript(void);

// Runs one invoke request JSON and returns the resolve JS to evaluate in
// the webview. May block; call off the main thread.
// Malloc'd; release with GouriFree.
char *GouriHandleInvoke(char *requestJSON);

// Releases a string returned by GouriInitScript / GouriHandleInvoke.
void GouriFree(char *p);

#ifdef __cplusplus
}
#endif

#endif /* GOURI_CORE_H */
