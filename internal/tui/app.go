// SPDX-License-Identifier: MIT

// Package tui holds the root Bubble Tea model that owns the views and
// routes messages between them.
package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/kovmir/addyui/internal/api"
	"github.com/kovmir/addyui/internal/tui/views"
)

// AppModel is the root model. It owns every view, routes messages to the
// active one, and handles navigation when the views request it.
type AppModel struct {
	// Currently active view.
	active views.ViewID
	// When the app switches to another view, it pushes the current one
	// onto the history stack so it is possible to return to it.
	history []views.ViewID
	views   map[views.ViewID]tea.Model
}

// appOptions collects the optional startup state set through AppOption.
type appOptions struct {
	searchTerm string            // Pre-applied server-side search term for the alias list.
	listFilter views.StateFilter // Default alias list view filter.
	pageSize   int               // Aliases fetched per API request by the alias list.
}

// AppOption configures optional application startup state.
type AppOption func(*appOptions)

func WithSearch(searchTerm string) AppOption {
	return func(o *appOptions) { o.searchTerm = searchTerm }
}

func WithState(listFilter views.StateFilter) AppOption {
	return func(o *appOptions) { o.listFilter = listFilter }
}

func WithPageSize(pageSize int) AppOption {
	return func(o *appOptions) { o.pageSize = pageSize }
}

func NewAppModel(client *api.ClientWithResponses) AppModel {
	return NewAppModelWithView(client, views.ViewAliasList)
}

func NewAppModelWithView(client *api.ClientWithResponses, activeView views.ViewID, opts ...AppOption) AppModel {
	var o appOptions
	for _, opt := range opts {
		opt(&o)
	}
	return AppModel{
		active: activeView,
		views: map[views.ViewID]tea.Model{
			views.ViewAliasList:        views.NewAliasListModel(client, o.searchTerm, o.listFilter, o.pageSize),
			views.ViewAliasDetails:     views.NewAliasDetailsModel(client),
			views.ViewAliasCreate:      views.NewAliasCreateModel(client),
			views.ViewHelp:             views.NewHelpModel(),
			views.ViewRecipientList:    views.NewRecipientListModel(client),
			views.ViewRecipientDetails: views.NewRecipientDetailsModel(client),
			// The alias list of one recipient gets its own model
			// instance, so the recipient filter cannot leak into the
			// plain alias list screen.
			views.ViewRecipientAliases: views.NewAliasListModel(client, "", views.StateActiveInactive, o.pageSize),
		},
	}
}

// Init renders only the currently active view.
func (m AppModel) Init() tea.Cmd {
	// Tag the startup commands for the view, so their results reach it
	// even if the user switches to another view before they finish.
	return views.ForView(m.active, m.views[m.active].Init())
}

func (m AppModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	// Exit the app.
	case tea.KeyPressMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
	// Deliver a command result to the view that issued the command,
	// even when another view became active in the meantime.
	case views.ViewMsg:
		return m.updateChild(msg.To, msg.Msg)
	// Switch currently active view.
	case views.SwitchViewMsg:
		if msg.To != m.active {
			// Push the current view onto the history stack.
			m.history = append(m.history, m.active)
			// Switch to the next view.
			m.active = msg.To
			// Deliver the payload first...
			var cmd tea.Cmd
			m, cmd = m.updateChild(m.active, msg.With)
			// ... then run the view's Init(). updateChild already
			// tagged the payload command; tag Init the same way, so
			// both results find the new view.
			return m, tea.Batch(cmd, views.ForView(m.active, m.views[m.active].Init()))
		}
		return m, nil
	// Return to the previous view.
	case views.PopViewMsg:
		// Quit if there is no previous view.
		if len(m.history) == 0 {
			return m, tea.Quit
		}
		// Pop the view from history.
		m.active = m.history[len(m.history)-1]
		m.history = m.history[:len(m.history)-1]
		// Deliver the payload.
		return m.updateChild(m.active, msg.With)
	case views.CopyToClipboardMsg:
		return m, tea.SetClipboard(msg.Text)
	// Send window resize message to all views.
	case tea.WindowSizeMsg:
		var cmds []tea.Cmd
		var cmd tea.Cmd
		for k := range m.views {
			m, cmd = m.updateChild(k, msg)
			cmds = append(cmds, cmd)
		}
		return m, tea.Batch(cmds...)
	}

	// Delegate everything else to the active view only.
	return m.updateChild(m.active, msg)
}

// updateChild delivers the message to the child view. Every command
// the view returns is tagged for that view, so command results are
// routed back to the view that issued them instead of to whichever
// view is active when they arrive.
func (m AppModel) updateChild(id views.ViewID, msg tea.Msg) (AppModel, tea.Cmd) {
	if msg == nil {
		return m, nil
	}
	updated, cmd := m.views[id].Update(msg)
	m.views[id] = updated
	return m, views.ForView(id, cmd)
}

// View renders only the currently active view.
func (m AppModel) View() tea.View {
	return m.views[m.active].View()
}
