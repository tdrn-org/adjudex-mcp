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

import "testing"

// A session-wide failure must not turn the notification into a wall of names:
// entries are grouped by status and provider and cut at the configured limit.
func TestNewQuoteErrorParamsGroupsAndTruncates(t *testing.T) {
	items := []QuoteErrorItem{
		{Listing: "1", Name: "Alpha", Status: QuoteErrorStatusPending, Provider: "consorsbank"},
		{Listing: "2", Name: "Beta", Status: QuoteErrorStatusStalled, Provider: "consorsbank"},
		{Listing: "3", Name: "Gamma", Status: QuoteErrorStatusStalled, Provider: "consorsbank"},
		{Listing: "4", Name: "Delta", Status: QuoteErrorStatusStalled, Provider: "consorsbank"},
		{Listing: "5", Name: "Epsilon", Status: QuoteErrorStatusError, Provider: "twelvedata"},
		{Listing: "6", Name: "Zeta", Status: QuoteErrorStatusResolved, Provider: "consorsbank"},
	}
	params := newQuoteErrorParams("prefix: ", true, items, 2)

	if !params.Alert {
		t.Error("params are not marked as alert")
	}
	if params.Prefix != "prefix: " {
		t.Errorf("prefix = %q, want %q", params.Prefix, "prefix: ")
	}

	// Stalled is the most actionable condition and has to come first.
	if len(params.Groups) != 4 {
		t.Fatalf("got %d groups, want 4", len(params.Groups))
	}
	first := params.Groups[0]
	if first.Status != QuoteErrorStatusStalled || first.Provider != "consorsbank" {
		t.Errorf("first group = %s/%s, want %s/consorsbank", first.Status, first.Provider, QuoteErrorStatusStalled)
	}
	if first.Listings != "Beta, Delta" {
		t.Errorf("first group listings = %q, want %q", first.Listings, "Beta, Delta")
	}
	if first.Omitted != 1 {
		t.Errorf("first group omitted = %d, want 1", first.Omitted)
	}

	// The resolution is reported last.
	last := params.Groups[len(params.Groups)-1]
	if last.Status != QuoteErrorStatusResolved {
		t.Errorf("last group status = %q, want %q", last.Status, QuoteErrorStatusResolved)
	}

	for _, group := range params.Groups {
		if group.Listings == "" {
			t.Errorf("group %s/%s has no listings", group.Status, group.Provider)
		}
	}
}

// A listing id is the fallback when no instrument name is known.
func TestNewQuoteErrorParamsFallsBackToListingID(t *testing.T) {
	params := newQuoteErrorParams("", true, []QuoteErrorItem{
		{Listing: "listing-1", Status: QuoteErrorStatusError, Provider: "consorsbank"},
	}, 0)
	if len(params.Groups) != 1 {
		t.Fatalf("got %d groups, want 1", len(params.Groups))
	}
	if got := params.Groups[0].Listings; got != "listing-1" {
		t.Errorf("listings = %q, want %q", got, "listing-1")
	}
}

// A zero limit means no truncation at all.
func TestNewQuoteErrorParamsZeroLimitKeepsAllListings(t *testing.T) {
	items := make([]QuoteErrorItem, 0, 25)
	for i := 0; i < 25; i++ {
		items = append(items, QuoteErrorItem{
			Listing:  string(rune('a' + i)),
			Status:   QuoteErrorStatusStalled,
			Provider: "consorsbank",
		})
	}
	params := newQuoteErrorParams("", true, items, 0)
	if len(params.Groups) != 1 {
		t.Fatalf("got %d groups, want 1", len(params.Groups))
	}
	if params.Groups[0].Omitted != 0 {
		t.Errorf("omitted = %d, want 0", params.Groups[0].Omitted)
	}
}
