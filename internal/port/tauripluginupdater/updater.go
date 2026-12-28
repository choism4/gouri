// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-updater 2.14.1, src/updater.rs, for all systems. The installers are in
// install_darwin.go, install_windows.go and install_linux.go, with what they share in install.go.

package tauripluginupdater

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	porthttp "github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/minisignverify"
	"github.com/choism4/gouri/internal/port/reqwest"
	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
)

const updaterUserAgent = "tauri-plugin-updater/2.14.1"

// installerName is Installer::name of installer_for_bundle_type. It is empty where that is None.
func installerName(bundle tauriutils.BundleType) string {
	switch bundle {
	case tauriutils.BundleTypeDeb:
		return "deb"
	case tauriutils.BundleTypeRpm:
		return "rpm"
	case tauriutils.BundleTypeAppImage:
		return "appimage"
	case tauriutils.BundleTypeMsi:
		return "msi"
	case tauriutils.BundleTypeNsis:
		return "nsis"
	case tauriutils.BundleTypeApp:
		return "app" // App is also returned for Dmg type
	}
	return ""
}

// bundleType is tauri::utils::platform::bundle_type. Tests replace it.
var bundleType = func() tauriutils.BundleType {
	bundle, _ := tauriutils.CurrentBundleType()
	return bundle
}

// ReleaseManifestPlatform is ReleaseManifestPlatform.
type ReleaseManifestPlatform struct {
	URL       *url.URL
	Signature string
}

// RemoteRelease is RemoteRelease.
type RemoteRelease struct {
	Version Version
	Notes   *string
	PubDate *time.Time
	// Dynamic is RemoteReleaseInner::Dynamic, and Platforms the other variant if that is nil.
	Dynamic   *ReleaseManifestPlatform
	Platforms map[string]ReleaseManifestPlatform
}

// decodeRemoteRelease is RemoteRelease::deserialize for a value that serdejson.Parse returned.
func decodeRemoteRelease(v any) (*RemoteRelease, error) {
	r := &RemoteRelease{}
	var pubDate, signature *string
	var address *url.URL
	optional := func(name string) serdejson.Field { return serdejson.Field{Name: name, Optional: true} }
	if err := decodeStruct(v, "InnerRemoteRelease",
		field{serdejson.Field{Name: "version", Aliases: []string{"name"}}, func(v any) (err error) {
			var text string
			if err = ipc.DecodeValue(v, &text); err == nil {
				r.Version, err = ParseVersion(strings.TrimLeft(text, "v"))
			}
			return err
		}},
		field{optional("notes"), &r.Notes},
		field{optional("pub_date"), &pubDate},
		field{optional("platforms"), func(v any) error { return decodePlatforms(v, &r.Platforms) }},
		// dynamic platform response
		field{optional("url"), func(v any) error { return decodeURL(v, &address) }},
		field{optional("signature"), &signature},
	); err != nil {
		return nil, err
	}
	if pubDate != nil {
		date, err := parseRFC3339(*pubDate)
		if err != nil {
			return nil, fmt.Errorf("invalid value for `pub_date`: %w", err)
		}
		r.PubDate = &date
	}
	if r.Platforms != nil {
		return r, nil
	}
	if address == nil {
		return nil, errors.New("the `url` field was not set on the updater response")
	}
	if signature == nil {
		return nil, errors.New("the `signature` field was not set on the updater response")
	}
	r.Dynamic = &ReleaseManifestPlatform{address, *signature}
	return r, nil
}

func decodePlatforms(v any, dst *map[string]ReleaseManifestPlatform) error {
	object, ok := v.(*serdejson.Object)
	if !ok {
		return ipc.InvalidType(v, "a map")
	}
	*dst = make(map[string]ReleaseManifestPlatform, len(object.Pairs))
	for _, pair := range object.Pairs {
		var p ReleaseManifestPlatform
		if err := decodeStruct(pair.Val, "ReleaseManifestPlatform",
			field{serdejson.Field{Name: "url"}, func(v any) error { return decodeURL(v, &p.URL) }},
			field{serdejson.Field{Name: "signature"}, &p.Signature},
		); err != nil {
			return err
		}
		(*dst)[pair.Key] = p
	}
	return nil
}

