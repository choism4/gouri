//go:build !darwin && !windows

package main

func koreanIME(*hands, *undo) error { return errPlatform }
func hangulOn(*hands) error         { return errPlatform }
func candidateKey(*hands) error     { return errPlatform }
func inputSource([]string) error    { return errPlatform }
