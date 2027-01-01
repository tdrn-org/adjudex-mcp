/*
 * Copyright (c) 2026-2027 Holger de Carne
 * SPDX-License-Identifier: Apache-2.0
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package config

import "github.com/tdrn-org/go-config-toml"

type NotifyConfig struct {
	Enabled    bool                   `toml:"enabled"`
	WebhookURL config.URLSpec         `toml:"webhook_url"`
	Timeout    config.DurationSpec    `toml:"timeout"`
	Alert      NotifyAlertConfig      `toml:"alert"`
	QuoteError NotifyQuoteErrorConfig `toml:"quote_error"`
}

type NotifyAlertConfig struct {
	Payload string `toml:"payload"`
	Prefix  string `toml:"prefix"`
}

// NotifyQuoteErrorConfig configures the notification sent when quote queries start
// failing or recover. The payload is rendered as a Go template with a leading
// state branch (alert versus resolved) followed by one entry per error group.
type NotifyQuoteErrorConfig struct {
	Payload      string              `toml:"payload"`
	Prefix       string              `toml:"prefix"`
	PendingGrace config.DurationSpec `toml:"pending_grace"`
	ErrorGrace   config.DurationSpec `toml:"error_grace"`
	ListingsMax  int                 `toml:"listings_max"`
}
