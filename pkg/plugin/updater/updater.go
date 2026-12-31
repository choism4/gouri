// Package updater implements Gouri's generic application auto-updater plugin:
// JSON release manifest checking, HTTP streaming downloads with progress callbacks/channels,
// SHA-256 artifact verification, and Tauri-compatible plugin:updater|* IPC commands.
package updater

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/choism4/gouri/internal/bundletype"
	"github.com/choism4/gouri/internal/httpsecret"
	"github.com/choism4/gouri/internal/portcommand"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
)

const (
	// PluginName is the identifier of the updater plugin.
	PluginName = "updater"

	// CmdCheck checks configured endpoints for a newer release manifest.
	CmdCheck = "plugin:updater|check"
	// CmdDownload downloads and verifies a pending update identified by rid.
	CmdDownload = "plugin:updater|download"
	// CmdInstall runs the configured installer for a downloaded update identified by rid.
	CmdInstall = "plugin:updater|install"
	// CmdDownloadAndInstall downloads, verifies, and installs an update identified by rid.
	CmdDownloadAndInstall = "plugin:updater|download_and_install"
	// CmdClose releases a pending update resource and removes any temporary download file.
	CmdClose = "plugin:updater|close"

	// EventDownloadProgress is emitted onto core.App during streaming downloads.
	EventDownloadProgress = "updater://download-progress"

	// ErrCodeChecksumMismatch indicates a downloaded artifact failed SHA-256 verification.
	ErrCodeChecksumMismatch = "ERR_CHECKSUM_MISMATCH"
)

// PlatformArtifact describes a platform-specific release download entry in a manifest.
type PlatformArtifact struct {
	URL       string `json:"url"`
	SHA256    string `json:"sha256,omitempty"`
	Signature string `json:"signature,omitempty"`
}

// Manifest is the generic JSON release manifest format consumed by the updater.
// Both flat (top-level url/sha256) and Tauri-style multi-platform maps are supported.
type Manifest struct {
	Version   string                      `json:"version"`
	Notes     string                      `json:"notes,omitempty"`
	PubDate   string                      `json:"pub_date,omitempty"`
	URL       string                      `json:"url,omitempty"`
	SHA256    string                      `json:"sha256,omitempty"`
	Signature string                      `json:"signature,omitempty"`
	Platforms map[string]PlatformArtifact `json:"platforms,omitempty"`
}

// UpdateInfo describes an available update returned by Check and plugin:updater|check.
type UpdateInfo struct {
	RID            uint64         `json:"rid"`
	Available      bool           `json:"available"`
	CurrentVersion string         `json:"currentVersion"`
	Version        string         `json:"version"`
	Date           string         `json:"date,omitempty"`
	Body           string         `json:"body,omitempty"`
	DownloadURL    string         `json:"downloadUrl,omitempty"`
	SHA256         string         `json:"sha256,omitempty"`
	Signature      string         `json:"signature,omitempty"`
	RawJSON        map[string]any `json:"rawJson,omitempty"`
}

// Config configures the updater Plugin from structured configuration (such as gouri.conf.json).
type Config struct {
	Endpoints      []string          `json:"endpoints,omitempty"`
	PublicKey      string            `json:"pubkey,omitempty"`
	CurrentVersion string            `json:"currentVersion,omitempty"`
	Target         string            `json:"target,omitempty"`
	Headers        map[string]string `json:"headers,omitempty"`
	DownloadDir    string            `json:"downloadDir,omitempty"`
	RequireSHA256  bool              `json:"requireSha256,omitempty"`
	// RequireSignedVersion rejects signatures whose trusted comment records no version
	// (tauri-plugin-updater's requireSignedVersion). A recorded version is always checked.
	RequireSignedVersion bool `json:"requireSignedVersion,omitempty"`
	// AllowDowngrades makes every check behave like check({ allowDowngrades: true }).
	AllowDowngrades bool `json:"allowDowngrades,omitempty"`
	// Windows sets the installer mode and extra installer arguments.
	Windows *WindowsConfig `json:"windows,omitempty"`
}

// Update pairs an UpdateInfo descriptor with an optional Minisign PublicKey override
// for direct Go callers performing verified DownloadAndInstall workflows.
type Update struct {
	UpdateInfo
	PublicKey string `json:"-"`
	plugin    *Plugin
}

// DownloadAndInstall downloads, verifies (Minisign signature when PublicKey is set plus
// optional SHA-256), and installs this Update.
func (u *Update) DownloadAndInstall(ctx context.Context, headers map[string]string, onEvent ProgressCallback) error {
	if u == nil || u.plugin == nil {
		return fmt.Errorf("%s: update is not bound to an updater plugin", plugin.ErrCodeInvalidArgs)
	}
	if pub := strings.TrimSpace(u.PublicKey); pub != "" {
		u.plugin.mu.Lock()
		if entry, ok := u.plugin.pending[u.RID]; ok {
			entry.publicKeyOverride = pub
		}
		u.plugin.mu.Unlock()
	}
	return u.plugin.DownloadAndInstall(ctx, u.RID, headers, onEvent)
}

// DownloadEventData carries progress metadata for a DownloadEvent.
type DownloadEventData struct {
	ContentLength int64 `json:"contentLength,omitempty"`
	ChunkLength   int   `json:"chunkLength,omitempty"`
	Downloaded    int64 `json:"downloaded,omitempty"`
}

