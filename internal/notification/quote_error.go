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
	"sort"
	"strings"
)

// Quote error status values as they appear in a quote error notification.
const (
	// QuoteErrorStatusPending signals a request that has not been answered in time.
	QuoteErrorStatusPending = "pending"
	// QuoteErrorStatusStalled signals a stalled data subscription.
	QuoteErrorStatusStalled = "stalled"
	// QuoteErrorStatusError signals any other quote query failure.
	QuoteErrorStatusError = "error"
	// QuoteErrorStatusResolved signals a listing that no longer fails.
	QuoteErrorStatusResolved = "resolved"
)

// quoteErrorSeverity orders status groups in a notification: the most
// actionable condition first, the resolution last.
var quoteErrorSeverity = map[string]int{
	QuoteErrorStatusStalled:  0,
	QuoteErrorStatusError:    1,
	QuoteErrorStatusPending:  2,
	QuoteErrorStatusResolved: 3,
}

// QuoteErrorItem describes the error state of a single listing. The producer
// decides what is reported; this package decides how it reads.
type QuoteErrorItem struct {
	// Listing is the listing id, used as a fallback when Name is empty.
	Listing string
	// Name is the instrument name as shown to the reader.
	Name string
	// Status is one of the QuoteErrorStatus values.
	Status string
	// Provider names the source that answered (or failed to answer) the query.
	Provider string
	// Detail is the underlying error text, if any.
	Detail string
}

// quoteErrorGroupParams is one rendered line of a quote error notification.
type quoteErrorGroupParams struct {
	Status   string
	Provider string
	Listings string
	Omitted  int
}

// quoteErrorParams is the data a quote error payload template is rendered with.
type quoteErrorParams struct {
	Prefix string
	Alert  bool
	Groups []*quoteErrorGroupParams
}

// newQuoteErrorParams groups items by status and provider, orders the groups by
// severity and provider, and renders at most maxListings listings per group. The
// remainder is reported as an omitted count so that a session-wide failure does
// not turn the notification into a wall of names.
func newQuoteErrorParams(prefix string, alert bool, items []QuoteErrorItem, maxListings int) *quoteErrorParams {
	type groupKey struct {
		status   string
		provider string
	}
	grouped := make(map[groupKey][]QuoteErrorItem, len(items))
	for _, item := range items {
		key := groupKey{status: item.Status, provider: item.Provider}
		grouped[key] = append(grouped[key], item)
	}
	keys := make([]groupKey, 0, len(grouped))
	for key := range grouped {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		si, sj := quoteErrorSeverity[keys[i].status], quoteErrorSeverity[keys[j].status]
		if si != sj {
			return si < sj
		}
		return keys[i].provider < keys[j].provider
	})
	params := &quoteErrorParams{
		Prefix: prefix,
		Alert:  alert,
		Groups: make([]*quoteErrorGroupParams, 0, len(keys)),
	}
	for _, key := range keys {
		entries := grouped[key]
		sort.Slice(entries, func(i, j int) bool {
			if entries[i].Name != entries[j].Name {
				return entries[i].Name < entries[j].Name
			}
			return entries[i].Listing < entries[j].Listing
		})
		names := make([]string, 0, len(entries))
		for _, entry := range entries {
			name := entry.Name
			if name == "" {
				name = entry.Listing
			}
			names = append(names, name)
		}
		omitted := 0
		if maxListings > 0 && len(names) > maxListings {
			omitted = len(names) - maxListings
			names = names[:maxListings]
		}
		params.Groups = append(params.Groups, &quoteErrorGroupParams{
			Status:   key.status,
			Provider: key.provider,
			Listings: strings.Join(names, ", "),
			Omitted:  omitted,
		})
	}
	return params
}
