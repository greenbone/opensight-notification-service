// SPDX-FileCopyrightText: 2026 Greenbone AG <https://greenbone.net>
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package smtpclient

import (
	"io"

	"github.com/wneessen/go-mail"
)

// Message wraps a MIME message without exposing go-mail types.
type Message struct {
	msg *mail.Msg
}

func NewHTMLMessage(from, to, subject, html string) (*Message, error) {
	msg := mail.NewMsg()
	if err := msg.From(from); err != nil {
		return nil, err
	}
	if err := msg.To(to); err != nil {
		return nil, err
	}
	msg.Subject(subject)
	msg.SetBodyString(mail.TypeTextHTML, html)
	return &Message{msg: msg}, nil
}

// EncodedSize returns the full MIME size in bytes, including headers.
func (m *Message) EncodedSize() (int64, error) {
	return m.msg.WriteTo(io.Discard)
}

// AttachmentSize returns the total number of bytes before MIME encoding.
func (m *Message) AttachmentSize() (int64, error) {
	var total int64
	for _, file := range m.msg.GetAttachments() {
		n, err := file.Writer(io.Discard)
		if err != nil {
			return 0, err
		}
		total += n
	}
	return total, nil
}
