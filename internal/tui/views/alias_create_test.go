// SPDX-License-Identifier: MIT

package views

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/kovmir/addyui/internal/api"
	"github.com/kovmir/addyui/internal/mockaddy"
)

// newTestCreateModel returns a create screen with domain options
// loaded, detached from any API client: the functions under test are
// pure state transitions.
func newTestCreateModel(domains []string) *AliasCreateModel {
	m := NewAliasCreateModel(nil)
	m.loading = false
	m.domains = domains
	return &m
}

func TestCurrentDomain(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		domains   []string
		domainIdx int
		want      string
	}{
		{"nothing loaded", nil, 0, ""},
		{"nothing loaded, zero index", []string{}, 0, ""},
		{"first domain", []string{"a.com", "b.com"}, 0, "a.com"},
		{"second domain", []string{"a.com", "b.com"}, 1, "b.com"},
		{"index past the end", []string{"a.com"}, 1, ""},
		{"negative index", []string{"a.com"}, -1, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := newTestCreateModel(tt.domains)
			m.domainIdx = tt.domainIdx
			if got := m.currentDomain(); got != tt.want {
				t.Errorf("currentDomain() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCycleDomain(t *testing.T) {
	t.Parallel()

	m := newTestCreateModel([]string{"a.com", "b.com", "c.com"})

	// Forward from the first: 0 -> 1.
	m.cycle(createRowDomain, +1)
	if got := m.currentDomain(); got != "b.com" {
		t.Errorf("after +1 from first: domain = %q, want \"b.com\"", got)
	}

	// Forward from the last wraps to the first.
	m.cycle(createRowDomain, +1)
	m.cycle(createRowDomain, +1)
	if got := m.currentDomain(); got != "a.com" {
		t.Errorf("after wrapping forward: domain = %q, want \"a.com\"", got)
	}

	// Backward from the first wraps to the last.
	m.cycle(createRowDomain, -1)
	if got := m.currentDomain(); got != "c.com" {
		t.Errorf("after wrapping backward: domain = %q, want \"c.com\"", got)
	}
}

func TestCycleDomainWithoutOptions(t *testing.T) {
	t.Parallel()

	// Cycling the domain row before the options arrive must be a no-op.
	m := newTestCreateModel(nil)
	m.cycle(createRowDomain, +1)
	if got := m.currentDomain(); got != "" {
		t.Errorf("cycling with no domains changed the index to %q", got)
	}
}

func TestCycleFormat(t *testing.T) {
	t.Parallel()

	m := newTestCreateModel([]string{"a.com"})

	// Forward from the first.
	m.cycle(createRowFormat, +1)
	if got := aliasFormats[m.formatIdx].value; got != "random_characters" {
		t.Errorf("after +1: format = %q, want \"random_characters\"", got)
	}

	// Backward from the first wraps to the last option.
	m2 := newTestCreateModel([]string{"a.com"})
	m2.cycle(createRowFormat, -1)
	if got := aliasFormats[m2.formatIdx].value; got != "custom" {
		t.Errorf("after -1 from first: format = %q, want \"custom\"", got)
	}

	// Forward from the last wraps to the first.
	m2.cycle(createRowFormat, +1)
	if m2.formatIdx != 0 {
		t.Errorf("after +1 from last: formatIdx = %d, want 0", m2.formatIdx)
	}
}

func TestCycleUnknownRow(t *testing.T) {
	t.Parallel()

	m := newTestCreateModel([]string{"a.com"})
	before := m.domainIdx
	m.cycle(99, +1)
	if m.domainIdx != before {
		t.Errorf("cycling an unknown row changed domainIdx from %d to %d", before, m.domainIdx)
	}
}

func TestCreateRecipientsSummary(t *testing.T) {
	t.Parallel()

	m := newTestCreateModel([]string{"a.com"})
	m.recipients = []recipient{
		{id: "r1", email: "a@example.com"},
		{id: "r2", email: "b@example.com"},
		{id: "r3", email: "c@example.com"},
	}

	if got := m.recipientsSummary(); got != "-" {
		t.Errorf("summary with nothing selected = %q, want \"-\"", got)
	}

	m.selected = map[string]bool{"r2": true}
	if got := m.recipientsSummary(); got != "b@example.com" {
		t.Errorf("summary with one selected = %q, want \"b@example.com\"", got)
	}

	m.selected = map[string]bool{"r1": true, "r3": true}
	if got := m.recipientsSummary(); got != "a@example.com, c@example.com" {
		t.Errorf("summary with two selected = %q, want \"a@example.com, c@example.com\"", got)
	}
}

func TestCreateRecipientsSummaryKeepsRecipientOrder(t *testing.T) {
	t.Parallel()

	// The summary follows the recipient list order, not the order the
	// recipient was picked in (map iteration order is random).
	m := newTestCreateModel(nil)
	m.recipients = []recipient{
		{id: "r1", email: "first@example.com"},
		{id: "r2", email: "second@example.com"},
	}
	m.selected = map[string]bool{"r2": true, "r1": true}
	want := "first@example.com, second@example.com"
	if got := m.recipientsSummary(); got != want {
		t.Errorf("recipientsSummary() = %q, want %q (stable list order)", got, want)
	}
}

func TestSubmitGuardsDoubleCreate(t *testing.T) {
	t.Parallel()

	// A second enter while the create request is in flight must be
	// ignored, so pressing enter twice in quick succession does not
	// create two aliases.
	m := newTestCreateModel([]string{"a.com"})
	m.submitting = true
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	got := next.(AliasCreateModel)
	if cmd != nil {
		t.Error("enter while submitting returned a command, want none")
	}
	if !got.submitting {
		t.Error("enter while submitting cleared the submitting flag")
	}
}

func TestSubmitSetsAndClearsSubmitting(t *testing.T) {
	t.Parallel()

	m := newTestCreateModel([]string{"a.com"})

	// The first enter starts the request and sets the flag.
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	got := next.(AliasCreateModel)
	if cmd == nil {
		t.Fatal("enter with a ready form returned no command")
	}
	if !got.submitting {
		t.Error("enter did not set the submitting flag")
	}

	// A done message clears the flag again, so a failed create can be
	// retried.
	next, _ = got.Update(aliasCreateDoneMsg{err: fmt.Errorf("boom")})
	got = next.(AliasCreateModel)
	if got.submitting {
		t.Error("aliasCreateDoneMsg did not clear the submitting flag")
	}
	if got.status == "" {
		t.Error("failed create left no status message")
	}
}

func TestFetchDomains(t *testing.T) {
	t.Parallel()

	client := newTestClient(t)

	msg := NewAliasCreateModel(client).fetchDomains()() // run the tea.Cmd
	opts, ok := msg.(aliasCreateOptionsMsg)
	if !ok {
		t.Fatalf("command produced %T, want aliasCreateOptionsMsg", msg)
	}
	if opts.err != nil {
		t.Fatalf("aliasCreateOptionsMsg error = %v", opts.err)
	}
	if len(opts.domains) == 0 {
		t.Fatal("aliasCreateOptionsMsg has no domains")
	}
	if opts.defaultDomain != mockaddy.DefaultDomain {
		t.Errorf("defaultDomain = %q, want %q", opts.defaultDomain, mockaddy.DefaultDomain)
	}
	if opts.defaultFormat != mockaddy.DefaultAliasFormat {
		t.Errorf("defaultFormat = %q, want %q", opts.defaultFormat, mockaddy.DefaultAliasFormat)
	}
}

func TestSubmitSnapshotsRecipientSelection(t *testing.T) {
	t.Parallel()

	// The create command must send the recipient selection as it was
	// when enter was pressed. While the request is in flight, Update
	// keeps serving keys: the user can open the recipients picker and
	// toggle a row, writing to the model's shared selected map. The
	// command therefore snapshots the selection synchronously inside
	// submit and never reads the map afterwards — reading it from the
	// command goroutine would race with those writes (and crash on
	// concurrent map access).
	var body struct {
		Domain       string   `json:"domain"`
		Format       string   `json:"format"`
		RecipientIds []string `json:"recipient_ids"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/aliases" {
			http.Error(w, "unexpected request", http.StatusNotFound)
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid body", http.StatusUnprocessableEntity)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte(`{"data":{}}`))
	}))
	t.Cleanup(srv.Close)

	client, err := api.New(srv.URL, "test-key")
	if err != nil {
		t.Fatalf("api.New() error = %v", err)
	}

	m := newTestCreateModel([]string{"a.com"})
	m.client = client
	m.recipients = []recipient{
		{id: "r1", email: "a@example.com"},
		{id: "r2", email: "b@example.com"},
		{id: "r3", email: "c@example.com"},
	}
	m.selected = map[string]bool{"r1": true, "r2": true}

	cmd := m.submit()
	if cmd == nil {
		t.Fatal("submit() returned no command for a ready form")
	}

	// Simulate the user toggling picker rows after the request went
	// out: the shared map changes while the command is in flight.
	m.selected["r1"] = false
	m.selected["r3"] = true

	msg := cmd() // run the tea.Cmd
	done, ok := msg.(aliasCreateDoneMsg)
	if !ok {
		t.Fatalf("command produced %T, want aliasCreateDoneMsg", msg)
	}
	if done.err != nil {
		t.Fatalf("aliasCreateDoneMsg error = %v", done.err)
	}

	want := []string{"r1", "r2"}
	if !slices.Equal(body.RecipientIds, want) {
		t.Errorf("sent recipient_ids = %v, want %v (the selection at submit time)", body.RecipientIds, want)
	}
}
