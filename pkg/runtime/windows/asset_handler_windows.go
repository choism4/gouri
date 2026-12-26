package windows

import (
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// AssetProviderSchemeHandler adapts a core.AssetProvider into a Windows SchemeHandler.
type AssetProviderSchemeHandler struct {
	Provider core.AssetProvider
	CSP      string
}

// StartURLSchemeTask implements SchemeHandler.
func (h *AssetProviderSchemeHandler) StartURLSchemeTask(task SchemeTask) {
	if task == nil {
		return
	}
	resp := BuildAssetResponseWithCSP(h.Provider, task.Method(), task.URL(), task.Headers(), h.CSP)
	headers := task.Headers()
	_ = task.Respond(resp.StatusCode, ipc.AllowAppReader(SchemeTaskContext(task), headers, resp.Headers), resp.Body)
}

// StopURLSchemeTask implements SchemeHandler.
func (h *AssetProviderSchemeHandler) StopURLSchemeTask(SchemeTask) {}
