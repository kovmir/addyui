// SPDX-License-Identifier: MIT

package views

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"syscall"
	"time"

	"charm.land/bubbles/v2/table"
	"charm.land/bubbles/v2/textinput"
	"charm.land/lipgloss/v2"
)

const apiTimeout = 15 * time.Second

// fieldColWidth is the width of the field-name column in the
// two-column property tables.
const fieldColWidth = 12

// pickerSelColWidth is the width of the SEL column in the recipients
// picker table.
const pickerSelColWidth = 4

func apiContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), apiTimeout)
}

// apiResponse is implemented by every oapi-codegen generated response
// type.
type apiResponse interface {
	Status() string
	StatusCode() int
}

// apiError merges a transport error with a non-2xx API response into a
// single error, so a 4xx/5xx is not silently reported as success.
func apiError(err error, resp apiResponse) error {
	if err != nil {
		return err
	}
	if code := resp.StatusCode(); code < 200 || code >= 300 {
		return fmt.Errorf("unexpected response: %s", resp.Status())
	}
	return nil
}

// ptr returns a pointer to v, so optional API fields can be set in
// composite literals.
func ptr[T any](v T) *T { return &v }

// str safely dereferences an optional string field.
func str(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// count renders an optional integer field as a display string.
func count(n *int) string {
	if n == nil {
		return ""
	}
	return fmt.Sprintf("%d", *n)
}

// intVal dereferences an optional integer field, defaulting to zero.
func intVal(n *int) int {
	if n == nil {
		return 0
	}
	return *n
}

// newInput builds a single-line text input. Setting a non-zero width
// works around a bubbles v2.2.1 bug that hides the placeholder when
// .width is zero; see
// https://github.com/charmbracelet/bubbles/issues/779.
func newInput(prompt, placeholder string, charLimit int) textinput.Model {
	in := textinput.New()
	in.Placeholder = placeholder
	in.Prompt = prompt
	in.CharLimit = charLimit
	in.SetWidth(20)
	return in
}

// nextInCycle returns the entry after current in order, wrapping at
// the end. Values missing from order wrap to order[0].
func nextInCycle[T comparable](order []T, current T) T {
	for i, f := range order {
		if f == current {
			return order[(i+1)%len(order)]
		}
	}
	return order[0]
}

// nextInteractiveRow returns the interactive row after cur in
// indices, or the previous one for a negative delta. It returns cur
// when the cursor already sits at the first or last interactive row.
func nextInteractiveRow(indices []int, cur, delta int) int {
	if delta > 0 {
		for _, row := range indices {
			if row > cur {
				return row
			}
		}
	} else {
		for i := len(indices) - 1; i >= 0; i-- {
			if row := indices[i]; row < cur {
				return row
			}
		}
	}
	return cur
}

// tableStyles returns the app-wide table style: bubbles' defaults, but
// with the selected row rendered as reversed fg/bg instead of pink.
func tableStyles() table.Styles {
	s := table.DefaultStyles()
	s.Selected = lipgloss.NewStyle().Bold(true).Reverse(true)
	return s
}

// newRecipientsPicker builds the recipients selection table shared by
// the alias details and alias create screens.
func newRecipientsPicker() table.Model {
	return table.New(
		table.WithColumns([]table.Column{
			{Title: "SEL", Width: pickerSelColWidth},
			{Title: "RECIPIENT", Width: 40},
		}),
		table.WithFocused(true),
		table.WithHeight(1), // Grows when recipients arrive.
		table.WithStyles(tableStyles()),
	)
}

// resizeRecipientsPicker adapts the picker to the terminal width.
func resizeRecipientsPicker(p *table.Model, width int) {
	p.SetWidth(width)
	p.SetColumns([]table.Column{
		{Title: "SEL", Width: pickerSelColWidth},
		{Title: "RECIPIENT", Width: max(width-pickerSelColWidth, 20)},
	})
}

// syncPickerRows rebuilds a recipients picker's rows from the
// recipients and the selection map, marking the chosen ones with a
// "+", and grows the picker to show all rows.
func syncPickerRows(p *table.Model, recipients []recipient, sel map[string]bool) {
	rows := make([]table.Row, 0, len(recipients))
	for _, r := range recipients {
		marked := ""
		if sel[r.id] {
			marked = "+"
		}
		rows = append(rows, table.Row{marked, r.email})
	}
	p.SetRows(rows)
	p.SetHeight(len(rows) + 1) // header + rows
}

// describeError returns a short, human-readable message for common API
// transport errors.
func describeError(err error) string {
	urlErr, ok := errors.AsType[*url.Error](err)
	if !ok {
		return err.Error()
	}
	host := hostOf(urlErr.URL)

	switch {
	case errors.Is(urlErr.Err, context.DeadlineExceeded):
		return fmt.Sprintf("request timed out — is %s reachable?", host)
	case errors.Is(urlErr.Err, syscall.ECONNREFUSED):
		return fmt.Sprintf("connection refused by %s — is the instance URL correct?", host)
	}
	if dnsErr, ok := errors.AsType[*net.DNSError](urlErr.Err); ok {
		return fmt.Sprintf("cannot resolve %s — check the instance URL and your network", dnsErr.Name)
	}
	return err.Error()
}

// hostOf extracts the hostname from a request URL, falling back to a
// generic name when the URL cannot be parsed.
func hostOf(rawURL string) string {
	if u, err := url.Parse(rawURL); err == nil && u.Hostname() != "" {
		return u.Hostname()
	}
	return "the API"
}