// DownloadEvent matches Tauri v2's updater progress event envelope:
// Event is one of "Started", "Progress", or "Finished".
type DownloadEvent struct {
	Event string             `json:"event"`
	Data  *DownloadEventData `json:"data,omitempty"`
}

// ProgressCallback receives streaming download lifecycle events.
type ProgressCallback func(ev DownloadEvent)

// InstallerFunc installs a verified update artifact located at artifactPath.
type InstallerFunc func(ctx context.Context, artifactPath string, info UpdateInfo) error

// ChannelSenderResolver resolves an ipc.ChannelSender for the originating IPC context
// so plugin:updater|download can stream progress chunks to an onEvent __CHANNEL__:<id>.
type ChannelSenderResolver func(ctx context.Context) ipc.ChannelSender

// Option configures an updater Plugin.
type Option func(*Plugin)

// WithEndpoints configures one or more release manifest JSON URLs checked in order.
func WithEndpoints(urls ...string) Option {
	return func(p *Plugin) {
		for _, u := range urls {
			if trimmed := strings.TrimSpace(u); trimmed != "" {
				p.endpoints = append(p.endpoints, trimmed)
			}
		}
	}
}

// WithCurrentVersion sets the running application's version used for semver comparison.
func WithCurrentVersion(version string) Option {
	return func(p *Plugin) {
		p.currentVersion = strings.TrimSpace(version)
	}
}

// WithTarget overrides the platform key (e.g. "darwin-aarch64") used to select
// an entry from Manifest.Platforms.
func WithTarget(target string) Option {
	return func(p *Plugin) {
		p.target = strings.TrimSpace(target)
	}
}

// WithHTTPClient injects a custom *http.Client for manifest fetches and downloads.
func WithHTTPClient(client *http.Client) Option {
	return func(p *Plugin) {
		if client != nil {
			p.httpClient = client
		}
	}
}

// WithHeaders sets default HTTP request headers sent on manifest and download requests.
func WithHeaders(headers map[string]string) Option {
	return func(p *Plugin) {
		if len(headers) == 0 {
			return
		}
		if p.headers == nil {
			p.headers = make(map[string]string, len(headers))
		}
		for k, v := range headers {
			p.headers[k] = v
		}
	}
}

// WithDownloadDir sets the directory where downloaded update artifacts are staged.
func WithDownloadDir(dir string) Option {
	return func(p *Plugin) {
		p.downloadDir = strings.TrimSpace(dir)
	}
}

// WithProgressCallback registers a Go callback invoked for every streaming download event.
func WithProgressCallback(cb ProgressCallback) Option {
	return func(p *Plugin) {
		p.progressCb = cb
	}
}

// WithInstaller configures the function invoked by Install / DownloadAndInstall.
func WithInstaller(fn InstallerFunc) Option {
	return func(p *Plugin) {
		p.installer = fn
	}
}

// WithoutSignatureVerification is UNSAFE. It lets Download accept artifacts when no
// Minisign public key is configured, so anyone who controls the update endpoint, its
// DNS, or the download host can make the app install arbitrary code.
//
// tauri-plugin-updater has no unsigned mode: its config requires pubkey and every
// update is signature-verified. Gouri matches that by default and refuses downloads
// without a key. This option exists only for embedders whose InstallerFunc performs
// its own authenticity check; a manifest sha256 alone comes from the same server as
// the artifact and proves nothing. New logs a warning whenever it is used.
func WithoutSignatureVerification() Option {
	return func(p *Plugin) {
		p.allowUnsigned = true
	}
}

// WithRequireSHA256 enforces that release manifests MUST declare a sha256 digest
// before a download is accepted.
func WithRequireSHA256(required bool) Option {
	return func(p *Plugin) {
		p.requireSHA256 = required
	}
}

// WithChannelSenderResolver configures how plugin:updater|download resolves the target
// window ChannelSender when the frontend passes an `onEvent` "__CHANNEL__:<id>" token.
func WithChannelSenderResolver(resolver ChannelSenderResolver) Option {
	return func(p *Plugin) {
		p.channelResolver = resolver
	}
}

// WithPublicKey configures a Tauri-compatible Minisign Ed25519 public key used to
// cryptographically verify downloaded update artifacts before installation.
func WithPublicKey(pubkey string) Option {
	return func(p *Plugin) {
		p.publicKey = strings.TrimSpace(pubkey)
	}
}

// WithConfig applies a structured Config (e.g., from gouri.conf.json plugins.updater)
// to the updater Plugin.
func WithConfig(cfg Config) Option {
	return func(p *Plugin) {
		if len(cfg.Endpoints) > 0 {
			WithEndpoints(cfg.Endpoints...)(p)
		}
		if strings.TrimSpace(cfg.PublicKey) != "" {
			WithPublicKey(cfg.PublicKey)(p)
		}
		if strings.TrimSpace(cfg.CurrentVersion) != "" {
			WithCurrentVersion(cfg.CurrentVersion)(p)
		}
		if strings.TrimSpace(cfg.Target) != "" {
			WithTarget(cfg.Target)(p)
		}
		if len(cfg.Headers) > 0 {
			WithHeaders(cfg.Headers)(p)
		}
		if strings.TrimSpace(cfg.DownloadDir) != "" {
			WithDownloadDir(cfg.DownloadDir)(p)
		}
		if cfg.RequireSHA256 {
			p.requireSHA256 = true
		}
		if cfg.RequireSignedVersion {
			p.requireSignedVersion = true
		}
		if cfg.AllowDowngrades {
			p.allowDowngrades = true
		}
		if cfg.Windows != nil {
			p.windows = *cfg.Windows
		}
	}
}

