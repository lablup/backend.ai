package sshkey

import (
	"encoding/binary"
	"errors"
	"math/bits"
	"strings"
)

func errMalformed() error { return errors.New("the key body is malformed") }

// Sizes of the parts of a public key blob.
const (
	// MinRSAModulusBits is the shortest RSA modulus accepted.
	MinRSAModulusBits = 1024
	bitsPerByte       = 8
	ed25519KeyBytes   = 32
	uncompressedPoint = 0x04
	wireLenBytes      = 4
)

// reader reads the strings of the SSH wire format.
type reader struct{ b []byte }

func (r *reader) string() ([]byte, error) {
	if len(r.b) < wireLenBytes {
		return nil, errMalformed()
	}
	n := int(binary.BigEndian.Uint32(r.b))
	if n > len(r.b)-wireLenBytes {
		return nil, errMalformed()
	}
	s := r.b[wireLenBytes : wireLenBytes+n]
	r.b = r.b[wireLenBytes+n:]
	return s, nil
}

// mpint reads a positive multiple precision integer with no needless leading zero.
func (r *reader) mpint() ([]byte, error) {
	s, err := r.string()
	if err != nil || len(s) == 0 {
		return nil, errMalformed()
	}
	if s[0]&0x80 != 0 {
		return nil, errMalformed()
	}
	if s[0] == 0 {
		if len(s) == 1 || s[1]&0x80 == 0 {
			return nil, errMalformed()
		}
		s = s[1:]
	}
	return s, nil
}

func (r *reader) fixed(n int) error {
	s, err := r.string()
	if err != nil || len(s) != n {
		return errMalformed()
	}
	return nil
}

func (r *reader) point(curve string) error {
	s, err := r.string()
	if err != nil {
		return err
	}
	if len(s) != 1+2*curveBytes(curve) || s[0] != uncompressedPoint {
		return errMalformed()
	}
	return nil
}

func curveBytes(curve string) int {
	switch curve {
	case "nistp256":
		return 32
	case "nistp384":
		return 48
	case "nistp521":
		return 66
	}
	return 0
}

// checkBody checks the body of the blob after its type string, by key type, and that nothing
// follows.
func checkBody(typ string, body []byte) error {
	r := &reader{b: body}
	var err error
	switch {
	case typ == "ssh-ed25519":
		err = r.fixed(ed25519KeyBytes)
	case typ == "sk-ssh-ed25519@openssh.com":
		if err = r.fixed(ed25519KeyBytes); err == nil {
			err = r.application()
		}
	case typ == "ssh-rsa":
		err = r.rsa()
	case strings.HasPrefix(typ, "ecdsa-sha2-"):
		err = r.ecdsa(strings.TrimPrefix(typ, "ecdsa-sha2-"))
	case typ == "sk-ecdsa-sha2-nistp256@openssh.com":
		if err = r.ecdsa("nistp256"); err == nil {
			err = r.application()
		}
	default:
		err = errMalformed()
	}
	if err == nil && len(r.b) != 0 {
		err = errMalformed()
	}
	return err
}

func (r *reader) rsa() error {
	if _, err := r.mpint(); err != nil {
		return err
	}
	n, err := r.mpint()
	if err != nil {
		return err
	}
	if len(n) == 0 || (len(n)-1)*bitsPerByte+bits.Len8(n[0]) < MinRSAModulusBits {
		return errMalformed()
	}
	return nil
}

func (r *reader) ecdsa(curve string) error {
	name, err := r.string()
	if err != nil || string(name) != curve || curveBytes(curve) == 0 {
		return errMalformed()
	}
	return r.point(curve)
}

func (r *reader) application() error {
	s, err := r.string()
	if err != nil || len(s) == 0 {
		return errMalformed()
	}
	return nil
}
