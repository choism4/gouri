//go:build !darwin && !windows

package main

import (
	"errors"
	"image"
)

var errPlatform = errors.New("the parity runner supports macOS and Windows")

type probe struct{}

func (a *app) prepareLaunch() []string                       { return nil }
func (a *app) closeNative()                                  {}
func (a *app) nativeState() (*nativeState, error)            { return nil, errPlatform }
func (a *app) watchNative(func(nativeEvent)) (func(), error) { return nil, errPlatform }
func (a *app) trayPoint() (point, error)                     { return point{}, errPlatform }
func captureScreen(string) (image.Image, error)              { return nil, errPlatform }
func prepareMachine() error                                  { return errPlatform }
func setClipboard(string) error                              { return errPlatform }
func setClipboardImage() error                               { return errPlatform }
func readClipboard() (map[string][]byte, error)              { return nil, errPlatform }