// WithApp attaches an application (core.App or runtime.SlimApp) for emitting
// download progress events when registering commands on an ipc.Router via
// RegisterOnRouter.
func WithApp(app interface{ Emit(string, any) error }) Option {
	return func(p *Plugin) {
		if app != nil {
			p.app = app
		}
	}
}

type pendingUpdate struct {
	info              UpdateInfo
	publicKeyOverride string
	// comparator is the rule the update was accepted under at check time (nil means
	// the plugin's); Download and Install re-apply it.
	comparator VersionComparator
	// requireSignedVersion is forced for AddPending entries: their metadata did not come
	// from a check, like tauri-plugin-updater's restore_update.
	requireSignedVersion bool
	artifactPath         string
	downloaded           bool
	// verified reports that the artifact's Minisign signature was checked; it is
	// false only for downloads accepted under WithoutSignatureVerification.
	verified  bool
	installed bool
}

// Plugin exposes generic release checking, downloading, Minisign Ed25519 & SHA-256
// verification, and installation both from Go and over Gouri IPC (plugin:updater|*).
type Plugin struct {
	endpoints       []string
	publicKey       string
	currentVersion  string
	target          string
	httpClient      *http.Client
	headers         map[string]string
	downloadDir     string
	progressCb      ProgressCallback
	installer       InstallerFunc
	requireSHA256   bool
	allowUnsigned   bool
	comparator      VersionComparator
	channelResolver ChannelSenderResolver

	requireSignedVersion bool
	allowDowngrades      bool
	windows              WindowsConfig

	mu      sync.Mutex
	app     interface{ Emit(string, any) error }
	nextRID atomic.Uint64
	pending map[uint64]*pendingUpdate
}

// New constructs a new updater Plugin configured with opts.
func New(opts ...Option) *Plugin {
	p := &Plugin{
		currentVersion: core.DefaultVersion,
		httpClient: &http.Client{
			Timeout: 60 * time.Second,
		},
		pending: make(map[uint64]*pendingUpdate),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	if p.allowUnsigned {
		slog.Warn("updater_signature_verification_disabled",
			"warning", "WithoutSignatureVerification is set: updates without a Minisign signature will be accepted; the installer must verify authenticity itself")
	}
	return p
}

// Name returns "updater".
func (p *Plugin) Name() string {
	return PluginName
}

// Register binds all plugin:updater|* commands onto app and retains app for progress events.
func (p *Plugin) Register(app core.App) error {
	if app == nil {
		return fmt.Errorf("%s: app must not be nil", plugin.ErrCodeInvalidArgs)
	}
	p.mu.Lock()
	p.app = app
	p.mu.Unlock()
	return p.registerOn(app)
}

// RegisterOnRouter binds all plugin:updater|* commands onto r.
func (p *Plugin) RegisterOnRouter(r *ipc.Router) error {
	if r == nil {
		return fmt.Errorf("%s: router must not be nil", plugin.ErrCodeInvalidArgs)
	}
	return p.registerOn(r)
}

func (p *Plugin) registerOn(b plugin.CommandBinder) error {
	b = portcommand.Plugin{To: b}
	b.Bind(CmdCheck, p.handleCheck)
	b.Bind(CmdDownload, p.handleDownload)
	b.Bind(CmdInstall, p.handleInstall)
	b.Bind(CmdDownloadAndInstall, p.handleDownloadAndInstall)
	b.Bind(CmdClose, p.handleClose)
	return nil
}

// CheckOptions allows overriding check behavior per call.
type CheckOptions struct {
	Endpoints []string          `json:"endpoints,omitempty"`
	Target    string            `json:"target,omitempty"`
	Headers   map[string]string `json:"headers,omitempty"`
	TimeoutMs int               `json:"timeout,omitempty"`
	// AllowDowngrades accepts any version other than the running one instead of only
	// newer ones, like tauri-plugin-updater's check({ allowDowngrades: true }).
	AllowDowngrades bool `json:"allowDowngrades,omitempty"`
}

// Check queries configured endpoints for a newer release manifest.
// Returns (nil, nil) when the running version is already up to date.
func (p *Plugin) Check(ctx context.Context, opts CheckOptions) (*UpdateInfo, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if opts.TimeoutMs > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(opts.TimeoutMs)*time.Millisecond)
		defer cancel()
	}

	endpoints := opts.Endpoints
	if len(endpoints) == 0 {
		endpoints = p.endpoints
	}
	if len(endpoints) == 0 {
		return nil, fmt.Errorf("%s: no updater endpoints configured", plugin.ErrCodeInvalidArgs)
	}

	target := strings.TrimSpace(opts.Target)
	if target == "" {
		target = p.target
	}

	if err := ValidateVersion(p.currentVersion); err != nil {
		return nil, fmt.Errorf("%s: running version is not valid SemVer (set updater.WithCurrentVersion): %v", ErrCodeVersionRejected, err)
	}
	var cmp VersionComparator
	if p.comparator == nil && opts.AllowDowngrades {
		cmp = differentVersion
	}

	var lastErr error
	for _, rawEndpoint := range endpoints {
		endpoint := expandEndpointTemplate(rawEndpoint, target, p.currentVersion)
		rawBytes, manifest, err := p.fetchManifest(ctx, endpoint, opts.Headers)
		if errors.Is(err, errNoUpdate) {
			// Like tauri-plugin-updater, 204 No Content answers "no update" for the
			// whole check: later endpoints are not consulted.
			return nil, nil
		}
		if err != nil {
			lastErr = err
			continue
		}
		if strings.TrimSpace(manifest.Version) == "" {
			lastErr = fmt.Errorf("manifest from %q missing version", httpsecret.Address(endpoint))
			continue
		}
		if err := ValidateVersion(manifest.Version); err != nil {
			lastErr = fmt.Errorf("manifest from %q: %v", httpsecret.Address(endpoint), err)
			continue
		}
		var rawMap map[string]any
		_ = json.Unmarshal(rawBytes, &rawMap)
		// The comparator sees the release as tauri-plugin-updater's version_comparator
		// does (version, notes, date, raw manifest), and gets the same fields again at
		// download and install time.
		if err := p.acceptVersion(cmp, UpdateInfo{
			CurrentVersion: p.currentVersion,
			Version:        manifest.Version,
			Date:           manifest.PubDate,
			Body:           manifest.Notes,
			RawJSON:        rawMap,
		}); err != nil {
			return nil, nil
		}

		dlURL, shaHex, signature, err := resolvePlatformArtifact(manifest, target)
		if err != nil {
			lastErr = err
			continue
		}
		if p.requireSHA256 && strings.TrimSpace(shaHex) == "" {
			return nil, fmt.Errorf("%s: manifest for version %q missing required sha256", plugin.ErrCodeInvalidArgs, manifest.Version)
		}

		rid := p.nextRID.Add(1)
		info := UpdateInfo{
			RID:            rid,
			Available:      true,
			CurrentVersion: p.currentVersion,
			Version:        manifest.Version,
			Date:           manifest.PubDate,
			Body:           manifest.Notes,
			DownloadURL:    dlURL,
			SHA256:         strings.ToLower(strings.TrimSpace(shaHex)),
			Signature:      strings.TrimSpace(signature),
			RawJSON:        rawMap,
		}

		p.mu.Lock()
		p.pending[rid] = &pendingUpdate{info: info, comparator: cmp}
		p.mu.Unlock()

		copied := info
		return &copied, nil
	}
	if lastErr == nil {
		return nil, nil
	}
	return nil, fmt.Errorf("%s: check update failed: %w", plugin.ErrCodeInternal, lastErr)
}

