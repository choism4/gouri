//go:build windows

package windows

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	syswv2 "github.com/choism4/gouri/internal/port/sys/webview2"
	syswin32 "github.com/choism4/gouri/internal/port/sys/win32"
)

func (a *App) ensureWebView2EnvironmentOnMain(cb func(env *ICoreWebView2Environment, err error)) {
	a.envMu.Lock()
	if a.env != nil {
		env := a.env
		a.envMu.Unlock()
		cb(env, nil)
		return
	}
	if a.envErr != nil {
		err := a.envErr
		a.envMu.Unlock()
		cb(nil, err)
		return
	}
	a.envWaiters = append(a.envWaiters, cb)
	if a.envCreating {
		a.envMu.Unlock()
		return
	}
	a.envCreating = true
	a.envMu.Unlock()

	loader, err := syswv2.LoadWebView2Loader()
	if err != nil {
		a.finishWebView2Environment(nil, err)
		return
	}

	userDataDir, err := a.resolveUserDataFolder()
	if err != nil {
		a.finishWebView2Environment(nil, err)
		return
	}

	a.mu.RLock()
	browserDir := a.browserExecutableFolder
	schemes := make([]string, 0, len(a.schemeHandlers))
	for s := range a.schemeHandlers {
		schemes = append(schemes, s)
	}
	a.mu.RUnlock()

	envOpts := syswv2.NewEnvOptionsCOM(schemes, DefaultWebView2BrowserArguments, loader.TargetCompatibleVersion())
	envOptsEntry := syswv2.LookupEnvOptionsPrimary(envOpts)
	defer syswin32.ComRelease(syswin32.PtrFromUintptr(envOpts))

	handler := syswv2.NewEnvCompletedHandler(func(hr uintptr, env *ICoreWebView2Environment) {
		if !SucceededHRESULT(hr) || env == nil {
			a.finishWebView2Environment(nil, fmt.Errorf("windows: WebView2 environment creation failed: HRESULT 0x%08x", uint32(hr)))
			return
		}
		if a.traceLifecycle() {
			var schemeQueries, schemeNameCalls, hasAuthorityCalls int32
			if envOptsEntry != nil {
				schemeQueries = envOptsEntry.CustomSchemeQueries.Load()
				for _, regPtr := range envOptsEntry.SchemeRegistrations {
					if reg := syswv2.LookupCustomScheme(regPtr); reg != nil {
						schemeNameCalls += reg.SchemeNameCalls.Load()
						hasAuthorityCalls += reg.HasAuthorityCalls.Load()
					}
				}
			}
			a.logger.Info("webview2_env_ready",
				"loader", loader.DLLPath,
				"isInternal", loader.IsInternal,
				"targetVersion", loader.TargetCompatibleVersion(),
				"customSchemeQueries", schemeQueries,
				"schemeNameCalls", schemeNameCalls,
				"hasAuthorityCalls", hasAuthorityCalls,
			)
		}
		env.AddRef()
		a.finishWebView2Environment(env, nil)
	})
	defer syswin32.ComRelease(syswin32.PtrFromUintptr(handler))

	if err := loader.CreateEnvironmentWithOptions(browserDir, userDataDir, envOpts, handler); err != nil {
		a.finishWebView2Environment(nil, err)
	}
}

func (a *App) finishWebView2Environment(env *ICoreWebView2Environment, err error) {
	a.envMu.Lock()
	a.envCreating = false
	if err != nil {
		a.envErr = err
	} else {
		a.env = env
	}
	waiters := a.envWaiters
	a.envWaiters = nil
	a.envMu.Unlock()

	if err != nil {
		a.logger.Error("webview2_environment_failed", "error", err.Error())
		if a.smokeTest {
			a.setRunErr(err)
			a.Quit()
		}
	}

	for _, w := range waiters {
		w(env, err)
	}
}

func (a *App) resolveUserDataFolder() (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.userDataFolder != "" {
		if err := os.MkdirAll(a.userDataFolder, 0o755); err != nil {
			return "", fmt.Errorf("create WebView2 userDataFolder %q: %w", a.userDataFolder, err)
		}
		return a.userDataFolder, nil
	}

	if a.smokeTest {
		if a.tempUserDataFolder == "" {
			dir, err := os.MkdirTemp("", "gouri-wv2-smoke-*")
			if err != nil {
				return "", fmt.Errorf("create temp WebView2 userDataFolder: %w", err)
			}
			a.tempUserDataFolder = dir
		}
		return a.tempUserDataFolder, nil
	}

	baseDir, err := os.UserCacheDir()
	if err != nil || strings.TrimSpace(baseDir) == "" {
		baseDir = os.TempDir()
	}
	appID := strings.TrimSpace(a.cfg.Identifier)
	if appID == "" {
		appID = strings.TrimSpace(a.cfg.ProductName)
	}
	if appID == "" {
		appID = "gouri-app"
	}
	safeID := sanitizeFolderToken(appID)
	dir := filepath.Join(baseDir, "Gouri", safeID, "WebView2")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create WebView2 userDataFolder %q: %w", dir, err)
	}
	a.userDataFolder = dir
	return dir, nil
}

func sanitizeFolderToken(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	res := strings.Trim(b.String(), "._")
	if res == "" {
		return "gouri-app"
	}
	return res
}
