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

package adjudexmcp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/tdrn-org/adjudex-mcp/config"
	"github.com/tdrn-org/adjudex-mcp/internal/adapters/middleware/mcp"
	"github.com/tdrn-org/adjudex-mcp/internal/adapters/middleware/metrics"
	"github.com/tdrn-org/adjudex-mcp/internal/adapters/middleware/rest"
	"github.com/tdrn-org/adjudex-mcp/internal/data"
	"github.com/tdrn-org/adjudex-mcp/internal/data/model"
	"github.com/tdrn-org/adjudex-mcp/internal/marketdata"
	"github.com/tdrn-org/adjudex-mcp/internal/notification"
	"github.com/tdrn-org/adjudex-mcp/internal/web"
	"github.com/tdrn-org/go-database"
	"github.com/tdrn-org/go-database/memory"
	"github.com/tdrn-org/go-database/sqlite"
	"github.com/tdrn-org/go-finance"
	"github.com/tdrn-org/go-finance/demo"
	"github.com/tdrn-org/go-httpserver"
	"github.com/tdrn-org/go-jobticker"
	"github.com/tdrn-org/go-tlsconf/tlsclient"
	traceprovider "github.com/tdrn-org/go-trace/provider"
)

const serverJobTickerSchedule time.Duration = 5 * time.Minute

type Server struct {
	cfg                 *config.Config
	traceProvider       traceprovider.Provider
	dataStore           *data.Store
	httpServer          *httpserver.Instance
	baseURL             *url.URL
	metricsRecorder     *metrics.Recorder
	marketDataProvider  *marketdata.Provider
	notificationService notification.Service
	quoteErrorStates    quoteErrorStates
	jobTicker           *jobticker.SequentialQueue
	logger              *slog.Logger
}

func StartServer(ctx context.Context, cfg *config.Config) (*Server, error) {
	applyLoggingConfig(&cfg.Logging)
	// Setup early logger with configuration address (which may not be the final one).
	// We will reset the logger after listener has been created.
	earlyLogger := slog.With(slog.String("server", cfg.Server.Address))
	s := &Server{
		cfg: cfg,
		quoteErrorStates: quoteErrorStates{
			quoteErrors:         make(map[string]*quoteErrorState),
			reportedQuoteErrors: make(map[string]*quoteErrorState),
		},
		logger: earlyLogger,
	}
	startFuncs := []func(context.Context, *config.Config) error{
		s.startTracing,
		s.startStore,
		s.startHttpServer,
		s.startMetrics,
		s.startMarketdataProvider,
		s.startNotificationService,
		s.startRestAPI,
		s.startWebUI,
		s.startMCPHandler,
		s.startJobTicker,
	}
	for _, startFunc := range startFuncs {
		err := startFunc(ctx, cfg)
		if err != nil {
			defer s.Close()
			return nil, err
		}
	}
	return s, nil
}

func (s *Server) Run(ctx context.Context) error {
	s.logger.Info("serving HTTP requests...")
	err := s.httpServer.Serve()
	if !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func (s *Server) Shutdown(ctx context.Context) error {
	shutdownFuncs := []func(context.Context) error{
		s.shutdownJobTicker,
		s.shutdownHttpServer,
		s.shutdownTracing,
	}
	shutdownErrs := make([]error, 0, len(shutdownFuncs))
	for _, shutdownFunc := range shutdownFuncs {
		shutdownErrs = append(shutdownErrs, shutdownFunc(ctx))
	}
	return errors.Join(shutdownErrs...)
}

func (s *Server) Close() error {
	closeFuncs := []func() error{
		s.closeHttpServer,
		s.closeMarketDataProvider,
		s.closeStore,
	}
	closeErrs := make([]error, 0, len(closeFuncs))
	for _, closeFunc := range closeFuncs {
		closeErrs = append(closeErrs, closeFunc())
	}
	return errors.Join(closeErrs...)
}

func (s *Server) Ping(ctx context.Context) error {
	if s.httpServer == nil {
		return fmt.Errorf("server not started")
	}
	client := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: tlsclient.GetConfig(),
		},
	}
	pingURL := s.httpServer.BaseURL().JoinPath(rest.PathPing).String()
	rsp, err := client.Get(pingURL)
	if err != nil {
		return fmt.Errorf("failed to access URL: '%s' (cause: %w)", pingURL, err)
	}
	if rsp.StatusCode != http.StatusOK {
		return fmt.Errorf("failed to ping URL: '%s' (status: %s)", pingURL, rsp.Status)
	}
	return nil
}

