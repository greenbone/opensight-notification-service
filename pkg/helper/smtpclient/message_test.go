// SPDX-FileCopyrightText: 2026 Greenbone AG <https://greenbone.net>
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package smtpclient

import (
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMessageSizes(t *testing.T) {
	msg, err := NewHTMLMessage("from@example.com", "to@example.com", "subject", "body")
	require.NoError(t, err)
	for _, name := range []string{"a.txt", "b.txt"} {
		require.NoError(t, msg.msg.AttachReader(name, strings.NewReader(strings.Repeat("x", 500000))))
	}
	raw, err := msg.AttachmentSize()
	require.NoError(t, err)
	require.Equal(t, int64(1000000), raw)
	encoded, err := msg.EncodedSize()
	require.NoError(t, err)
	require.Greater(t, encoded, raw)
	require.Less(t, encoded, int64(2000000))

	msg.msg.GetAttachments()[0].Writer = func(io.Writer) (int64, error) { return 0, io.ErrUnexpectedEOF }
	_, err = msg.AttachmentSize()
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	_, err = msg.EncodedSize()
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
}