// platform is what download_url and signature read.
func (r *RemoteRelease) platform(target string) (ReleaseManifestPlatform, error) {
	if r.Dynamic != nil {
		return *r.Dynamic, nil
	}
	if p, ok := r.Platforms[target]; ok {
		return p, nil
	}
	return ReleaseManifestPlatform{}, TargetNotFoundError(target)
}

// updaterContext is UpdaterContext, without what a Go program cannot reach. The last fields are read by the
// installers for macOS and Windows.
type updaterContext struct {
	api       updaterAPI
	fromTauri bool
	noZip     bool
	config    Config

	runOnMainThread     func(func()) error
	appName             string
	currentExeArgs      []string
	onBeforeExit        func()
	installerArgs       []string
	restartAfterInstall bool
	configureClient     func(*http.Transport)
}

// UpdaterBuilder is UpdaterBuilder.
type UpdaterBuilder struct {
	currentVersion string
	// versionComparator says whether a release is an update. Nil takes later versions.
	versionComparator func(current Version, release *RemoteRelease) bool
	executablePath    string
	target            *string
	headers           http.Header
	timeout           *time.Duration
	proxy             *url.URL
	noProxy           bool
	context           updaterContext
}

// VersionComparator is UpdaterBuilder::version_comparator.
func (b *UpdaterBuilder) VersionComparator(f func(current Version, release *RemoteRelease) bool) {
	b.versionComparator = f
}

// ExecutablePath is UpdaterBuilder::executable_path.
func (b *UpdaterBuilder) ExecutablePath(path string) { b.executablePath = path }

// OnBeforeExit is UpdaterBuilder::on_before_exit.
func (b *UpdaterBuilder) OnBeforeExit(f func()) { b.context.onBeforeExit = f }

// ConfigureClient is UpdaterBuilder::configure_client.
func (b *UpdaterBuilder) ConfigureClient(f func(*http.Transport)) { b.context.configureClient = f }

// Target is UpdaterBuilder::target.
func (b *UpdaterBuilder) Target(target string) { b.target = &target }

// Endpoints is UpdaterBuilder::endpoints.
func (b *UpdaterBuilder) Endpoints(endpoints ...string) error {
	parsed := make([]*url.URL, len(endpoints))
	for i, endpoint := range endpoints {
		u, err := url.Parse(endpoint)
		if err != nil {
			return err
		}
		parsed[i] = u
	}
	if err := validateEndpoints(parsed, b.context.config.DangerousInsecureTransportProtocol); err != nil {
		return err
	}
	b.context.config.Endpoints = parsed
	return nil
}

// Header is UpdaterBuilder::header.
func (b *UpdaterBuilder) Header(name, value string) error {
	return insertHeader(b.headers, name, value)
}

// Timeout is UpdaterBuilder::timeout.
func (b *UpdaterBuilder) Timeout(d time.Duration) { b.timeout = &d }

// Proxy is UpdaterBuilder::proxy.
func (b *UpdaterBuilder) Proxy(proxy string) error {
	u, err := url.Parse(proxy)
	if err == nil {
		b.proxy = u
	}
	return err
}

// NoZip disables optional archive extraction on Windows and Linux, as
// when the original plugin was built without its zip feature.
func (b *UpdaterBuilder) NoZip() { b.context.noZip = true }

// NoProxy is UpdaterBuilder::no_proxy.
func (b *UpdaterBuilder) NoProxy() { b.noProxy = true }

// Pubkey is UpdaterBuilder::pubkey.
func (b *UpdaterBuilder) Pubkey(key string) { b.context.config.Pubkey = key }

// InstallerArgs is UpdaterBuilder::installer_args.
func (b *UpdaterBuilder) InstallerArgs(args ...string) {
	b.context.installerArgs = append(b.context.installerArgs, args...)
}

// RestartAfterInstall is UpdaterBuilder::restart_after_install.
func (b *UpdaterBuilder) RestartAfterInstall(restart bool) { b.context.restartAfterInstall = restart }

