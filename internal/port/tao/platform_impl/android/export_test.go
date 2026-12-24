// SPDX-License-Identifier: Apache-2.0
package android

// FakeBackendForTest exposes the existing package test fake to external tests
// without duplicating it.
type FakeBackendForTest struct {
	Backend *Backend
	rec     *recorder
}

// NewFakeBackendForTest wraps newFakeBackend for external tests.
func NewFakeBackendForTest() *FakeBackendForTest {
	b, n := newFakeBackend()
	return &FakeBackendForTest{Backend: b, rec: n}
}

// Create registers a synthetic activity context through Glue.OnCreate.
func (f *FakeBackendForTest) Create(id ActivityID, name string, r Ref) error {
	return f.Backend.Glue.OnCreate(f.rec, id, name, r, r+1, r+2, 0)
}

// SetLaunch sets the callback invoked by fake.StartActivity.
func (f *FakeBackendForTest) SetLaunch(fn func()) { f.rec.launch = fn }

// WrapNative replaces Backend.Native with a WindowEnv wrapper around the fake.
func (f *FakeBackendForTest) WrapNative(wrap func(WindowEnv) WindowEnv) {
	w := wrap(f.rec)
	f.Backend.Native = wrappedNative{Native: f.rec, env: w}
}

type wrappedNative struct {
	Native
	env WindowEnv
}

func (w wrappedNative) WithEnv(run func(WindowEnv) error) error { return run(w.env) }