// AddPending registers an externally checked update in the pending resource table
// and returns its assigned RID so built-in plugin:updater|download, install, and
// download_and_install commands can act on it.
func (p *Plugin) AddPending(info UpdateInfo) uint64 {
	if p == nil {
		return 0
	}
	rid := info.RID
	if rid == 0 {
		rid = p.nextRID.Add(1)
		info.RID = rid
	} else {
		for {
			cur := p.nextRID.Load()
			if cur >= rid || p.nextRID.CompareAndSwap(cur, rid) {
				break
			}
		}
	}
	info.Available = true
	if strings.TrimSpace(info.CurrentVersion) == "" {
		info.CurrentVersion = p.currentVersion
	}
	info.DownloadURL = strings.TrimSpace(info.DownloadURL)
	info.SHA256 = strings.ToLower(strings.TrimSpace(info.SHA256))
	info.Signature = strings.TrimSpace(info.Signature)

	p.mu.Lock()
	if p.pending == nil {
		p.pending = make(map[uint64]*pendingUpdate)
	}
	p.pending[rid] = &pendingUpdate{info: info, requireSignedVersion: true}
	p.mu.Unlock()
	return rid
}

// RegisterPending registers an externally checked update via AddPending and
// returns a copy of the registered UpdateInfo including its assigned RID.
func (p *Plugin) RegisterPending(info UpdateInfo) *UpdateInfo {
	if p == nil {
		return nil
	}
	rid := p.AddPending(info)
	if rid == 0 {
		return nil
	}
	p.mu.Lock()
	entry := p.pending[rid]
	var out UpdateInfo
	if entry != nil {
		out = entry.info
	}
	p.mu.Unlock()
	return &out
}

// CheckUpdate is a convenience wrapper around Check that returns a bound *Update
// handle carrying the configured Minisign PublicKey.
func (p *Plugin) CheckUpdate(ctx context.Context, opts CheckOptions) (*Update, error) {
	info, err := p.Check(ctx, opts)
	if err != nil || info == nil {
		return nil, err
	}
	return &Update{
		UpdateInfo: *info,
		PublicKey:  p.publicKey,
		plugin:     p,
	}, nil
}

