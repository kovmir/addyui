// SPDX-License-Identifier: MIT

package views

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/table"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/kovmir/addyui/internal/api"
)

// This file implements the TUI screen to create a new alias.

// aliasFormat is one alias format option accepted by the API's create
// endpoint (CreateNewAliasJSONBody.Format).
type aliasFormat struct {
	value string // value sent to the API
	label string // display name in the table
}

// aliasFormats is the cycle order for the format row; it matches the
// options listed in the API spec, with the account's likely default
// (random_words) in a handy position.
var aliasFormats = []aliasFormat{
	{"random_words", "random words"},
	{"random_characters", "random characters"},
	{"uuid", "uuid"},
	{"random_male_name", "random male name"},
	{"random_female_name", "random female name"},
	{"random_noun", "random noun"},
	{"custom", "custom"},
}

// Row indices of the selectable fields; they match the table rows.
const (
	createRowDomain = iota
	createRowFormat
	createRowRecipients
	createRowDescription
)

// createRowCount is the number of rows in the field table.
const createRowCount = 4

// aliasCreateOptionsMsg carries the result of the domain-options fetch.
type aliasCreateOptionsMsg struct {
	domains       []string
	defaultDomain string
	defaultFormat string
	err           error
}

// aliasCreateDoneMsg carries the result of the create-alias call back to
// the model.
type aliasCreateDoneMsg struct {
	err error
}

// AliasCreateModel is the "new alias" screen. It presents the editable
// fields as a table; the cursor selects a row and space starts the
// interaction: cycling through the defined options for domain and
// format, opening a single-line input for the description, or showing
// a recipients table below in which space toggles each recipient.
type AliasCreateModel struct {
	client *api.ClientWithResponses
	table  table.Model
	picker table.Model // recipients selection; visible while pickerOpen
	input  textinput.Model

	domains     []string
	domainIdx   int
	formatIdx   int
	recipients  []recipient
	selected    map[string]bool // recipients chosen for the new alias, by id
	description string

	pickerOpen bool
	editing    bool // Description input open?

	loading    bool
	submitting bool // create request in flight; blocks re-submit
	err        error
	status     string
}

// NewAliasCreateModel builds the create screen. It stays idle until a
// createStartMsg arrives.
func NewAliasCreateModel(client *api.ClientWithResponses) AliasCreateModel {
	t := table.New(
		table.WithColumns([]table.Column{
			{Title: "PROPERTY", Width: fieldColWidth},
			{Title: "VALUE", Width: 40},
		}),
		table.WithHeight(createRowCount+1), // header + rows, replaced on WindowSizeMsg
		table.WithWidth(80),                // replaced on WindowSizeMsg
		table.WithFocused(true),
		table.WithStyles(tableStyles()),
	)

	// The only editable field is the description.
	input := newInput("description: ", "description", 200)
	p := newRecipientsPicker()

	m := AliasCreateModel{
		client:   client,
		table:    t,
		picker:   p,
		input:    input,
		selected: map[string]bool{},
		loading:  true,
	}
	m.table.SetRows(m.rows())
	return m
}

func (m AliasCreateModel) Init() tea.Cmd {
	// No aliasID: this fetch is not bound to one alias.
	return tea.Batch(m.fetchDomains(), fetchVerifiedRecipients(m.client, ""))
}

