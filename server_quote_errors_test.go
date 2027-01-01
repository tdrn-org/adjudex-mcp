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
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/tdrn-org/adjudex-mcp/config"
	"github.com/tdrn-org/adjudex-mcp/internal/domain"
	"github.com/tdrn-org/adjudex-mcp/internal/notification"
	configtoml "github.com/tdrn-org/go-config-toml"
	"github.com/tdrn-org/go-finance"
)

// notifyCall is one recorded quote error notification.
type notifyCall struct {
	alert bool
	items []notification.QuoteErrorItem
}

// recordingNotifier records quote error notifications for assertions.
type recordingNotifier struct {
	calls []notifyCall
}

func (*recordingNotifier) NotifyAlert(_ context.Context, _ *domain.Alert, _ *domain.Quote) {}

func (n *recordingNotifier) NotifyQuoteError(_ context.Context, alert bool, items []notification.QuoteErrorItem) {
	n.calls = append(n.calls, notifyCall{alert: alert, items: items})
}

// newQuoteErrorTestServer builds a server with just enough wiring to evaluate
// quote error states.
func newQuoteErrorTestServer(t *testing.T, notifier *recordingNotifier) *Server {
	t.Helper()
	cfg := &config.Config{}
	cfg.Notify.QuoteError.PendingGrace = configtoml.DurationSpec(5 * time.Minute)
	cfg.Notify.QuoteError.ErrorGrace = configtoml.DurationSpec(5 * time.Minute)
	return &Server{
		cfg:                 cfg,
		notificationService: notifier,
		quoteErrorStates: quoteErrorStates{
			quoteErrors:         make(map[string]*quoteErrorState),
			reportedQuoteErrors: make(map[string]*quoteErrorState),
		},
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

// newQuoteErrorTestListing builds a valid listing with the given symbol.
func newQuoteErrorTestListing(symbol string) finance.Listing {
	return *finance.NewListing("test", finance.ListingAttributeKeySymbol).
		InstrumentName("test "+symbol).
		InstrumentType(finance.InstrumentTypeEquity).
		Attribute(finance.ListingAttributeKeySymbol, symbol).
		Build().MustValidate()
}

// statusesOf flattens a notification into status names for assertions.
func statusesOf(items []notification.QuoteErrorItem) map[string]string {
	statuses := make(map[string]string, len(items))
	for _, item := range items {
		statuses[item.Name] = item.Status
	}
	return statuses
}

func TestClassifyQuoteError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want quoteErrorKind
	}{
		{name: "no error", err: nil, want: quoteErrorNone},
		{name: "pending", err: finance.ErrRequestPending, want: quoteErrorPending},
		{name: "stalled", err: finance.ErrSubscriptionStalled, want: quoteErrorStalled},
		{name: "wrapped stalled", err: errors.Join(errors.New("context"), finance.ErrSubscriptionStalled), want: quoteErrorStalled},
		{name: "other", err: errors.New("boom"), want: quoteErrorOther},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := classifyQuoteError(test.err); got != test.want {
				t.Fatalf("classifyQuoteError(%v) = %v, want %v", test.err, got, test.want)
			}
		})
	}
}

// A failing listing is reported once, stays silent while unchanged, and is
// reported again as resolved when it recovers.
func TestEvalQuoteErrorsReportsChangeAndRecovery(t *testing.T) {
	ctx := context.Background()
	notifier := &recordingNotifier{}
	s := newQuoteErrorTestServer(t, notifier)
	now := time.Now()
	s.quoteErrorStates.quoteErrors["A"] = &quoteErrorState{
		kind: quoteErrorStalled, since: now, name: "Alpha", provider: "consorsbank", detail: "subscription stalled",
	}

	if err := s.evalQuoteErrors(ctx, now, now); err != nil {
		t.Fatalf("first evaluation: %v", err)
	}
	if len(notifier.calls) != 1 {
		t.Fatalf("got %d notifications after first failure, want 1", len(notifier.calls))
	}
	if !notifier.calls[0].alert {
		t.Error("first notification is not marked as alert")
	}
	if got := statusesOf(notifier.calls[0].items)["Alpha"]; got != notification.QuoteErrorStatusStalled {
		t.Errorf("Alpha status = %q, want %q", got, notification.QuoteErrorStatusStalled)
	}

	// Unchanged state must stay silent.
	if err := s.evalQuoteErrors(ctx, now, now.Add(time.Minute)); err != nil {
		t.Fatalf("second evaluation: %v", err)
	}
	if len(notifier.calls) != 1 {
		t.Fatalf("got %d notifications for an unchanged state, want 1", len(notifier.calls))
	}

	// Recovery is reported once, with the listing marked resolved.
	delete(s.quoteErrorStates.quoteErrors, "A")
	if err := s.evalQuoteErrors(ctx, now, now.Add(2*time.Minute)); err != nil {
		t.Fatalf("third evaluation: %v", err)
	}
	if len(notifier.calls) != 2 {
		t.Fatalf("got %d notifications after recovery, want 2", len(notifier.calls))
	}
	recovery := notifier.calls[1]
	if recovery.alert {
		t.Error("recovery notification is marked as alert")
	}
	if got := statusesOf(recovery.items)["Alpha"]; got != notification.QuoteErrorStatusResolved {
		t.Errorf("Alpha status after recovery = %q, want %q", got, notification.QuoteErrorStatusResolved)
	}
}