// Download streams the update artifact for rid to disk, verifies its SHA-256 checksum
// (if specified or required), and reports progress via onEvent, configured ProgressCallback,
// and core.App events.
func (p *Plugin) Download(ctx context.Context, rid uint64, headers map[string]string, onEvent ProgressCallback) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	entry, original, err := p.getPending(rid)
	if err != nil {
		return "", err
	}
	// Re-check the version: a pending update may come from AddPending rather than
	// Check, and an older release with a valid signature must not be installable.
	if err := p.acceptVersion(entry.comparator, entry.info); err != nil {
		return "", err
	}
	if entry.info.DownloadURL == "" {
		return "", fmt.Errorf("%s: update %d has empty download URL", plugin.ErrCodeInvalidArgs, rid)
	}
	if p.requireSHA256 && entry.info.SHA256 == "" {
		return "", fmt.Errorf("%s: update %d missing required sha256 digest", plugin.ErrCodeInvalidArgs, rid)
	}
	pubKey := firstNonEmpty(entry.publicKeyOverride, p.publicKey)
	if pubKey == "" && !p.allowUnsigned {
		return "", fmt.Errorf("%s: no updater public key configured (plugins.updater.pubkey); refusing to download an update that cannot be signature-verified", ErrCodeSignatureInvalid)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, entry.info.DownloadURL, nil)
	if err != nil {
		return "", fmt.Errorf("%s: build download request: %w", plugin.ErrCodeInternal, httpsecret.Error(err))
	}
	p.applyHeaders(req, headers)

	resp, err := httpsecret.Client(p.httpClient).Do(req)
	if err != nil {
		return "", fmt.Errorf("%s: download request failed: %w", plugin.ErrCodeInternal, httpsecret.Error(err))
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("%s: download returned HTTP %d", plugin.ErrCodeInternal, resp.StatusCode)
	}

	dir := p.downloadDir
	if dir == "" {
		dir = os.TempDir()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("%s: create download dir: %w", plugin.ErrCodeInternal, err)
	}

	tmpFile, err := os.CreateTemp(dir, "gouri-update-*")
	if err != nil {
		return "", fmt.Errorf("%s: create temp artifact: %w", plugin.ErrCodeInternal, err)
	}
	artifactPath := tmpFile.Name()
	keepArtifact := false
	defer func() {
		_ = tmpFile.Close()
		if !keepArtifact {
			_ = os.Remove(artifactPath)
		}
	}()

	contentLen := resp.ContentLength
	if contentLen < 0 {
		contentLen = 0
	}
	p.emitProgress(onEvent, DownloadEvent{
		Event: "Started",
		Data:  &DownloadEventData{ContentLength: contentLen},
	})

	hasher := sha256.New()
	buf := make([]byte, 32*1024)
	var downloaded int64
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, wErr := tmpFile.Write(buf[:n]); wErr != nil {
				return "", fmt.Errorf("%s: write artifact: %w", plugin.ErrCodeInternal, wErr)
			}
			_, _ = hasher.Write(buf[:n])
			downloaded += int64(n)
			p.emitProgress(onEvent, DownloadEvent{
				Event: "Progress",
				Data: &DownloadEventData{
					ChunkLength:   n,
					Downloaded:    downloaded,
					ContentLength: contentLen,
				},
			})
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			return "", fmt.Errorf("%s: read download stream: %w", plugin.ErrCodeInternal, readErr)
		}
	}

	if err := tmpFile.Close(); err != nil {
		return "", fmt.Errorf("%s: close temp artifact: %w", plugin.ErrCodeInternal, err)
	}

	actualSHA := hex.EncodeToString(hasher.Sum(nil))
	if expected := strings.ToLower(strings.TrimSpace(entry.info.SHA256)); expected != "" {
		if actualSHA != expected {
			return "", fmt.Errorf("%s: expected sha256 %s, got %s", ErrCodeChecksumMismatch, expected, actualSHA)
		}
	}

	if pubKey != "" {
		if strings.TrimSpace(entry.info.Signature) == "" {
			return "", fmt.Errorf("%s: update %q missing required minisign signature", ErrCodeSignatureInvalid, entry.info.Version)
		}
		if err := VerifyMinisignFile(pubKey, artifactPath, entry.info.Signature); err != nil {
			return "", err
		}
		// The trusted comment is covered by the global signature checked above, so only
		// now may its version be trusted.
		if err := verifySignedVersion(entry.info.Signature, entry.info.Version, p.requireSignedVersion || entry.requireSignedVersion); err != nil {
			return "", err
		}
	}

	p.mu.Lock()
	if p.pending[rid] != original {
		p.mu.Unlock()
		return "", fmt.Errorf("%s: update resource %d closed during download", plugin.ErrCodeNotFound, rid)
	}
	if original.artifactPath != "" && original.artifactPath != artifactPath {
		_ = os.Remove(original.artifactPath)
	}
	original.artifactPath = artifactPath
	original.downloaded = true
	original.verified = pubKey != ""
	keepArtifact = true
	p.mu.Unlock()

	p.emitProgress(onEvent, DownloadEvent{Event: "Finished"})
	return artifactPath, nil
}

// Install executes the configured InstallerFunc on the downloaded artifact for rid.
func (p *Plugin) Install(ctx context.Context, rid uint64) error {
	return p.install(ctx, rid, nil)
}