func (m AliasCreateModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.table.SetWidth(msg.Width)
		// Let the value column use the rest of the terminal width.
		m.table.SetColumns([]table.Column{
			{Title: "PROPERTY", Width: fieldColWidth},
			{Title: "VALUE", Width: max(msg.Width-fieldColWidth, 20)},
		})
		m.table.SetHeight(createRowCount + 1)
		m.input.SetWidth(max(msg.Width-2, 20))
		resizeRecipientsPicker(&m.picker, msg.Width)

	case aliasCreateOptionsMsg:
		m.loading = false
		m.err = msg.err
		if msg.err != nil {
			return m, nil
		}
		if len(msg.domains) > 0 {
			m.domains = msg.domains
			m.domainIdx = 0
			for i, d := range msg.domains {
				if d == msg.defaultDomain {
					m.domainIdx = i
					break
				}
			}
		}
		m.formatIdx = 0
		for i, f := range aliasFormats {
			if f.value == msg.defaultFormat {
				m.formatIdx = i
				break
			}
		}
		m.syncRows()

	case verifiedRecipientsLoadedMsg:
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		m.recipients = msg.recipients
		m.syncPicker()
		m.syncRows()

	case aliasCreateDoneMsg:
		m.submitting = false
		if msg.err != nil {
			m.status = fmt.Sprintf("create failed: %s", describeError(msg.err))
			return m, nil
		}
		return m, PopViewWith(actionDoneMsg{op: "alias created"})

	case tea.KeyPressMsg:
		// While the recipients picker is open it consumes all keys,
		// except the two that leave it.
		if m.pickerOpen {
			switch msg.String() {
			case "space":
				if i := m.picker.Cursor(); i >= 0 && i < len(m.recipients) {
					id := m.recipients[i].id
					m.selected[id] = !m.selected[id]
					m.syncPicker()
					m.syncRows()
				}
				return m, nil
			case "esc", "enter":
				m.pickerOpen = false
				return m, nil
			}
			var cmd tea.Cmd
			m.picker, cmd = m.picker.Update(msg)
			return m, cmd
		}

		// While the input is open it consumes all keys, except the
		// two that leave it.
		if m.editing {
			switch msg.String() {
			case "enter": // commit the edited value
				m.description = strings.TrimSpace(m.input.Value())
				m.editing = false
				m.input.Blur()
				m.syncRows()
				return m, nil
			case "esc": // cancel editing, keep the old value
				m.editing = false
				m.input.Blur()
				return m, nil
			}
			var cmd tea.Cmd
			m.input, cmd = m.input.Update(msg)
			return m, cmd
		}

		switch msg.String() {
		// Display TUI help.
		case "f1":
			return m, SwitchView(ViewHelp)
		case "q":
			return m, tea.Quit
		case "esc":
			return m, PopView()
		case "space":
			return m, m.interact(m.table.Cursor())
		case "enter":
			if m.submitting {
				return m, nil
			}
			if cmd := m.submit(); cmd != nil {
				m.submitting = true
				m.status = ""
				return m, cmd
			}
		}

		// j/k and friends move the table cursor.
		var cmd tea.Cmd
		m.table, cmd = m.table.Update(msg)
		return m, cmd
	}
	return m, nil
}

// interact starts the interaction of the row under the cursor: cycling
// for the option rows, editing for the text rows, and opening the
// recipients picker for the recipients row.
func (m *AliasCreateModel) interact(row int) tea.Cmd {
	switch row {
	case createRowDomain:
		m.cycle(createRowDomain, +1)
	case createRowFormat:
		m.cycle(createRowFormat, +1)
	case createRowRecipients:
		m.pickerOpen = true
	case createRowDescription:
		m.editing = true
		m.input.SetValue(m.description)
		cmd := m.input.Focus()
		m.input.CursorEnd()
		return cmd
	}
	return nil
}

// View renders the table, the status line and, while the input is
// open, the input itself.
func (m AliasCreateModel) View() tea.View {
	var b strings.Builder
	b.WriteString(m.table.View())

	if m.submitting {
		b.WriteString("\n\nCreating alias...")
	} else if m.status != "" {
		fmt.Fprintf(&b, "\n\n%s", m.status)
	}
	if m.err != nil {
		fmt.Fprintf(&b, "\n\nError: %s", describeError(m.err))
	}
	if m.loading {
		b.WriteString("\n\nLoading domain options...")
	}

	if m.editing {
		fmt.Fprintf(&b, "\n\n%s", m.input.View())
	} else if m.pickerOpen {
		fmt.Fprintf(&b, "\n\n%s", m.picker.View())
	}
	return tea.NewView(b.String())
}

// rows builds the field table rows from the current field values.
func (m AliasCreateModel) rows() []table.Row {
	recipients := m.recipientsSummary()
	description := m.description
	if description == "" {
		description = "-"
	}
	return []table.Row{
		{"Domain", m.currentDomain()},
		{"Format", aliasFormats[m.formatIdx].label},
		{"Recipients", recipients},
		{"Description", description},
	}
}

