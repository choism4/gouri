package tauri

import (
	"crypto/rand"
	"encoding/json"
	"strings"

	"github.com/choism4/gouri/internal/port/tauriutils"
)

// NewEmbeddedIsolationPattern binds a compiled index to the standard isolation
// transport. Each application launch gets a new scheme and runtime key.
func NewEmbeddedIsolationPattern(html []byte, scripts, styles []string) (Pattern, error) {
	id, err := GenerateIsolationKey()
	if err != nil {
		return Pattern{}, err
	}
	keys := &IsolationKeys{AESGCMKey: make([]byte, 32)}
	if _, err = rand.Read(keys.AESGCMKey); err != nil {
		return Pattern{}, err
	}
	page := &isolationPage{html: html}
	for _, s := range scripts {
		page.hashes = append(page.hashes, tauriutils.CspHash{Kind: tauriutils.CspHashScript, Value: s})
	}
	for _, s := range styles {
		page.hashes = append(page.hashes, tauriutils.CspHash{Kind: tauriutils.CspHashStyle, Value: s})
	}
	return NewIsolationPattern("isolation-"+id, page, keys)
}

type isolationPage struct {
	html   []byte
	hashes []tauriutils.CspHash
}

type isolationProvider struct {
	*AppManager
	*isolationPage
}

func (p isolationProvider) GetAsset(key string) ([]byte, bool) {
	if key != "index.html" {
		return nil, false
	}
	return p.html, true
}

func (p isolationProvider) SetCSP(html, policy string) (string, string) {
	data, directives := p.applyCSP([]byte(html), tauriutils.Csp{IsPolicy: true, Policy: policy}, p.hashes)
	return string(data), tauriutils.Csp{DirectiveMap: directives}.String()
}

func (isolationProvider) RenderTemplate(html string, key [32]byte, origin string) (string, error) {
	// Encode the fixed-size array as a JS number array, as the runtime template expects.
	raw, err := json.Marshal(key)
	if err != nil {
		return "", err
	}
	return strings.NewReplacer(
		"__TEMPLATE_origin__", templateValue(origin),
		"__TEMPLATE_runtime_aes_gcm_key__", string(raw),
		"__RAW_process_ipc_message_fn__", script("process-ipc-message-fn"),
	).Replace(html), nil
}