func (p *Plugin) install(ctx context.Context, rid uint64, restartAfterInstall *bool) error {
	if ctx == nil {
		ctx = context.Background()
	}
	p.mu.Lock()
	entry, ok := p.pending[rid]
	if !ok {
		p.mu.Unlock()
		return fmt.Errorf("%s: update resource %d not found", plugin.ErrCodeNotFound, rid)
	}
	artifactPath := entry.artifactPath
	downloaded := entry.downloaded
	cmp := entry.comparator
	verified := entry.verified
	info := entry.info
	installer := p.installer
	ic := installContext{
		currentVersion:       p.currentVersion,
		requireSignedVersion: p.requireSignedVersion || entry.requireSignedVersion,
		restartAfterInstall:  restartAfterInstall == nil || *restartAfterInstall,
	}
	if verified {
		ic.publicKey = firstNonEmpty(entry.publicKeyOverride, p.publicKey)
	}
	p.mu.Unlock()
	ic.comparator = p.effectiveComparator(cmp)

	if !downloaded || artifactPath == "" {
		return fmt.Errorf("%s: update %d has not been downloaded yet", plugin.ErrCodeInvalidArgs, rid)
	}
	if err := p.acceptVersion(cmp, info); err != nil {
		return err
	}
	if _, err := os.Stat(artifactPath); err != nil {
		return fmt.Errorf("%s: downloaded artifact missing: %w", plugin.ErrCodeNotFound, err)
	}
	if installer == nil {
		if !verified {
			// WithoutSignatureVerification is only for embedders whose installer checks
			// authenticity itself; the built-in installers (which on Windows and Linux run
			// elevated) would install an archive nobody verified.
			return fmt.Errorf("%s: update %q was downloaded without signature verification; the built-in installer only installs signed updates (provide updater.WithInstaller that verifies the artifact)", plugin.ErrCodeUnsupported, info.Version)
		}
		installer = defaultInstallerFunc(p)
	}
	if installer == nil {
		return fmt.Errorf("%s: no update installer configured for this platform (use updater.WithInstaller)", plugin.ErrCodeUnsupported)
	}
	// NewBundleInstaller verifies the artifact again with the download's key and rules.
	if err := installer(context.WithValue(ctx, installContextKey{}, ic), artifactPath, info); err != nil {
		return fmt.Errorf("%s: install update %q: %w", plugin.ErrCodeInternal, info.Version, err)
	}

	p.mu.Lock()
	if cur, exists := p.pending[rid]; exists {
		cur.installed = true
	}
	p.mu.Unlock()
	return nil
}

// defaultInstallerFunc is (*Plugin).defaultInstaller; tests replace it.
var defaultInstallerFunc = (*Plugin).defaultInstaller

// defaultInstaller mirrors tauri-plugin-updater's per-platform install: on macOS the
// running .app bundle is replaced in place (the app relaunches via process.relaunch());
// on Windows the NSIS or MSI installer runs and the app exits; on Linux the AppImage is
// replaced or the .deb/.rpm installed. Without one Install reports ERR_UNSUPPORTED.
func (p *Plugin) defaultInstaller() InstallerFunc {
	if runtime.GOOS != "darwin" {
		return platformInstaller(p)
	}
	bundle := CurrentAppBundlePath()
	if bundle == "" {
		return nil
	}
	return NewBundleInstaller(bundle, false)
}

// DownloadAndInstall performs Download followed by Install for rid.
func (p *Plugin) DownloadAndInstall(ctx context.Context, rid uint64, headers map[string]string, onEvent ProgressCallback) error {
	return p.downloadAndInstall(ctx, rid, headers, onEvent, nil)
}

func (p *Plugin) downloadAndInstall(ctx context.Context, rid uint64, headers map[string]string, onEvent ProgressCallback, restartAfterInstall *bool) error {
	if _, err := p.Download(ctx, rid, headers, onEvent); err != nil {
		return err
	}
	return p.install(ctx, rid, restartAfterInstall)
}

// Close releases the pending update resource for rid and removes any temporary downloaded file.
func (p *Plugin) Close(rid uint64) error {
	p.mu.Lock()
	entry, ok := p.pending[rid]
	if ok {
		delete(p.pending, rid)
	}
	p.mu.Unlock()
	if !ok {
		return nil
	}
	if entry.artifactPath != "" {
		_ = os.Remove(entry.artifactPath)
	}
	return nil
}

// CloseAll removes all pending update resources and their temporary download files.
func (p *Plugin) CloseAll() {
	p.mu.Lock()
	entries := p.pending
	p.pending = make(map[uint64]*pendingUpdate)
	p.mu.Unlock()
	for _, entry := range entries {
		if entry != nil && entry.artifactPath != "" {
			_ = os.Remove(entry.artifactPath)
		}
	}
}

// ArtifactPath returns the staged file path for a downloaded update resource, if any.
func (p *Plugin) ArtifactPath(rid uint64) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if entry, ok := p.pending[rid]; ok {
		return entry.artifactPath
	}
	return ""
}

