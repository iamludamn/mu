//go:build (!linux && !darwin) || android || ios

package render

import (
	"context"
	"errors"
)

var unsupported = errors.New("MU_CHROMIUM rendering requires a macOS or Linux host")

func Browser(bool) (string, error)                        { return "", unsupported }
func Run(context.Context, string, Input) (*Output, error) { return nil, unsupported }
