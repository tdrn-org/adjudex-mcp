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

package notification

import (
	"context"

	"github.com/tdrn-org/adjudex-mcp/config"
	"github.com/tdrn-org/adjudex-mcp/internal/domain"
)

type Service interface {
	NotifyAlert(ctx context.Context, alert *domain.Alert, quote *domain.Quote)
	// NotifyQuoteError reports the current quote query error state. alert is
	// true while at least one listing still fails; items then contains the
	// failing listings plus any listing that recovered since the last report.
	NotifyQuoteError(ctx context.Context, alert bool, items []QuoteErrorItem)
}

func NewService(cfg *config.NotifyConfig) (Service, error) {
	if !cfg.Enabled {
		return &noopService{}, nil
	}
	return newWebhookService(cfg)
}

type noopService struct{}

func (*noopService) NotifyAlert(ctx context.Context, alert *domain.Alert, quote *domain.Quote) {
	// noop service
}

func (*noopService) NotifyQuoteError(ctx context.Context, alert bool, items []QuoteErrorItem) {
	// noop service
}