// recipientsSummary renders the recipient selection for the field
// table; "-" means none are selected and the API uses the default
// recipient.
func (m AliasCreateModel) recipientsSummary() string {
	var emails []string
	for _, r := range m.recipients {
		if m.selected[r.id] {
			emails = append(emails, r.email)
		}
	}
	return recipientSummary(emails)
}

// syncPicker refreshes the recipients picker rows and height after a
// recipient was toggled or the list was fetched.
func (m *AliasCreateModel) syncPicker() {
	syncPickerRows(&m.picker, m.recipients, m.selected)
}

// syncRows refreshes the table rows after a value changed.
func (m *AliasCreateModel) syncRows() {
	m.table.SetRows(m.rows())
}

// currentDomain returns the selected domain, or "" when the domain
// options are not (yet) loaded.
func (m AliasCreateModel) currentDomain() string {
	if m.domainIdx < 0 || m.domainIdx >= len(m.domains) {
		return ""
	}
	return m.domains[m.domainIdx]
}

// cycle moves the domain or format field to the next option, wrapping
// around at the end of the list.
func (m *AliasCreateModel) cycle(row, delta int) {
	switch row {
	case createRowDomain:
		if len(m.domains) == 0 {
			return
		}
		m.domainIdx = ((m.domainIdx+delta)%len(m.domains) + len(m.domains)) % len(m.domains)
	case createRowFormat:
		m.formatIdx = ((m.formatIdx+delta)%len(aliasFormats) + len(aliasFormats)) % len(aliasFormats)
	}
	m.syncRows()
}

// submit validates the form and returns the command that creates the
// alias, or nil when the form is not ready.
func (m AliasCreateModel) submit() tea.Cmd {
	if m.loading || m.currentDomain() == "" {
		return nil
	}
	format := aliasFormats[m.formatIdx].value
	domain := m.currentDomain()
	description := m.description

	// Snapshot the selected recipient ids now. The command below runs
	// on its own goroutine while Update stays free to serve keys, and
	// toggling a picker row writes to m.selected; reading that shared
	// map from the command would race with those writes. m.selected is
	// only touched here, on the goroutine running Update.
	ids := make([]string, 0, len(m.selected))
	for _, r := range m.recipients {
		if m.selected[r.id] {
			ids = append(ids, r.id)
		}
	}

	return func() tea.Msg {
		ctx, cancel := apiContext()
		defer cancel()

		body := api.CreateNewAliasJSONRequestBody{
			Domain: domain,
			Format: new(format),
		}
		if d := strings.TrimSpace(description); d != "" {
			body.Description = &d
		}
		if len(ids) > 0 {
			body.RecipientIds = &ids
		}

		resp, err := m.client.CreateNewAliasWithResponse(ctx, &api.CreateNewAliasParams{}, body)
		if err := apiError(err, resp); err != nil {
			return aliasCreateDoneMsg{err: err}
		}
		if resp.JSON201 == nil {
			return aliasCreateDoneMsg{err: fmt.Errorf("unexpected response: %s", resp.Status())}
		}
		return aliasCreateDoneMsg{}
	}
}

// fetchDomains returns a command that loads the domains available for
// new aliases together with the account's defaults.
func (m AliasCreateModel) fetchDomains() tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := apiContext()
		defer cancel()

		resp, err := m.client.GetDomainOptionsWithResponse(ctx, &api.GetDomainOptionsParams{})
		if err := apiError(err, resp); err != nil {
			return aliasCreateOptionsMsg{err: err}
		}
		if resp.JSON200 == nil {
			return aliasCreateOptionsMsg{err: fmt.Errorf("unexpected response: %s", resp.Status())}
		}
		msg := aliasCreateOptionsMsg{}
		if data := resp.JSON200.Data; data != nil {
			msg.domains = *data
		}
		msg.defaultDomain = str(resp.JSON200.DefaultAliasDomain)
		msg.defaultFormat = str(resp.JSON200.DefaultAliasFormat)
		return msg
	}
}
