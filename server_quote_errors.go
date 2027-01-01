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
	"time"

	"github.com/tdrn-org/adjudex-mcp/internal/notification"
	"github.com/tdrn-org/go-finance"
)

type quoteErrorStates struct {
	quoteErrors         map[string]*quoteErrorState
	reportedQuoteErrors map[string]*quoteErrorState
}

// quoteErrorKind classifies the outcome of a quote query.
type quoteErrorKind int

const (
	// quoteErrorNone is a successful query.
	quoteErrorNone quoteErrorKind = iota
	// quoteErrorPending is an answer that has not arrived yet.
	quoteErrorPending
	// quoteErrorStalled is a data subscription that stopped delivering.
	quoteErrorStalled
	// quoteErrorOther is any other failure.
	quoteErrorOther
)

// String returns the status name used in notifications.
func (k quoteErrorKind) String() string {
	switch k {
	case quoteErrorPending:
		return notification.QuoteErrorStatusPending
	case quoteErrorStalled:
		return notification.QuoteErrorStatusStalled
	case quoteErrorOther:
		return notification.QuoteErrorStatusError
	default:
		return ""
	}
}

// classifyQuoteError maps a quote query error onto its kind. Request pending and
// subscription stalled are conditions of the data source and are reported as
// such; everything else is an error that also deserves attention. No assumption
// is made about which provider can produce which condition.
func classifyQuoteError(err error) quoteErrorKind {
	switch {
	case err == nil:
		return quoteErrorNone
	case errors.Is(err, finance.ErrRequestPending):
		return quoteErrorPending
	case errors.Is(err, finance.ErrSubscriptionStalled):
		return quoteErrorStalled
	default:
		return quoteErrorOther
	}
}

// quoteErrorState is the current error condition of a single listing.
type quoteErrorState struct {
	kind     quoteErrorKind
	since    time.Time
	name     string
	provider string
	detail   string
}

// signature changes whenever the visible error condition changes. Two states with
// the same signature read identically to a human, so no notification is due.
func (e *quoteErrorState) signature() string {
	return fmt.Sprintf("%s|%s|%s", e.kind, e.provider, e.detail)
}

// quoteErrorGrace returns how long a kind has to last before it is reported. A
// stalled subscription is already confirmed by the provider layer (the canary
// waits ten trading minutes), so it is reported on its first appearance.
func (s *Server) quoteErrorGrace(kind quoteErrorKind) time.Duration {
	switch kind {
	case quoteErrorStalled:
		return 0
	case quoteErrorPending:
		return time.Duration(s.cfg.Notify.QuoteError.PendingGrace)
	default:
		return time.Duration(s.cfg.Notify.QuoteError.ErrorGrace)
	}
}

// recordQuoteError stores or updates the error state of a listing. A change of
// the error condition updates kind and detail but keeps since: the listing has
// been failing continuously since then.
func (s *Server) recordQuoteError(listing finance.Listing, kind quoteErrorKind, err error, now time.Time) {
	id := listing.ID()
	state, ok := s.quoteErrorStates.quoteErrors[id]
	if !ok {
		state = &quoteErrorState{since: now}
		s.quoteErrorStates.quoteErrors[id] = state
	}
	state.kind = kind
	state.name = listing.InstrumentName()
	state.provider = listing.Provider()
	state.detail = ""
	if err != nil {
		state.detail = err.Error()
	}
}

// clearQuoteError forgets a listing's error state after a successful query.
func (s *Server) clearQuoteError(listing finance.Listing) {
	delete(s.quoteErrorStates.quoteErrors, listing.ID())
}

// reconcileQuoteErrors drops the state of listings that are no longer queried.
// Without this a sold position would keep alerting forever, because nothing ever
// reports it as recovered.
func (s *Server) reconcileQuoteErrors(listings []finance.Listing) {
	queried := make(map[string]struct{}, len(listings))
	for _, listing := range listings {
		queried[listing.ID()] = struct{}{}
	}
	for id := range s.quoteErrorStates.quoteErrors {
		if _, ok := queried[id]; !ok {
			delete(s.quoteErrorStates.quoteErrors, id)
		}
	}
}

// evalQuoteErrors compares the current quote error state against the last
// reported one and notifies on any difference: a new condition, a changed
// condition, or a recovery. An unchanged state stays silent.
func (s *Server) evalQuoteErrors(ctx context.Context, _, now time.Time) error {
	s.logger.Info("evaluating quote error states...")

	current := make(map[string]*quoteErrorState, len(s.quoteErrorStates.quoteErrors))
	for id, state := range s.quoteErrorStates.quoteErrors {
		if now.Sub(state.since) < s.quoteErrorGrace(state.kind) {
			continue
		}
		snapshot := *state
		current[id] = &snapshot
	}
	if quoteErrorStatesEqual(current, s.quoteErrorStates.reportedQuoteErrors) {
		return nil
	}
	items := buildQuoteErrorItems(s.quoteErrorStates.reportedQuoteErrors, current)
	s.quoteErrorStates.reportedQuoteErrors = current
	s.notificationService.NotifyQuoteError(ctx, len(current) > 0, items)
	return nil
}

// buildQuoteErrorItems turns the state difference into report items: the current
// failures plus every listing that was reported before and no longer fails.
func buildQuoteErrorItems(previous, current map[string]*quoteErrorState) []notification.QuoteErrorItem {
	items := make([]notification.QuoteErrorItem, 0, len(current)+len(previous))
	for id, state := range current {
		items = append(items, notification.QuoteErrorItem{
			Listing:  id,
			Name:     state.name,
			Status:   state.kind.String(),
			Provider: state.provider,
			Detail:   state.detail,
		})
	}
	for id, state := range previous {
		if _, ok := current[id]; ok {
			continue
		}
		items = append(items, notification.QuoteErrorItem{
			Listing:  id,
			Name:     state.name,
			Status:   notification.QuoteErrorStatusResolved,
			Provider: state.provider,
		})
	}
	return items
}

// quoteErrorStatesEqual reports whether both maps read identically. Comparing
// signatures, not just keys, is what makes a condition change (pending turning
// into stalled) visible instead of silently unchanged.
func quoteErrorStatesEqual(a, b map[string]*quoteErrorState) bool {
	if len(a) != len(b) {
		return false
	}
	for id, state := range a {
		other, ok := b[id]
		if !ok || other.signature() != state.signature() {
			return false
		}
	}
	return true
}
