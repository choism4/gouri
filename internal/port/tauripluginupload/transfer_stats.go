// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-upload 2.5.0, src/transfer_stats.rs.

package tauripluginupload

import "time"

// transferStats is TransferStats. It counts whole milliseconds, so chunks that come faster add no time.
type transferStats struct {
	accumulatedChunkLen uint64
	accumulatedTime     uint64
	transferSpeed       uint64 // bytes per second, about
	totalTransferred    uint64
	startTime           time.Time
	granularity         uint64 // milliseconds between two values of the speed
	now                 func() time.Time
}

func startTransfer() *transferStats {
	return &transferStats{startTime: time.Now(), granularity: 500, now: time.Now}
}

// recordChunkTransfer is record_chunk_transfer.
func (s *transferStats) recordChunkTransfer(length uint64) {
	now := s.now()
	s.accumulatedTime += uint64(now.Sub(s.startTime).Milliseconds())
	s.accumulatedChunkLen += length
	s.totalTransferred += length
	if s.accumulatedTime >= s.granularity {
		s.transferSpeed = s.accumulatedChunkLen / s.accumulatedTime * 1024
		s.accumulatedChunkLen, s.accumulatedTime = 0, 0
	}
	s.startTime = now
}
