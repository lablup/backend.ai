package ldap

import (
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/lablup/backend.ai/internal/authplugin"
)

// guidLen is the length of an objectGUID in bytes.
const guidLen = 16

// subject returns the immutable id of an entry as text. An entry that has none is a failure of
// the directory or of the settings, not of the credential.
func (m *method) subject(e Entry) (string, error) {
	switch m.s.SubjectAttribute {
	case SubjectObjectGUID:
		raw := e.RawValue(SubjectObjectGUID)
		text, ok := guidText(raw)
		if !ok {
			return "", fmt.Errorf("%w: the entry has no objectGUID", authplugin.ErrUnavailable)
		}
		return text, nil
	default:
		v := e.Value(SubjectEntryUUID)
		if v == "" {
			return "", fmt.Errorf("%w: the entry has no entryUUID", authplugin.ErrUnavailable)
		}
		return v, nil
	}
}

// subjectFilter is the filter of the entry of a subject: its attribute equals the subject, the
// bytes of an objectGUID escaped.
func (m *method) subjectFilter(subject string) (string, bool) {
	if m.s.SubjectAttribute != SubjectObjectGUID {
		return "(" + SubjectEntryUUID + "=" + escapeFilter(subject) + ")", true
	}
	raw, ok := guidBytes(subject)
	if !ok {
		return "", false
	}
	var b strings.Builder
	for _, c := range raw {
		b.WriteString("\\")
		b.WriteString(hex.EncodeToString([]byte{c}))
	}
	return "(" + SubjectObjectGUID + "=" + b.String() + ")", true
}

// guidText writes the 16 bytes of an objectGUID as the usual text of a GUID: the first three
// groups are stored little-endian.
func guidText(raw []byte) (string, bool) {
	if len(raw) != guidLen {
		return "", false
	}
	b := swapGUID(raw)
	h := hex.EncodeToString(b)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:], true
}

// guidBytes is the inverse of guidText.
func guidBytes(text string) ([]byte, bool) {
	h := strings.ReplaceAll(text, "-", "")
	b, err := hex.DecodeString(h)
	if err != nil || len(b) != guidLen || len(text) != 2*guidLen+4 {
		return nil, false
	}
	return swapGUID(b), true
}

// swapGUID reverses the first three groups of a GUID: the text order and the stored order.
func swapGUID(in []byte) []byte {
	out := make([]byte, guidLen)
	copy(out, in)
	out[0], out[1], out[2], out[3] = in[3], in[2], in[1], in[0]
	out[4], out[5] = in[5], in[4]
	out[6], out[7] = in[7], in[6]
	return out
}