func insertHeader(headers http.Header, name, value string) error {
	key, content, err := parseHeader(name, value)
	if err == nil {
		headers.Set(key, content)
	}
	return err
}

func parseHeader(name, value string) (string, string, error) {
	key, err := porthttp.ParseHeaderName(name)
	if err != nil {
		return "", "", err
	}
	content, err := porthttp.HeaderValueFromStr(value)
	if err != nil {
		return "", "", err
	}
	return key.String(), string(content.Bytes()), nil
}

// Build is UpdaterBuilder::build.
func (b *UpdaterBuilder) Build() (*Updater, error) {
	if len(b.context.config.Endpoints) == 0 {
		return nil, ErrEmptyEndpoints
	}
	arch := updaterArch(runtime.GOARCH)
	if arch == "" {
		return nil, ErrUnsupportedArch
	}
	// tauri has parsed this version when it was compiled
	current, err := ParseVersion(b.currentVersion)
	if err != nil {
		return nil, err
	}
	extractPath := b.executablePath
	if extractPath == "" {
		if extractPath, err = tauriutils.CurrentExe(); err != nil {
			return nil, ioError(err)
		}
	}
	// Get the extract path from the provided executable path
	if runtime.GOOS != "linux" {
		if extractPath, err = extractPathFromExecutable(extractPath, runtime.GOOS); err != nil {
			return nil, err
		}
	}
	return &Updater{*b, current, arch, extractPath}, nil
}

// Updater is Updater.
type Updater struct {
	UpdaterBuilder
	version     Version
	arch        string
	extractPath string
}

// Check is Updater::check.
func (u *Updater) Check(ctx context.Context) (*Update, error) {
	headers := u.context.api.requestHeaders(u.headers, "application/json")
	target, err := u.currentTarget()
	if err != nil {
		return nil, err
	}
	installer := installerName(bundleType())
	if installer == "" {
		installer = "unknown"
	}
	version := url.PercentEncodeBytes([]byte(u.version.String()), url.Controls.Add('+'))

	var release *RemoteRelease
	var rawJSON any
	var lastError error
	for _, endpoint := range u.context.config.Endpoints {
		// replace {{current_version}}, {{target}}, {{arch}} and {{bundle_type}} in the provided URL
		vars := [][2]string{{"current_version", version}, {"target", target}, {"arch", u.arch}}
		if !u.context.api.before(10) {
			vars = append(vars, [2]string{"bundle_type", installer})
		}
		address, err := url.Parse(substitute(endpoint.String(), vars))
		if err != nil {
			return nil, err
		}
		r := request{u.context, address, headers, u.timeout, u.proxy, u.noProxy}
		response, err := r.send(ctx)
		if err != nil {
			slog.Error("failed to check for updates: " + err.Error())
			lastError = err
			continue
		}
		if response.StatusCode == http.StatusNoContent {
			response.Body.Close()
			return nil, nil // no updates found!
		}
		if !isSuccess(response) {
			slog.Error("update endpoint did not respond with a successful status code")
			response.Body.Close()
			continue
		}
		errorURL := response.URL
		if u.context.api.before(10) {
			// reqwest 0.12 did not attach the URL to decode errors.
			errorURL = ""
		}
		body, err := io.ReadAll(response.Body)
		response.Body.Close()
		if err != nil {
			return nil, &reqwest.Error{Kind: reqwest.Decode, URL: errorURL, Cause: err}
		}
		value, err := serdejson.Parse(body)
		if err != nil {
			return nil, &reqwest.Error{Kind: reqwest.Decode, URL: errorURL, Cause: err}
		}
		rawJSON = jsonValue(value)
		if release, lastError = decodeRemoteRelease(rawJSON); lastError == nil {
			break // we found a release
		}
		slog.Error("failed to deserialize update response: " + lastError.Error())
	}
	// Last error is cleaned on success.
	if lastError != nil {
		return nil, lastError
	}
	if release == nil {
		return nil, ErrReleaseNotFound
	}
	return u.updateFromRelease(release, rawJSON, target)
}

