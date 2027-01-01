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

package domain

import (
	"context"
	"time"

	"github.com/tdrn-org/go-finance"
)

// PortfolioStore defines the persistence interface for portfolios and positions.
type PortfolioStore interface {
	CreatePortfolio(ctx context.Context, portfolio *Portfolio) error
	GetPortfolio(ctx context.Context, id string) (*Portfolio, error)
	ListPortfolios(ctx context.Context) ([]Portfolio, error)
	DeletePortfolio(ctx context.Context, id string) error
	AddPosition(ctx context.Context, portfolioID string, position *Position) error
	RemovePosition(ctx context.Context, portfolioID string, positionID string) error
	UpdatePosition(ctx context.Context, portfolioID string, position *Position) error
	ListLastQuotes(ctx context.Context) ([]Quote, error)
}

// QuoteStore defines the persistence interface for quote data.
type QuoteStore interface {
	SaveQuote(ctx context.Context, quote *Quote) error
	SaveQuotes(ctx context.Context, quotes []Quote) error
	GetQuotes(ctx context.Context, listing finance.Listing, from, to time.Time) ([]Quote, error)
	GetLatestQuote(ctx context.Context, symbol finance.Listing) (*Quote, error)
}

// AlertStore defines the persistence interface for alerts.
type AlertStore interface {
	CreateAlert(ctx context.Context, a *Alert) error
	GetAlert(ctx context.Context, id string) (*Alert, error)
	ListAlerts(ctx context.Context, listing finance.Listing) ([]Alert, error)
	ListArmedAlerts(ctx context.Context) ([]Alert, error)
	UpdateAlert(ctx context.Context, a *Alert) error
	DeleteAlert(ctx context.Context, id string) error
}

// TradeStore defines the persistence interface for trades.
type TradeStore interface {
	RecordTrade(ctx context.Context, t *Trade) error
	GetTrade(ctx context.Context, id string) (*Trade, error)
	ListTrades(ctx context.Context, listing finance.Listing) ([]Trade, error)
	ListTradesByStrategy(ctx context.Context, strategyID string) ([]Trade, error)
}

// StrategyStore defines the persistence interface for strategies.
type StrategyStore interface {
	SaveStrategy(ctx context.Context, s *Strategy) error
	GetStrategy(ctx context.Context, id string) (*Strategy, error)
	ListStrategies(ctx context.Context) ([]Strategy, error)
	DeleteStrategy(ctx context.Context, id string) error
}