func (s *Server) startTracing(ctx context.Context, cfg *config.Config) error {
	if !cfg.Tracing.Enabled {
		return nil
	}
	s.logger.Info("starting tracing...")
	provider, err := traceprovider.Start(ctx, &cfg.Tracing)
	if err != nil {
		return err
	}
	s.traceProvider = provider
	return nil
}

func (s *Server) shutdownTracing(ctx context.Context) error {
	if s.traceProvider == nil {
		return nil
	}
	s.logger.Info("shutting down tracing...")
	return s.traceProvider.Shutdown(ctx)
}

func (s *Server) startStore(ctx context.Context, cfg *config.Config) error {
	s.logger.Info("starting data store...", slog.String("type", string(cfg.Store.DatabaseType)))
	var databaseConfig database.Config
	switch cfg.Store.DatabaseType {
	case config.DatabaseType(memory.Type):
		databaseConfig = memory.NewConfig(model.SqliteSchemaScriptOption)
	case config.DatabaseType(sqlite.Type):
		databaseConfig = sqlite.NewConfig(cfg.Store.SQLiteConfig.File, sqlite.ModeRWC, model.SqliteSchemaScriptOption)
	default:
		return fmt.Errorf("unrecognized store type '%s'", cfg.Store.DatabaseType)
	}
	driver, err := database.Open(databaseConfig)
	if err != nil {
		return err
	}
	_, _, err = driver.UpdateSchema(ctx)
	if err != nil {
		return errors.Join(err, driver.Close())
	}
	s.dataStore = data.NewStore(databaseConfig.RedactedDSN(), driver)
	return nil
}

func (s *Server) closeStore() error {
	if s.dataStore == nil {
		return nil
	}
	s.logger.Info("closing data store")
	return s.dataStore.Close()
}

func (s *Server) startHttpServer(ctx context.Context, cfg *config.Config) error {
	s.logger.Info("starting HTTP server...", slog.String("address", cfg.Server.Address))
	httpServerOptions := httpServerOptions(&cfg.Server)
	httpServer, err := httpserver.Listen(ctx, "tcp", cfg.Server.Address, httpServerOptions...)
	if err != nil {
		return err
	}
	s.httpServer = httpServer
	if cfg.Server.PublicURL.URL != nil {
		s.baseURL = cfg.Server.PublicURL.URL
	} else {
		s.baseURL = httpServer.BaseURL()
	}
	// Replace early logger by one attributed with actual URL
	s.logger = slog.With(slog.String("baseURL", s.baseURL.String()))
	return nil
}

func (s *Server) shutdownHttpServer(ctx context.Context) error {
	if s.httpServer == nil {
		return nil
	}
	s.logger.Info("shutting down HTTP server...")
	return s.httpServer.Shutdown(ctx)
}

func (s *Server) closeHttpServer() error {
	if s.httpServer == nil {
		return nil
	}
	s.logger.Info("closing HTTP server...")
	return s.httpServer.Close()
}

func (s *Server) startMetrics(ctx context.Context, cfg *config.Config) error {
	if cfg.Metrics.Enabled {
		s.logger.Info("enabling metrics endpoint...", slog.String("path", cfg.Metrics.Path))
		registry := prometheus.NewRegistry()
		s.metricsRecorder = metrics.NewRecorder(registry)
		s.httpServer.Handle("GET "+cfg.Metrics.Path, promhttp.HandlerFor(registry, promhttp.HandlerOpts{}))
	} else {
		s.metricsRecorder = metrics.NewRecorder(nil)
	}
	return nil
}