// Until 2.7.1 the updater replaced any Accept header on both requests.
// Clone first so a check cannot change the headers kept for the download.
func (a updaterAPI) requestHeaders(source http.Header, accept string) http.Header {
	headers := source.Clone()
	if a.before(7) || a.minor == 7 && a.patch == 0 {
		headers.Set("Accept", accept)
	} else {
		setDefault(headers, "Accept", accept)
	}
	return headers
}

func setDefault(h http.Header, name, value string) {
	if _, ok := h[name]; !ok {
		h.Set(name, value)
	}
}

func isSuccess(r *reqwest.Response) bool { return r.StatusCode >= 200 && r.StatusCode < 300 }

// jsonValue is what serde_json::Value keeps of an object: the last value of a key, and the keys in order.
func jsonValue(v any) any {
	switch x := v.(type) {
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = jsonValue(item)
		}
		return out
	case *serdejson.Object:
		values := make(map[string]any, len(x.Pairs))
		for _, p := range x.Pairs {
			values[p.Key] = jsonValue(p.Val)
		}
		out := &serdejson.Object{}
		for _, key := range slices.Sorted(maps.Keys(values)) {
			out.Pairs = append(out.Pairs, serdejson.Pair{Key: key, Val: values[key]})
		}
		return out
	}
	return v
}

// RestoreUpdate is Updater::restore_update: it makes an update of an Update.RawJSON that was kept, without a request. The
// text could have been changed, so the package has to be signed for its version, as with requireSignedVersion.
func (u *Updater) RestoreUpdate(rawJSON []byte) (*Update, error) {
	target, err := u.currentTarget()
	if err != nil {
		return nil, err
	}
	value, err := serdejson.Parse(rawJSON)
	if err != nil {
		return nil, err
	}
	value = jsonValue(value)
	release, err := decodeRemoteRelease(value)
	if err != nil {
		return nil, err
	}
	update, err := u.updateFromRelease(release, value, target)
	if update != nil {
		update.context.config.RequireSignedVersion = true
	}
	return update, err
}

// Target is target: the name of the platform in a manifest, or "" where there is none.
func Target() string {
	system, arch := updaterOS(runtime.GOOS), updaterArch(runtime.GOARCH)
	if system == "" || arch == "" {
		return ""
	}
	return system + "-" + arch
}

func (u *Updater) currentTarget() (string, error) {
	if u.target != nil {
		return *u.target, nil
	}
	if system := updaterOS(runtime.GOOS); system != "" {
		return system, nil
	}
	return "", ErrUnsupportedOs
}

func (u *Updater) updateFromRelease(release *RemoteRelease, rawJSON any, target string) (*Update, error) {
	shouldUpdate := release.Version.Compare(u.version) > 0
	if u.versionComparator != nil {
		shouldUpdate = u.versionComparator(u.version, release)
	}
	// a release that is not an update is not an error, even if it has no entry for this target
	if !shouldUpdate {
		return nil, nil
	}
	platform, err := u.getURLs(release, installerName(bundleType()))
	if err != nil {
		return nil, err
	}
	return &Update{
		Body: release.Notes, CurrentVersion: u.version.String(), Version: release.Version.String(), Date: release.PubDate,
		DownloadURL: platform.URL, Signature: platform.Signature, RawJSON: rawJSON,
		proxy: u.proxy, noProxy: u.noProxy, headers: u.headers.Clone(), extractPath: u.extractPath, context: u.context,
	}, nil
}

// getURLs is get_urls.
func (u *Updater) getURLs(release *RemoteRelease, installer string) (ReleaseManifestPlatform, error) {
	if u.context.api.before(10) {
		name := updaterOS(runtime.GOOS) + "-" + u.arch
		if u.target != nil {
			name = *u.target
		}
		p, err := release.platform(name)
		if err != nil {
			return p, fmt.Errorf("the platform `%s` was not found on the response `platforms` object", name)
		}
		return p, nil
	}
	// Use the user provided target
	if u.target != nil {
		return release.platform(*u.target)
	}
	// Or else we search for [`{os}-{arch}-{installer}`, `{os}-{arch}`] in order
	system := updaterOS(runtime.GOOS)
	if system == "" {
		return ReleaseManifestPlatform{}, ErrUnsupportedOs
	}
	target := system + "-" + u.arch
	targets := TargetsNotFoundError{target}
	if installer != "" {
		targets = TargetsNotFoundError{target + "-" + installer, target}
	}
	for _, target := range targets {
		if p, err := release.platform(target); err == nil {
			return p, nil
		}
	}
	return ReleaseManifestPlatform{}, targets
}