// Download reads the copy and uses the original only under the lock to publish the file.
func (p *Plugin) getPending(rid uint64) (pendingUpdate, *pendingUpdate, error) {
	if rid == 0 {
		return pendingUpdate{}, nil, fmt.Errorf("%s: rid must be positive", plugin.ErrCodeInvalidArgs)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	entry := p.pending[rid]
	if entry == nil {
		return pendingUpdate{}, nil, fmt.Errorf("%s: update resource %d not found", plugin.ErrCodeNotFound, rid)
	}
	return *entry, entry, nil
}

// errNoUpdate reports that an endpoint answered 204 No Content, which means the
// running version is current and the check ends without trying other endpoints.
var errNoUpdate = errors.New("update endpoint returned 204 No Content")

func (p *Plugin) fetchManifest(ctx context.Context, endpoint string, extraHeaders map[string]string) ([]byte, Manifest, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, Manifest{}, httpsecret.Error(err)
	}
	req.Header.Set("Accept", "application/json")
	p.applyHeaders(req, extraHeaders)

	resp, err := httpsecret.Client(p.httpClient).Do(req)
	if err != nil {
		return nil, Manifest{}, httpsecret.Error(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNoContent {
		return nil, Manifest{}, errNoUpdate
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, Manifest{}, fmt.Errorf("endpoint %q returned HTTP %d", httpsecret.Address(endpoint), resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return nil, Manifest{}, err
	}
	var m Manifest
	if err := json.Unmarshal(body, &m); err != nil {
		return nil, Manifest{}, fmt.Errorf("parse manifest from %q: %w", httpsecret.Address(endpoint), err)
	}
	return body, m, nil
}

func (p *Plugin) applyHeaders(req *http.Request, extra map[string]string) {
	for k, v := range p.headers {
		req.Header.Set(k, v)
	}
	for k, v := range extra {
		req.Header.Set(k, v)
	}
}

func (p *Plugin) emitProgress(callCb ProgressCallback, ev DownloadEvent) {
	if callCb != nil {
		func() {
			defer func() { _ = recover() }()
			callCb(ev)
		}()
	}
	if p.progressCb != nil {
		func() {
			defer func() { _ = recover() }()
			p.progressCb(ev)
		}()
	}
	p.mu.Lock()
	app := p.app
	p.mu.Unlock()
	if app != nil {
		_ = app.Emit(EventDownloadProgress, ev)
	}
}

type ridArgs struct {
	RID                 uint64                      `json:"rid"`
	Headers             map[string]string           `json:"headers,omitempty"`
	OnEvent             *ipc.Channel[DownloadEvent] `json:"onEvent,omitempty"`
	RestartAfterInstall *bool                       `json:"restartAfterInstall,omitempty"`
}

func (p *Plugin) handleCheck(ctx context.Context, payload json.RawMessage) (any, error) {
	var opts CheckOptions
	if trimmed := bytes.TrimSpace(payload); len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		if err := json.Unmarshal(trimmed, &opts); err != nil {
			return nil, fmt.Errorf("%s: updater check options: %v", plugin.ErrCodeInvalidArgs, err)
		}
	}
	info, err := p.Check(ctx, opts)
	if err != nil {
		return nil, err
	}
	if info == nil {
		return nil, nil
	}
	return info, nil
}

// buildChannelCallback binds the onEvent channel and returns the progress
// callback plus a close function that sends Tauri's end-of-channel message
// (the Rust side drops the channel when the command finishes).
func (p *Plugin) buildChannelCallback(ctx context.Context, ch *ipc.Channel[DownloadEvent]) (ProgressCallback, func()) {
	if ch == nil || ch.ID() == 0 || p.channelResolver == nil {
		return nil, func() {}
	}
	sender := p.channelResolver(ctx)
	if sender == nil {
		return nil, func() {}
	}
	ch.Bind(sender)
	return func(ev DownloadEvent) {
			_ = ch.Send(ev)
		}, func() {
			if err := ch.Close(); err != nil {
				slog.Warn("updater_channel_close_failed", "channel", ch.ID(), "error", err.Error())
			}
		}
}

func (p *Plugin) handleDownload(ctx context.Context, payload json.RawMessage) (any, error) {
	var args ridArgs
	if err := decodeRequiredJSON(payload, &args, "updater download"); err != nil {
		return nil, err
	}
	cb, closeChannel := p.buildChannelCallback(ctx, args.OnEvent)
	defer closeChannel()
	artifactPath, err := p.Download(ctx, args.RID, args.Headers, cb)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"rid":  args.RID,
		"path": filepath.Clean(artifactPath),
	}, nil
}

func (p *Plugin) handleInstall(ctx context.Context, payload json.RawMessage) (any, error) {
	var args ridArgs
	if err := decodeRequiredJSON(payload, &args, "updater install"); err != nil {
		return nil, err
	}
	if err := p.install(ctx, args.RID, args.RestartAfterInstall); err != nil {
		return nil, err
	}
	return nil, nil
}

func (p *Plugin) handleDownloadAndInstall(ctx context.Context, payload json.RawMessage) (any, error) {
	var args ridArgs
	if err := decodeRequiredJSON(payload, &args, "updater download_and_install"); err != nil {
		return nil, err
	}
	cb, closeChannel := p.buildChannelCallback(ctx, args.OnEvent)
	defer closeChannel()
	if err := p.downloadAndInstall(ctx, args.RID, args.Headers, cb, args.RestartAfterInstall); err != nil {
		return nil, err
	}
	return nil, nil
}

func (p *Plugin) handleClose(_ context.Context, payload json.RawMessage) (any, error) {
	var args ridArgs
	if err := decodeRequiredJSON(payload, &args, "updater close"); err != nil {
		return nil, err
	}
	if err := p.Close(args.RID); err != nil {
		return nil, err
	}
	return nil, nil
}

func decodeRequiredJSON(payload json.RawMessage, dst any, label string) error {
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return fmt.Errorf("%s: %s requires arguments", plugin.ErrCodeInvalidArgs, label)
	}
	if err := json.Unmarshal(trimmed, dst); err != nil {
		return fmt.Errorf("%s: %s options: %v", plugin.ErrCodeInvalidArgs, label, err)
	}
	return nil
}

