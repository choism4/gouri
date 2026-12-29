// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-upload 2.5.0, src/lib.rs.

// Package tauripluginupload translates tauri-plugin-upload 2.5.0. Its requests are those of reqwest 0.12 without HTTP/2.
package tauripluginupload

import (
	"bufio"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"syscall"

	porthttp "github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/plugincommand"
	"github.com/choism4/gouri/internal/port/reqwest"
	"github.com/choism4/gouri/internal/port/rustio"
	"github.com/choism4/gouri/internal/port/semver"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauriutils/html2"
	"github.com/choism4/gouri/internal/port/url"
)

//go:embed api-iife.js
var globalAPI string

// httpMethod is HttpMethod.
type httpMethod string

func (m *httpMethod) UnmarshalJSON(data []byte) error {
	return plugincommand.DecodeUnit(data, (*string)(m), http.MethodPost, http.MethodPut, http.MethodPatch)
}

// httpErrorCode is Error::HttpErrorCode.
type httpErrorCode struct {
	status int
	body   string
}

func (e httpErrorCode) Error() string {
	return fmt.Sprintf("request failed with status code %d: %s", e.status, e.body)
}

type uploadAPI struct {
	textHeaders              porthttp.TextHeaderParser
	noSpeed, noProgressTotal bool
	getOnly, postOnly        bool
	runningTotal             bool
}

func apiForVersion(version string) uploadAPI {
	v, err := semver.ParseVersion(version)
	if err != nil || v.Major != 2 {
		return uploadAPI{}
	}
	return uploadAPI{
		noSpeed:         v.Minor == 0,
		noProgressTotal: v.Minor < 2,
		getOnly:         v.Minor < 2 || v.Minor == 2 && v.Patch == 0,
		postOnly:        v.Minor < 4,
		runningTotal:    v.Minor < 3 || v.Minor == 3 && v.Patch == 0,
	}
}

func apiForCall(c *plugincommand.Call) uploadAPI {
	if c.App == nil {
		return uploadAPI{}
	}
	api := apiForVersion(c.App.PluginVersion("upload"))
	api.textHeaders = porthttp.TextHeadersForVersion(c.App.PluginDependencyVersion("upload", "reqwest/http"))
	return api
}

// progressPayload is ProgressPayload.
type progressPayload struct {
	Progress      uint64 `json:"progress"`
	ProgressTotal uint64 `json:"progressTotal"`
	Total         uint64 `json:"total"`
	TransferSpeed uint64 `json:"transferSpeed"`
}

// progress sends the events of one transfer.
type progress struct {
	channel ipc.Channel
	stats   *transferStats
	total   uint64
	api     uploadAPI
	upload  bool
}

func (p progress) chunk(n int) {
	p.stats.recordChunkTransfer(uint64(n))
	total := p.total
	if p.upload && p.api.runningTotal {
		// Before 2.3.1 ReadProgressStream supplied the bytes read so far.
		// Downloads have always reported the HTTP Content-Length.
		total = p.stats.totalTransferred
	}
	switch {
	case p.api.noSpeed:
		_ = p.channel.SendValue(struct {
			Progress uint64 `json:"progress"`
			Total    uint64 `json:"total"`
		}{uint64(n), total})
	case p.api.noProgressTotal:
		_ = p.channel.SendValue(struct {
			Progress      uint64 `json:"progress"`
			Total         uint64 `json:"total"`
			TransferSpeed uint64 `json:"transferSpeed"`
		}{uint64(n), total, p.stats.transferSpeed})
	default:
		_ = p.channel.SendValue(progressPayload{uint64(n), p.stats.totalTransferred, total, p.stats.transferSpeed})
	}
}

// Init is init.
func Init() *tauri.Plugin {
	return &tauri.Plugin{
		Name:      "upload",
		GlobalAPI: globalAPI,
		ExtendAPI: plugincommand.Handler(map[string]plugincommand.Command{"download": download, "upload": upload}),
	}
}