// Update is Update. It is a resource of the webview that asked for it.
type Update struct {
	Body           *string
	CurrentVersion string
	Version        string
	Date           *time.Time
	DownloadURL    *url.URL
	Signature      string
	RawJSON        any

	timeout     *time.Duration
	proxy       *url.URL
	noProxy     bool
	headers     http.Header
	extractPath string
	context     updaterContext
}

// ResourceName and Close make it a resources.Resource.
func (u *Update) ResourceName() string { return "tauri_plugin_updater::updater::Update" }
func (u *Update) Close()               {}

// Download is Update::download. The bytes it gives have the right signature.
func (u *Update) Download(ctx context.Context, onChunk func(length int, contentLength *uint64), onDownloadFinish func()) ([]byte, error) {
	headers := u.context.api.requestHeaders(u.headers, "application/octet-stream")
	if u.DownloadURL.Scheme() != "https" && !u.context.config.DangerousInsecureTransportProtocol {
		slog.Warn("the update download URL " + u.DownloadURL.String() + " does not use the `https` protocol")
	}
	r := request{u.context, u.DownloadURL, headers, u.timeout, u.proxy, u.noProxy}
	response, err := r.send(ctx)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if !isSuccess(response) {
		status := fmt.Sprint(response.StatusCode, " <unknown status code>")
		if s, err := porthttp.StatusCodeFromUint16(uint16(response.StatusCode)); err == nil {
			status = s.String()
		}
		return nil, NetworkError("Download request failed with status: " + status)
	}
	var contentLength *uint64
	if n, err := strconv.ParseUint(response.Header.Get("Content-Length"), 10, 64); err == nil {
		contentLength = &n
	}
	var data []byte
	var chunk []byte
	for {
		chunk, err = response.ReadChunk(chunk)
		if err == nil {
			onChunk(len(chunk), contentLength)
			data = append(data, chunk...)
			continue
		}
		if err == io.EOF {
			break
		}
		return nil, &reqwest.Error{Kind: reqwest.Decode, Cause: err}
	}
	onDownloadFinish()
	return data, u.Verify(data)
}

// Verify is Update::verify.
func (u *Update) Verify(data []byte) error {
	return verifySignature(data, u.Signature, u.context.config.Pubkey, u.Version, u.context.config.RequireSignedVersion)
}

// Install is Update::install.
func (u *Update) Install(data []byte) error {
	if err := u.Verify(data); err != nil {
		return err
	}
	return u.installInner(data)
}

// DownloadAndInstall is Update::download_and_install.
func (u *Update) DownloadAndInstall(ctx context.Context, onChunk func(int, *uint64), onDownloadFinish func()) error {
	data, err := u.Download(ctx, onChunk, onDownloadFinish) // verified the bytes
	if err != nil {
		return err
	}
	return u.installInner(data)
}

// request is a request with the client that Updater::check and Update::download build for it.
type request struct {
	context updaterContext
	url     *url.URL
	headers http.Header
	timeout *time.Duration
	proxy   *url.URL
	noProxy bool
}

// send does the request.
func (r request) send(ctx context.Context) (*reqwest.Response, error) {
	client := reqwest.Client{Proxy: r.proxy, NoProxy: r.noProxy, Timeout: r.timeout, Transport: r.context.configureClient}
	// Upstream both options need the feature native-tls: with rustls the second one alone ends in a builder error.
	if config := &r.context.config; config.DangerousAcceptInvalidCerts {
		client.TLS = &tls.Config{InsecureSkipVerify: true}
	} else if config.DangerousAcceptInvalidHostnames {
		client.TLS = &tls.Config{InsecureSkipVerify: true, VerifyConnection: verifyAnyHostname}
	}
	headers := r.headers.Clone()
	userAgent := updaterUserAgent
	if v := r.context.api.version; v != "" {
		userAgent = "tauri-plugin-updater/" + v
	}
	setDefault(headers, "User-Agent", userAgent)
	return client.Do(ctx, reqwest.Request{Method: http.MethodGet, URL: r.url, Header: headers})
}

