// SPDX-License-Identifier: MIT

package views

import (
	"testing"
)

func TestSendToAddress(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		alias     string
		recipient string
		want      string
		wantErr   bool
	}{
		{
			name:      "combines alias and recipient",
			alias:     "hemstitch.mousiness297@mailer.me",
			recipient: "inbox@kovmir.eu",
			want:      "hemstitch.mousiness297+inbox=kovmir.eu@mailer.me",
		},
		{
			name:      "recipient already carrying a subaddress",
			alias:     "a@b.io",
			recipient: "x+tag@example.com",
			want:      "a+x+tag=example.com@b.io",
		},
		{
			name:      "alias already carrying a subaddress",
			alias:     "a+tag@b.io",
			recipient: "x@example.com",
			want:      "a+tag+x=example.com@b.io",
		},
		{
			name:      "empty recipient",
			alias:     "a@b.io",
			recipient: "",
			wantErr:   true,
		},
		{
			name:      "recipient without @",
			alias:     "a@b.io",
			recipient: "no-at-here",
			wantErr:   true,
		},
		{
			name:      "alias without @",
			alias:     "no-at-here",
			recipient: "x@example.com",
			wantErr:   true,
		},
		{
			name:      "alias with only a leading @",
			alias:     "@b.io",
			recipient: "x@example.com",
			wantErr:   true,
		},
		{
			name:      "alias with only a trailing @",
			alias:     "a@",
			recipient: "x@example.com",
			wantErr:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := sendToAddress(tt.alias, tt.recipient)
			if (err != nil) != tt.wantErr {
				t.Fatalf("sendToAddress(%q, %q) error = %v, wantErr %v", tt.alias, tt.recipient, err, tt.wantErr)
			}
			if !tt.wantErr && got != tt.want {
				t.Errorf("sendToAddress(%q, %q) = %q, want %q", tt.alias, tt.recipient, got, tt.want)
			}
		})
	}
}

func TestComposeSendTo(t *testing.T) {
	t.Parallel()

	t.Run("valid recipient copies the composed address", func(t *testing.T) {
		t.Parallel()

		status, cmd := composeSendTo("hemstitch.mousiness297@mailer.me", " inbox@kovmir.eu ")
		want := "copied hemstitch.mousiness297+inbox=kovmir.eu@mailer.me"
		if status != want {
			t.Errorf("status = %q, want %q", status, want)
		}
		if cmd == nil {
			t.Fatal("command = nil, want the copy command")
		}
		msg, ok := cmd().(CopyToClipboardMsg)
		if !ok {
			t.Fatalf("command produced %T, want CopyToClipboardMsg", msg)
		}
		if msg.Text != "hemstitch.mousiness297+inbox=kovmir.eu@mailer.me" {
			t.Errorf("clipboard text = %q, want the composed address", msg.Text)
		}
	})

	t.Run("invalid recipient keeps the error as status", func(t *testing.T) {
		t.Parallel()

		status, cmd := composeSendTo("a@b.io", "no-at-here")
		want := "send to: recipient \"no-at-here\" has no @"
		if status != want {
			t.Errorf("status = %q, want %q", status, want)
		}
		if cmd != nil {
			t.Errorf("command = %v, want nil for an invalid recipient", cmd)
		}
	})

	t.Run("empty recipient is trimmed before validation", func(t *testing.T) {
		t.Parallel()

		status, cmd := composeSendTo("a@b.io", "   ")
		if cmd != nil {
			t.Errorf("command = %v, want nil for a whitespace-only recipient", cmd)
		}
		if status == "" {
			t.Error("status is empty, want the error message")
		}
	})
}