// DefaultTarget returns the Tauri-compatible platform target key for the current OS/arch
// (e.g., "darwin-aarch64", "darwin-x86_64", "linux-x86_64", "windows-x86_64").
func DefaultTarget() string {
	arch := runtime.GOARCH
	switch arch {
	case "amd64":
		arch = "x86_64"
	case "arm64":
		arch = "aarch64"
	case "386":
		arch = "i686"
	}
	return runtime.GOOS + "-" + arch
}

func resolvePlatformArtifact(m Manifest, overrideTarget string) (url string, shaHex string, signature string, err error) {
	if len(m.Platforms) > 0 {
		candidates := []string{}
		if overrideTarget != "" {
			candidates = append(candidates, overrideTarget)
		} else {
			key := DefaultTarget()
			if name := bundletype.Name(); name != "" {
				candidates = append(candidates, key+"-"+name)
			} else if runtime.GOOS == "linux" {
				// Gouri lists the AppImage under the plain key too. Outside an
				// AppImage, prefer the deb only when no rpm competes with it.
				if os.Getenv("APPIMAGE") != "" {
					candidates = append(candidates, key+"-appimage")
				} else if m.Platforms[key+"-appimage"].URL != "" && m.Platforms[key+"-rpm"].URL == "" {
					candidates = append(candidates, key+"-deb")
				}
			}
			candidates = append(candidates, key, runtime.GOOS+"-"+runtime.GOARCH, runtime.GOOS)
		}
		for _, key := range candidates {
			if art, ok := m.Platforms[key]; ok && strings.TrimSpace(art.URL) != "" {
				return strings.TrimSpace(art.URL), strings.TrimSpace(art.SHA256), firstNonEmpty(art.Signature, m.Signature), nil
			}
		}
	}
	if strings.TrimSpace(m.URL) != "" {
		return strings.TrimSpace(m.URL), strings.TrimSpace(m.SHA256), strings.TrimSpace(m.Signature), nil
	}
	return "", "", "", fmt.Errorf("manifest version %q has no download URL for target %q", m.Version, firstNonEmpty(overrideTarget, DefaultTarget()))
}

func expandEndpointTemplate(endpoint, overrideTarget, currentVersion string) string {
	if !strings.Contains(endpoint, "{{") {
		return endpoint
	}
	fullTarget := firstNonEmpty(overrideTarget, DefaultTarget())
	targetOS, targetArch, ok := strings.Cut(fullTarget, "-")
	if !ok {
		targetOS = runtime.GOOS
		_, targetArch, _ = strings.Cut(DefaultTarget(), "-")
	}
	r := strings.NewReplacer(
		"{{target}}", targetOS,
		"{{arch}}", targetArch,
		"{{current_version}}", strings.TrimSpace(currentVersion),
	)
	return r.Replace(endpoint)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// CompareVersions compares two semantic version strings (with optional leading "v").
// Returns -1 if a < b, 0 if a == b, and +1 if a > b.
func CompareVersions(a, b string) int {
	pa := parseSemver(a)
	pb := parseSemver(b)
	for i := 0; i < 3; i++ {
		if pa.core[i] < pb.core[i] {
			return -1
		}
		if pa.core[i] > pb.core[i] {
			return 1
		}
	}
	// Release > prerelease when core versions match.
	switch {
	case pa.pre == "" && pb.pre == "":
		return 0
	case pa.pre == "" && pb.pre != "":
		return 1
	case pa.pre != "" && pb.pre == "":
		return -1
	default:
		return comparePreRelease(pa.pre, pb.pre)
	}
}

type semverParts struct {
	core [3]int
	pre  string
}

func parseSemver(raw string) semverParts {
	s := strings.TrimSpace(raw)
	s = trimVersionPrefix(s)
	if idx := strings.IndexByte(s, '+'); idx >= 0 {
		s = s[:idx]
	}
	var out semverParts
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		out.pre = s[idx+1:]
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	for i := 0; i < 3 && i < len(parts); i++ {
		if n, err := strconv.Atoi(parts[i]); err == nil && n >= 0 {
			out.core[i] = n
		}
	}
	return out
}

func comparePreRelease(a, b string) int {
	pa := strings.Split(a, ".")
	pb := strings.Split(b, ".")
	n := len(pa)
	if len(pb) < n {
		n = len(pb)
	}
	for i := 0; i < n; i++ {
		if pa[i] == pb[i] {
			continue
		}
		// Numeric identifiers come first and can be larger than an int.
		an, bn := isNumericIdentifier(pa[i]), isNumericIdentifier(pb[i])
		switch {
		case an && !bn:
			return -1
		case !an && bn:
			return 1
		case an && len(pa[i]) < len(pb[i]):
			return -1
		case an && len(pa[i]) > len(pb[i]):
			return 1
		}
		return strings.Compare(pa[i], pb[i])
	}
	if len(pa) < len(pb) {
		return -1
	}
	if len(pa) > len(pb) {
		return 1
	}
	return 0
}