// verifyAnyHostname checks the chain of a server and leaves out its name.
func verifyAnyHostname(state tls.ConnectionState) error {
	if len(state.PeerCertificates) == 0 {
		return errors.New("the server has no certificate")
	}
	options := x509.VerifyOptions{Intermediates: x509.NewCertPool()}
	for _, c := range state.PeerCertificates[1:] {
		options.Intermediates.AddCert(c)
	}
	_, err := state.PeerCertificates[0].Verify(options)
	return err
}

// updaterOS is updater_os. It is empty where that is None.
func updaterOS(goos string) string {
	switch goos {
	case "linux", "darwin", "windows":
		return goos
	}
	return ""
}

// updaterArch is updater_arch. It is empty where that is None.
func updaterArch(goarch string) string {
	return map[string]string{"386": "i686", "amd64": "x86_64", "arm": "armv7", "arm64": "aarch64", "riscv64": "riscv64"}[goarch]
}

// verifySignature is verify_signature.
func verifySignature(data []byte, releaseSignature, pubKey, announcedVersion string, requireSignedVersion bool) error {
	// we need to convert the pub key
	text, err := base64ToString(pubKey)
	if err != nil {
		return err
	}
	publicKey, err := minisignverify.DecodePublicKey(text)
	if err != nil {
		return err
	}
	if text, err = base64ToString(releaseSignature); err != nil {
		return err
	}
	signature, err := minisignverify.DecodeSignature(text)
	if err != nil {
		return err
	}
	// Validate signature or bail out
	if err := publicKey.Verify(data, signature, true); err != nil {
		return err
	}
	// Only now is the trusted comment usable: Verify is what checks the signature that covers it.
	return verifySignedVersion(signature.TrustedComment, announcedVersion, requireSignedVersion)
}

// verifySignedVersion is verify_signed_version.
func verifySignedVersion(trustedComment, announced string, required bool) error {
	signed, ok := signedVersion(trustedComment)
	if !ok {
		// Signatures from before the CLI recorded the version carry none, so this can only be enforced when the
		// app opts in. Leaving it off means an attacker can bypass the check with one of those.
		if required {
			return ErrMissingSignedVersion
		}
		return nil
	}
	// compare as semver so that equivalent spellings match, falling back to a literal comparison
	a, errA := ParseVersion(strings.TrimLeft(signed, "v"))
	b, errB := ParseVersion(strings.TrimLeft(announced, "v"))
	matches := signed == announced
	if errA == nil && errB == nil {
		matches = a == b
	}
	if !matches {
		return SignedVersionMismatchError{signed, announced}
	}
	return nil
}

// signedVersion is signed_version.
func signedVersion(trustedComment string) (string, bool) {
	for _, field := range strings.Split(trustedComment, "\t") {
		if version, ok := strings.CutPrefix(field, "version:"); ok {
			return version, true
		}
	}
	return "", false
}

// base64ToString is base64_to_string.
func base64ToString(text string) (string, error) {
	data, err := decodeBase64(text)
	if err != nil {
		return "", err
	}
	if !utf8.Valid(data) {
		return "", SignatureUtf8Error(text)
	}
	return string(data), nil
}

// decodeBase64 is STANDARD.decode of base64 0.23, which refuses line endings and bits that are left over. The
// text of an error may differ for characters after the padding and for bits that are left over.
func decodeBase64(text string) ([]byte, error) {
	i := strings.IndexFunc(text, func(c rune) bool {
		return !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '+' || c == '/')
	})
	if i >= 0 && (text[i] != '=' || i%4 < 2) {
		return nil, fmt.Errorf("Invalid symbol %d, offset %d.", text[i], i)
	}
	data, err := base64.StdEncoding.Strict().DecodeString(text)
	switch {
	case err == nil:
		return data, nil
	case i < 0 && len(text)%4 == 1:
		return nil, fmt.Errorf("Invalid input length: %d", len(text))
	}
	return nil, errors.New("Invalid padding")
}
