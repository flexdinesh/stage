//go:build !unix

package toolpath

import (
	"context"
	"errors"
)

// LoginShell is unavailable off Unix: the process PATH and Dirs apply.
func LoginShell(context.Context, func(string) string) (string, error) {
	return "", errors.New("login shell PATH is read on Unix only")
}