// send is RequestBuilder::send. The headers are added to those of r.
func (a uploadAPI) send(r reqwest.Request, address string, headers map[string]string) (*reqwest.Response, error) {
	u, err := url.Parse(address)
	if err != nil {
		return nil, &reqwest.Error{Kind: reqwest.Builder, Cause: err}
	}
	r.URL, r.Header = u, http.Header{}
	for name, value := range headers {
		key, err := porthttp.ParseHeaderName(name)
		if err != nil {
			return nil, &reqwest.Error{Kind: reqwest.Builder, Cause: err}
		}
		content, err := a.textHeaders.Parse(value)
		if err != nil {
			return nil, &reqwest.Error{Kind: reqwest.Builder, Cause: err}
		}
		r.Header.Add(key.String(), string(content.Bytes()))
	}
	response, err := new(reqwest.Client).Do(context.Background(), r)
	if err != nil {
		return nil, err
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		defer response.Body.Close()
		body, err := text(response)
		if err != nil {
			body = ""
		}
		return nil, httpErrorCode{response.StatusCode, body}
	}
	return response, nil
}

// text is Response::text without the feature charset.
func text(r *reqwest.Response) (string, error) {
	data, err := io.ReadAll(r.Body)
	if err != nil {
		return "", &reqwest.Error{Kind: reqwest.Decode, Cause: err}
	}
	return html2.FromUTF8Lossy(data), nil
}

func download(c *plugincommand.Call) (any, error) {
	var address, filePath string
	var headers map[string]string
	var body *string
	var onProgress ipc.Channel
	api := apiForCall(c)
	args := []any{"url", &address, "filePath", &filePath, "headers", &headers}
	if !api.getOnly {
		args = append(args, "body", &body)
	}
	if err := c.Args(append(args, "onProgress", &onProgress)...); err != nil {
		return nil, err
	}
	defer onProgress.Close()
	r := reqwest.Request{Method: http.MethodGet}
	if body != nil {
		r.Method, r.Body = http.MethodPost, []byte(*body)
	}
	response, err := api.send(r, address, headers)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	file, err := os.Create(filePath)
	if err != nil {
		return nil, rustio.Error(err)
	}
	defer file.Close()
	out := bufio.NewWriterSize(file, 8<<10)
	p := progress{channel: onProgress, stats: startTransfer(), total: uint64(max(response.ContentLength, 0)), api: api}
	var chunk []byte
	for {
		chunk, err = response.ReadChunk(chunk)
		if err == nil {
			if _, err := out.Write(chunk); err != nil {
				return nil, rustio.Error(err)
			}
			p.chunk(len(chunk))
			continue
		}
		if err == io.EOF {
			break
		}
		return nil, &reqwest.Error{Kind: reqwest.Decode, Cause: err}
	}
	return nil, rustio.Error(out.Flush())
}

func upload(c *plugincommand.Call) (any, error) {
	var address, filePath string
	var headers map[string]string
	var method *httpMethod
	var onProgress ipc.Channel
	api := apiForCall(c)
	args := []any{"url", &address, "filePath", &filePath, "headers", &headers}
	if !api.postOnly {
		args = append(args, "method", &method)
	}
	if err := c.Args(append(args, "onProgress", &onProgress)...); err != nil {
		return nil, err
	}
	defer onProgress.Close()
	// Read the file
	file, err := os.Open(filePath)
	if err != nil {
		return nil, rustio.Error(err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, rustio.Error(err)
	}
	if info.IsDir() && runtime.GOOS == "windows" { // Rust cannot open a folder there
		return nil, rustio.Error(syscall.Errno(5))
	}
	size := info.Size()
	p := progress{channel: onProgress, stats: startTransfer(), total: uint64(size), api: api, upload: true}
	r := reqwest.Request{Method: http.MethodPost, Stream: &fileBody{file, p}, Length: size}
	if method != nil {
		r.Method = string(*method)
	}
	response, err := api.send(r, address, headers)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	return text(response)
}

// fileBody is file_to_body: it reads a file as FramedRead does and says how far it is.
type fileBody struct {
	file     *os.File
	progress progress
}

func (b *fileBody) Read(p []byte) (int, error) {
	n, err := b.file.Read(p[:min(len(p), 8<<10)])
	if n > 0 {
		b.progress.chunk(n)
	}
	if err != nil && !errors.Is(err, io.EOF) {
		err = rustio.Error(err)
	}
	return n, err
}