func (s *Server) startMarketdataProvider(_ context.Context, cfg *config.Config) error {
	marketDataProvider, err := marketdata.NewProvider(&cfg.Provider)
	if err != nil {
		return err
	}
	s.marketDataProvider = marketDataProvider
	s.warnAboutDemoProviders(cfg)
	return nil
}

// warnAboutDemoProviders logs a warning when the demo provider is part of the
// active market data pipeline. The demo provider serves deterministic
// random-walk prices, so its quotes must never be mistaken for real market data.
// A misconfigured provider list otherwise degrades silently: the server starts,
// answers every request, and reports synthetic prices.
func (s *Server) warnAboutDemoProviders(cfg *config.Config) {
	if !cfg.Provider.Demo.Enabled {
		return
	}
	for _, provider := range cfg.Provider.FX.Providers {
		if string(provider.Name) == demo.Name {
			s.logger.Warn("demo provider is active for FX: exchange rates are SYNTHETIC, not real market data")
		}
	}
	for _, provider := range cfg.Provider.Listings.Providers {
		if string(provider.Name) == demo.Name {
			s.logger.Warn("demo provider is active for listings: quoted prices are SYNTHETIC, not real market data")
		}
	}
}

func (s *Server) closeMarketDataProvider() error {
	if s.marketDataProvider == nil {
		return nil
	}
	return s.marketDataProvider.Close()
}

func (s *Server) startNotificationService(_ context.Context, cfg *config.Config) error {
	notificationService, err := notification.NewService(&cfg.Notify)
	if err != nil {
		return err
	}
	s.notificationService = notificationService
	return nil
}

func (s *Server) startRestAPI(_ context.Context, _ *config.Config) error {
	runtime := &serverRuntime{server: s}
	rest.NewAPI(runtime).Mount(s.httpServer)
	return nil
}

func (s *Server) startWebUI(_ context.Context, _ *config.Config) error {
	s.httpServer.Handle("/{path...}", web.Handler())
	return nil
}

func (s *Server) startMCPHandler(_ context.Context, _ *config.Config) error {
	runtime := &serverRuntime{server: s}
	s.httpServer.Handle("/mcp", mcp.NewHandler(runtime))
	return nil
}

func (s *Server) startJobTicker(ctx context.Context, cfg *config.Config) error {
	schedule := serverJobTickerSchedule
	deadline := 4 * schedule
	jobs := []jobticker.JobFunc{
		s.queryAndSaveQuotes,
		s.evalQuoteErrors,
		s.evalAlerts,
		s.collectMetrics,
	}
	s.jobTicker = jobticker.StartSequential(ctx, schedule, deadline, jobs...)
	return nil
}

func (s *Server) shutdownJobTicker(ctx context.Context) error {
	return s.jobTicker.Shutdown(ctx)
}

type serverRuntime struct {
	server *Server
}

func (runtime *serverRuntime) BaseURL() *url.URL {
	return runtime.server.baseURL
}

func (runtime *serverRuntime) Logger() *slog.Logger {
	return runtime.server.logger
}

// DisplayCurrency is the presentation currency requests fall back to when they
// do not name one.
func (runtime *serverRuntime) DisplayCurrency() finance.Currency {
	return runtime.server.cfg.Display.Currency
}

func (runtime *serverRuntime) DataStore() *data.Store {
	return runtime.server.dataStore
}

func (runtime *serverRuntime) MetricsRecorder() *metrics.Recorder {
	return runtime.server.metricsRecorder
}

func (runtime *serverRuntime) MarketDataProvider() *marketdata.Provider {
	return runtime.server.marketDataProvider
}

func (runtime *serverRuntime) Ping(ctx context.Context) error {
	err := runtime.server.dataStore.Ping(ctx)
	if err != nil {
		runtime.server.logger.Error("data store ping failure", slog.Any("err", err))
		return err
	}
	return nil
}
