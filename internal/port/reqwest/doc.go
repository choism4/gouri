// Copyright (c) 2016-2025 Sean McArthur
// SPDX-License-Identifier: MIT OR Apache-2.0

// Package reqwest translates what the plugins see of reqwest 0.13.5: which proxy a request takes, how it follows
// redirects, what it sends by itself and the texts of its errors. net/http does the rest.
//
// The proxies are translated from hyper-util 0.1.22, src/client/proxy, and the redirects from tower-http 0.6.11,
// src/follow_redirect/mod.rs, with the policy of reqwest.
package reqwest
