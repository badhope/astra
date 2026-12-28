package oauth

import (
	"errors"
	"io"
)

// maxOAuthResponseBytes bounds token/userinfo payloads from identity providers.
// They are small JSON (or form) documents; a misbehaving provider should fail
// the login instead of buffering unbounded data.
const maxOAuthResponseBytes = 1 << 20

func readOAuthResponseBody(r io.Reader) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(r, maxOAuthResponseBytes+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxOAuthResponseBytes {
		return nil, errors.New("oauth provider response exceeds 1 MiB")
	}
	return raw, nil
}