// A changed condition of the same listing is reported even though the set of
// affected listings does not change.
func TestEvalQuoteErrorsReportsEscalation(t *testing.T) {
	ctx := context.Background()
	notifier := &recordingNotifier{}
	s := newQuoteErrorTestServer(t, notifier)
	now := time.Now()
	s.quoteErrorStates.quoteErrors["A"] = &quoteErrorState{
		kind: quoteErrorPending, since: now, name: "Alpha", provider: "consorsbank", detail: "request pending",
	}

	// Pending within its grace period is not reported yet.
	if err := s.evalQuoteErrors(ctx, now, now); err != nil {
		t.Fatalf("evaluation within grace: %v", err)
	}
	if len(notifier.calls) != 0 {
		t.Fatalf("got %d notifications within the pending grace period, want 0", len(notifier.calls))
	}

	// After the grace period pending is reported.
	if err := s.evalQuoteErrors(ctx, now, now.Add(6*time.Minute)); err != nil {
		t.Fatalf("evaluation after grace: %v", err)
	}
	if len(notifier.calls) != 1 {
		t.Fatalf("got %d notifications after the pending grace period, want 1", len(notifier.calls))
	}

	// Escalation to stalled is reported immediately, keeping the original since.
	s.quoteErrorStates.quoteErrors["A"].kind = quoteErrorStalled
	s.quoteErrorStates.quoteErrors["A"].detail = "subscription stalled"
	if err := s.evalQuoteErrors(ctx, now, now.Add(7*time.Minute)); err != nil {
		t.Fatalf("evaluation after escalation: %v", err)
	}
	if len(notifier.calls) != 2 {
		t.Fatalf("got %d notifications after escalation, want 2", len(notifier.calls))
	}
	if got := statusesOf(notifier.calls[1].items)["Alpha"]; got != notification.QuoteErrorStatusStalled {
		t.Errorf("Alpha status after escalation = %q, want %q", got, notification.QuoteErrorStatusStalled)
	}
}

// Listings that are no longer queried must not keep alerting.
func TestReconcileQuoteErrorsDropsUnqueriedListings(t *testing.T) {
	s := newQuoteErrorTestServer(t, &recordingNotifier{})
	queried := newQuoteErrorTestListing("kept")
	s.quoteErrorStates.quoteErrors[queried.ID()] = &quoteErrorState{kind: quoteErrorOther, since: time.Now()}
	s.quoteErrorStates.quoteErrors["sold-position"] = &quoteErrorState{kind: quoteErrorOther, since: time.Now()}

	s.reconcileQuoteErrors([]finance.Listing{queried})

	if _, ok := s.quoteErrorStates.quoteErrors[queried.ID()]; !ok {
		t.Error("error state of a queried listing was dropped")
	}
	if _, ok := s.quoteErrorStates.quoteErrors["sold-position"]; ok {
		t.Error("error state of an unqueried listing survived reconciliation")
	}
}

func TestQuoteErrorStatesEqual(t *testing.T) {
	since := time.Now()
	base := func(kind quoteErrorKind, provider string) *quoteErrorState {
		return &quoteErrorState{kind: kind, since: since, provider: provider}
	}
	tests := []struct {
		name string
		a, b map[string]*quoteErrorState
		want bool
	}{
		{name: "both empty", a: map[string]*quoteErrorState{}, b: map[string]*quoteErrorState{}, want: true},
		{
			name: "same condition",
			a:    map[string]*quoteErrorState{"A": base(quoteErrorStalled, "consorsbank")},
			b:    map[string]*quoteErrorState{"A": base(quoteErrorStalled, "consorsbank")},
			want: true,
		},
		{
			name: "changed condition",
			a:    map[string]*quoteErrorState{"A": base(quoteErrorStalled, "consorsbank")},
			b:    map[string]*quoteErrorState{"A": base(quoteErrorPending, "consorsbank")},
			want: false,
		},
		{
			name: "changed provider",
			a:    map[string]*quoteErrorState{"A": base(quoteErrorOther, "consorsbank")},
			b:    map[string]*quoteErrorState{"A": base(quoteErrorOther, "twelvedata")},
			want: false,
		},
		{
			name: "different lengths",
			a:    map[string]*quoteErrorState{"A": base(quoteErrorOther, "consorsbank")},
			b:    map[string]*quoteErrorState{},
			want: false,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := quoteErrorStatesEqual(test.a, test.b); got != test.want {
				t.Errorf("quoteErrorStatesEqual = %v, want %v", got, test.want)
			}
		})
	}
}
