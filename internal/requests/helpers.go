package requests

import (
	"errors"

	"github.com/stayarrwhile/stayarrwhile/internal/library"
)

func errText(err error) string {
	var p *library.Problem
	if errors.As(err, &p) {
		return p.Detail
	}
	return err.Error()
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
